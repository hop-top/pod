package exedev

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// The exe.dev control plane is a single endpoint: POST /exec
// with a Bearer token and the command line as the raw request
// body (e.g. "ls --json"). Responses are the same JSON the SSH
// surface prints; non-2xx errors carry {"error":"..."} (probed
// live 2026-08-24: bad token answers HTTP 401
// {"error":"invalid token"}).
const httpDefaultBaseURL = "https://exe.dev"

// httpDefaultTimeout bounds one control-plane call. Create is
// the slowest verb upstream (synchronous, VM reachable ~2s after
// return in the probe), so a minute is generous headroom without
// letting a wedged call hang the CLI.
const httpDefaultTimeout = 60 * time.Second

// httpErrBodyLimit caps how much of an error body is read; the
// documented shape is a one-line JSON object.
const httpErrBodyLimit = 4096

// HTTPClient is the production exe.dev control-plane client.
type HTTPClient struct {
	// BaseURL is the control-plane origin. Overridable for
	// tests (httptest servers); defaults to https://exe.dev.
	BaseURL string

	token string
	hc    *http.Client
}

// NewHTTPClient creates a production exe.dev client
// authenticating with the given API token (exe1.*).
func NewHTTPClient(token string) (*HTTPClient, error) {
	if token == "" {
		return nil, fmt.Errorf(
			"exedev: API token must not be empty",
		)
	}
	return &HTTPClient{
		BaseURL: httpDefaultBaseURL,
		token:   token,
		hc:      &http.Client{Timeout: httpDefaultTimeout},
	}, nil
}

// Exec runs one command line against the control plane: POST
// {BaseURL}/exec with the raw command string as body. A 2xx
// response returns the raw body bytes verbatim; callers decode.
func (c *HTTPClient) Exec(
	ctx context.Context, cmd string,
) ([]byte, error) {
	req, err := http.NewRequestWithContext(
		ctx, http.MethodPost, c.BaseURL+"/exec",
		strings.NewReader(cmd),
	)
	if err != nil {
		return nil, fmt.Errorf(
			"exedev: build exec request: %w", err,
		)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)

	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("exedev: exec: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, httpError(resp)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf(
			"exedev: exec: read response: %w", err,
		)
	}
	return body, nil
}

// httpError turns a non-2xx response into an error. The upstream
// shape is {"error":"..."} — surface that message verbatim (so a
// 401 reads "exedev: invalid token"). Anything else falls back
// to the HTTP status; a malformed body must never come back as a
// JSON parse error.
func httpError(resp *http.Response) error {
	raw, _ := io.ReadAll(
		io.LimitReader(resp.Body, httpErrBodyLimit),
	)
	var payload struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(
		raw, &payload,
	); err == nil && payload.Error != "" {
		return fmt.Errorf("exedev: %s", payload.Error)
	}
	msg := string(bytes.TrimSpace(raw))
	if msg == "" {
		return fmt.Errorf(
			"exedev: exec: status %d", resp.StatusCode,
		)
	}
	return fmt.Errorf(
		"exedev: exec: status %d: %s",
		resp.StatusCode, msg,
	)
}
