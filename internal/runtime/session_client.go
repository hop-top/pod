package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// Client for the session API of the supervisor (hsd): create a session
// record, start and stop its harness process, read its journal. It
// talks over the bridged unix socket a supervisor Start publishes
// (SupervisorInfo.Socket) with the user token that Start minted (the
// registry TokenRef file). The credentials list carries paths only
// (SessionCredentials): the value never passes through here.

// maxSessionBody bounds what the client reads from one response.
const maxSessionBody = 4 << 20

// SessionSpec is the body of a session create. Credentials come from
// SessionCredentials: env names and supervisor-side file paths.
type SessionSpec struct {
	RequestID   string              `json:"request_id"`
	Harness     string              `json:"harness"`
	Workspace   string              `json:"workspace"`
	Env         map[string]string   `json:"env,omitempty"`
	Credentials []SessionCredential `json:"credentials,omitempty"`
}

// SessionRecord is the created session.
type SessionRecord struct {
	ID        string `json:"id"`
	RequestID string `json:"request_id"`
	Harness   string `json:"harness"`
	Workspace string `json:"workspace"`
}

// SessionRun is the outcome of a start or stop. State is one of
// created, running, stopped, failed.
type SessionRun struct {
	Session    string `json:"session"`
	State      string `json:"state"`
	Generation uint64 `json:"generation"`
	Reason     string `json:"reason,omitempty"`
	Detail     string `json:"detail,omitempty"`
	// Started: this call spawned the process (false when it was
	// already running). Stopped: this call ended a live process.
	Started bool `json:"started,omitempty"`
	Stopped bool `json:"stopped,omitempty"`
}

// SessionEvent is one journal record, as the supervisor masked it.
type SessionEvent struct {
	Seq    uint64          `json:"seq"`
	Kind   string          `json:"kind"`
	Gen    uint64          `json:"gen"`
	Data   json.RawMessage `json:"data,omitempty"`
	Native string          `json:"native,omitempty"`
}

// SessionEvents is one page of the journal.
type SessionEvents struct {
	Session string         `json:"session"`
	Head    uint64         `json:"head"`
	Records []SessionEvent `json:"records"`
	// Raw is the response body as received.
	Raw []byte `json:"-"`
}

// SessionError is an error answer of the session API. Code is the
// API's code (for example credentials_not_ready), Reason the runner's
// fixed word when there is one (credentials, handshake, ...). Message
// names the variable or path involved, never a value.
type SessionError struct {
	Status  int
	Code    string
	Reason  string
	Message string
}

func (e *SessionError) Error() string {
	s := fmt.Sprintf("session api: %d %s", e.Status, e.Code)
	if e.Reason != "" {
		s += " (" + e.Reason + ")"
	}
	if e.Message != "" {
		s += ": " + e.Message
	}
	return s
}

// SessionClient calls the session API over a unix socket.
type SessionClient struct {
	token string
	hc    *http.Client
}

// NewSessionClient returns a client for the supervisor socket with the
// user token read from tokenFile (a registry token file reference
// without its file:// prefix is accepted either way).
func NewSessionClient(socket, tokenFile string) (*SessionClient, error) {
	tok, err := os.ReadFile(strings.TrimPrefix(tokenFile, "file://"))
	if err != nil {
		return nil, fmt.Errorf("read supervisor token: %w", exitOnly(err))
	}
	t := strings.TrimSpace(string(tok))
	zero(tok)
	if t == "" {
		return nil, errors.New("supervisor token file is empty")
	}
	return &SessionClient{token: t, hc: &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		},
	}}}, nil
}

// Close releases idle connections.
func (c *SessionClient) Close() { c.hc.CloseIdleConnections() }

// Create records a session; nothing runs until Start. The same
// request_id with the same spec returns the same session.
func (c *SessionClient) Create(ctx context.Context, spec SessionSpec) (SessionRecord, error) {
	var rec SessionRecord
	b, err := json.Marshal(spec)
	if err != nil {
		return rec, err
	}
	_, err = c.do(ctx, http.MethodPost, "/v1/sessions", b, &rec)
	return rec, err
}

// Start spawns the harness process of the session. It waits for the
// harness handshake, so ctx should bound it. Idempotent: a running
// session answers with Started false.
func (c *SessionClient) Start(ctx context.Context, id string) (SessionRun, error) {
	return c.run(ctx, id, "start")
}

// Stop ends the harness process of the session. Idempotent.
func (c *SessionClient) Stop(ctx context.Context, id string) (SessionRun, error) {
	return c.run(ctx, id, "stop")
}

func (c *SessionClient) run(ctx context.Context, id, verb string) (SessionRun, error) {
	var r SessionRun
	_, err := c.do(ctx, http.MethodPost, "/v1/sessions/"+url.PathEscape(id)+"/"+verb, nil, &r)
	return r, err
}

// Events reads up to limit journal records after seq after (limit 0:
// the server default).
func (c *SessionClient) Events(ctx context.Context, id string, after uint64, limit int) (SessionEvents, error) {
	var ev SessionEvents
	q := "?after=" + strconv.FormatUint(after, 10)
	if limit > 0 {
		q += "&limit=" + strconv.Itoa(limit)
	}
	raw, err := c.do(ctx, http.MethodGet, "/v1/sessions/"+url.PathEscape(id)+"/events"+q, nil, &ev)
	ev.Raw = raw
	return ev, err
}

func (c *SessionClient) do(ctx context.Context, method, path string, body []byte, out any) ([]byte, error) {
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://hsd"+path, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		// A transport error carries no response body; the URL has no secret.
		return nil, fmt.Errorf("session api %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxSessionBody))
	if err != nil {
		return nil, fmt.Errorf("session api %s %s: read: %w", method, path, err)
	}
	if resp.StatusCode/100 != 2 {
		return raw, sessionError(resp.StatusCode, raw)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return raw, fmt.Errorf("session api %s %s: decode: %w", method, path, err)
		}
	}
	return raw, nil
}

// sessionError maps an error answer to a SessionError. A body that is
// not the API's error shape is not echoed: the status text stands in.
func sessionError(status int, raw []byte) *SessionError {
	var e struct {
		Error struct {
			Code    string `json:"code"`
			Reason  string `json:"reason"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &e) != nil || e.Error.Code == "" {
		return &SessionError{Status: status, Code: "http_" + strconv.Itoa(status), Message: http.StatusText(status)}
	}
	return &SessionError{Status: status, Code: e.Error.Code, Reason: e.Error.Reason, Message: clip(e.Error.Message)}
}
