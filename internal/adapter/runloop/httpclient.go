package runloop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"path"
)

// All paths below are from the published OpenAPI document named in
// client.go. Auth is a Bearer token (securitySchemes.bearerAuth);
// errors for 4xx/5xx carry no documented schema, so the raw body
// is surfaced.
const defaultBaseURL = "https://api.runloop.ai"

// ErrWaitTimeout marks a WaitForStatus long-poll that expired
// (HTTP 408) without the devbox reaching a requested status.
// Callers poll again; everything else is a real failure.
var ErrWaitTimeout = errors.New(
	"runloop: wait for status timed out",
)

// APIError is a non-2xx response from the Runloop API. It keeps
// the status code addressable so callers can branch on it — e.g.
// Destroy tolerating 409 on an already-terminated devbox.
type APIError struct {
	Method     string
	Path       string
	StatusCode int
	Body       string
}

func (e *APIError) Error() string {
	return fmt.Sprintf(
		"runloop: %s %s: status %d: %s",
		e.Method, e.Path, e.StatusCode, e.Body,
	)
}

// Compile-time check.
var _ RunloopClient = (*HTTPClient)(nil)

// HTTPOption configures an HTTPClient.
type HTTPOption func(*HTTPClient)

// WithBaseURL overrides the API base URL (httptest servers).
func WithBaseURL(u string) HTTPOption {
	return func(c *HTTPClient) { c.baseURL = u }
}

// WithHTTPDoer overrides the underlying *http.Client.
func WithHTTPDoer(hc *http.Client) HTTPOption {
	return func(c *HTTPClient) { c.hc = hc }
}

// HTTPClient is the production RunloopClient.
type HTTPClient struct {
	apiKey  string
	baseURL string
	hc      *http.Client
}

// NewHTTPClient creates a production Runloop client
// authenticating with the given API key.
func NewHTTPClient(
	apiKey string, opts ...HTTPOption,
) (*HTTPClient, error) {
	if apiKey == "" {
		return nil, fmt.Errorf(
			"runloop: API key must not be empty",
		)
	}
	c := &HTTPClient{
		apiKey:  apiKey,
		baseURL: defaultBaseURL,
		hc:      &http.Client{},
	}
	for _, o := range opts {
		o(c)
	}
	return c, nil
}

func devboxPath(id string, parts ...string) string {
	p := "/v1/devboxes/" + url.PathEscape(id)
	if len(parts) > 0 {
		p += "/" + path.Join(parts...)
	}
	return p
}

func (c *HTTPClient) CreateDevbox(
	ctx context.Context, params CreateParams,
) (*Devbox, error) {
	// launch_parameters mirrors the spec's LaunchParameters.
	launch := map[string]any{}
	if params.KeepAliveSeconds > 0 {
		launch["keep_alive_time_seconds"] =
			params.KeepAliveSeconds
	}
	if params.ResourceSize != "" {
		launch["resource_size_request"] =
			params.ResourceSize
	}

	body := map[string]any{}
	if params.Name != "" {
		body["name"] = params.Name
	}
	if len(params.Environment) > 0 {
		body["environment_variables"] = params.Environment
	}
	if params.BlueprintName != "" {
		body["blueprint_name"] = params.BlueprintName
	}
	if len(launch) > 0 {
		body["launch_parameters"] = launch
	}

	var dbx Devbox
	if err := c.api(
		ctx, http.MethodPost, "/v1/devboxes", body, &dbx,
	); err != nil {
		return nil, err
	}
	return &dbx, nil
}

func (c *HTTPClient) GetDevbox(
	ctx context.Context, id string,
) (*Devbox, error) {
	var dbx Devbox
	if err := c.api(
		ctx, http.MethodGet, devboxPath(id), nil, &dbx,
	); err != nil {
		return nil, err
	}
	return &dbx, nil
}

func (c *HTTPClient) WaitForStatus(
	ctx context.Context,
	id string,
	statuses []string,
	timeoutSec int,
) (*Devbox, error) {
	body := map[string]any{"statuses": statuses}
	if timeoutSec > 0 {
		body["timeout_seconds"] = timeoutSec
	}
	var dbx Devbox
	err := c.api(
		ctx, http.MethodPost,
		devboxPath(id, "wait_for_status"), body, &dbx,
	)
	var apiErr *APIError
	if errors.As(err, &apiErr) &&
		apiErr.StatusCode == http.StatusRequestTimeout {
		return nil, ErrWaitTimeout
	}
	if err != nil {
		return nil, err
	}
	return &dbx, nil
}

// lifecycle posts to a bare lifecycle endpoint (suspend, resume,
// shutdown) and decodes the returned devbox view.
func (c *HTTPClient) lifecycle(
	ctx context.Context, id, verb string,
) (*Devbox, error) {
	var dbx Devbox
	if err := c.api(
		ctx, http.MethodPost,
		devboxPath(id, verb), nil, &dbx,
	); err != nil {
		return nil, err
	}
	return &dbx, nil
}

func (c *HTTPClient) SuspendDevbox(
	ctx context.Context, id string,
) (*Devbox, error) {
	return c.lifecycle(ctx, id, "suspend")
}

func (c *HTTPClient) ResumeDevbox(
	ctx context.Context, id string,
) (*Devbox, error) {
	return c.lifecycle(ctx, id, "resume")
}

func (c *HTTPClient) ShutdownDevbox(
	ctx context.Context, id string,
) (*Devbox, error) {
	return c.lifecycle(ctx, id, "shutdown")
}

func (c *HTTPClient) KeepAlive(
	ctx context.Context, id string,
) error {
	// Response is the spec's EmptyRecord; nothing to decode.
	return c.api(
		ctx, http.MethodPost,
		devboxPath(id, "keep_alive"), nil, nil,
	)
}

func (c *HTTPClient) ExecuteAsync(
	ctx context.Context, id, cmd string,
) (*ExecResult, error) {
	body := map[string]any{"command": cmd}
	var res ExecResult
	if err := c.api(
		ctx, http.MethodPost,
		devboxPath(id, "execute_async"), body, &res,
	); err != nil {
		return nil, err
	}
	return &res, nil
}

func executionPath(
	devboxID, executionID string, parts ...string,
) string {
	p := devboxPath(devboxID, "executions") +
		"/" + url.PathEscape(executionID)
	if len(parts) > 0 {
		p += "/" + path.Join(parts...)
	}
	return p
}

func (c *HTTPClient) GetExecution(
	ctx context.Context,
	devboxID, executionID string,
) (*ExecResult, error) {
	var res ExecResult
	if err := c.api(
		ctx, http.MethodGet,
		executionPath(devboxID, executionID), nil, &res,
	); err != nil {
		return nil, err
	}
	return &res, nil
}

func (c *HTTPClient) WaitForExecution(
	ctx context.Context,
	devboxID, executionID string,
	statuses []string,
	timeoutSec int,
) (*ExecResult, error) {
	body := map[string]any{"statuses": statuses}
	if timeoutSec > 0 {
		body["timeout_seconds"] = timeoutSec
	}
	var res ExecResult
	err := c.api(
		ctx, http.MethodPost,
		executionPath(
			devboxID, executionID, "wait_for_status",
		),
		body, &res,
	)
	var apiErr *APIError
	if errors.As(err, &apiErr) &&
		apiErr.StatusCode == http.StatusRequestTimeout {
		return nil, ErrWaitTimeout
	}
	if err != nil {
		return nil, err
	}
	return &res, nil
}

func (c *HTTPClient) UploadFile(
	ctx context.Context,
	id, filePath string,
	data []byte,
) error {
	// multipart/form-data per the spec's FileUpload schema:
	// binary part "file" + text field "path".
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile(
		"file", path.Base(filePath),
	)
	if err != nil {
		return fmt.Errorf(
			"runloop: upload: build form: %w", err,
		)
	}
	if _, err := fw.Write(data); err != nil {
		return fmt.Errorf(
			"runloop: upload: write form: %w", err,
		)
	}
	if err := mw.WriteField(
		"path", filePath,
	); err != nil {
		return fmt.Errorf(
			"runloop: upload: write path field: %w", err,
		)
	}
	if err := mw.Close(); err != nil {
		return fmt.Errorf(
			"runloop: upload: close form: %w", err,
		)
	}

	req, err := http.NewRequestWithContext(
		ctx, http.MethodPost,
		c.baseURL+devboxPath(id, "upload_file"), &body,
	)
	if err != nil {
		return fmt.Errorf(
			"runloop: build upload request: %w", err,
		)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set(
		"Content-Type", mw.FormDataContentType(),
	)

	resp, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf("runloop: upload: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return apiError(
			http.MethodPost,
			devboxPath(id, "upload_file"), resp,
		)
	}
	return nil
}

func (c *HTTPClient) DownloadFile(
	ctx context.Context, id, filePath string,
) ([]byte, error) {
	body, err := json.Marshal(
		map[string]string{"path": filePath},
	)
	if err != nil {
		return nil, fmt.Errorf(
			"runloop: encode download request: %w", err,
		)
	}

	req, err := http.NewRequestWithContext(
		ctx, http.MethodPost,
		c.baseURL+devboxPath(id, "download_file"),
		bytes.NewReader(body),
	)
	if err != nil {
		return nil, fmt.Errorf(
			"runloop: build download request: %w", err,
		)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf(
			"runloop: download: %w", err,
		)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, apiError(
			http.MethodPost,
			devboxPath(id, "download_file"), resp,
		)
	}
	// 200 body is application/octet-stream: raw file bytes.
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf(
			"runloop: download %s: read body: %w",
			filePath, err,
		)
	}
	return data, nil
}

func (c *HTTPClient) CreateSSHKey(
	ctx context.Context, id string,
) (*SSHKey, error) {
	var key SSHKey
	if err := c.api(
		ctx, http.MethodPost,
		devboxPath(id, "create_ssh_key"), nil, &key,
	); err != nil {
		return nil, err
	}
	return &key, nil
}

// api performs one JSON API call, decoding a 2xx body into out
// (when non-nil) and any non-2xx response into an *APIError.
func (c *HTTPClient) api(
	ctx context.Context,
	method, apiPath string,
	body any,
	out any,
) error {
	var rdr io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf(
				"runloop: encode %s %s request: %w",
				method, apiPath, err,
			)
		}
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(
		ctx, method, c.baseURL+apiPath, rdr,
	)
	if err != nil {
		return fmt.Errorf(
			"runloop: build %s %s: %w",
			method, apiPath, err,
		)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	if body != nil {
		req.Header.Set(
			"Content-Type", "application/json",
		)
	}

	resp, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf(
			"runloop: %s %s: %w", method, apiPath, err,
		)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return apiError(method, apiPath, resp)
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(
		resp.Body,
	).Decode(out); err != nil {
		return fmt.Errorf(
			"runloop: decode %s %s response: %w",
			method, apiPath, err,
		)
	}
	return nil
}

// apiError turns a non-2xx response into an *APIError carrying
// the (truncated) raw body: the published spec declares no error
// schema, so the body is evidence, not structure.
func apiError(
	method, apiPath string, resp *http.Response,
) error {
	raw, _ := io.ReadAll(
		io.LimitReader(resp.Body, 4096),
	)
	return &APIError{
		Method:     method,
		Path:       apiPath,
		StatusCode: resp.StatusCode,
		Body:       string(bytes.TrimSpace(raw)),
	}
}
