package runpod

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// defaultBaseURL is the v2 API host from the published spec's
// servers block; paths below carry the /v2 prefix themselves,
// matching the spec.
const defaultBaseURL = "https://api.runpod.io"

// defaultRequestTimeout bounds one HTTP round trip. Every API
// call here is a plain request/response (v2 has no long-poll
// endpoint), so a hang is always a fault and must fail in
// seconds naming the call, not eat a caller's whole deadline.
const defaultRequestTimeout = 30 * time.Second

// APIError is a non-2xx response from the Runpod API. The v2
// error schema is RFC 7807-shaped ({title, status, detail},
// served as application/problem+json — confirmed live
// 2026-08-22 with a 401 probe), so both the parsed detail and
// the raw body are kept: detail for humans, body as evidence
// when parsing failed.
type APIError struct {
	Method     string
	Path       string
	StatusCode int
	Title      string
	Detail     string
	Body       string
}

func (e *APIError) Error() string {
	msg := e.Detail
	if msg == "" {
		msg = e.Body
	}
	return fmt.Sprintf(
		"runpod: %s %s: status %d: %s",
		e.Method, e.Path, e.StatusCode, msg,
	)
}

// Compile-time check.
var _ RunpodClient = (*HTTPClient)(nil)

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

// HTTPClient is the production RunpodClient.
type HTTPClient struct {
	apiKey  string
	baseURL string
	hc      *http.Client
}

// NewHTTPClient creates a production Runpod client
// authenticating with the given API key (Authorization: Bearer,
// per the spec's bearerAuth scheme).
func NewHTTPClient(
	apiKey string, opts ...HTTPOption,
) (*HTTPClient, error) {
	if apiKey == "" {
		return nil, fmt.Errorf(
			"runpod: API key must not be empty",
		)
	}
	c := &HTTPClient{
		apiKey:  apiKey,
		baseURL: defaultBaseURL,
		hc:      &http.Client{Timeout: defaultRequestTimeout},
	}
	for _, o := range opts {
		if o != nil {
			o(c)
		}
	}
	return c, nil
}

func podPath(id string, parts ...string) string {
	p := "/v2/pods/" + url.PathEscape(id)
	for _, part := range parts {
		p += "/" + part
	}
	return p
}

// createBody translates CreateParams into the spec's
// CreatePodRequest wire shape: gpu/cpu nested blocks, storage
// under mounts, container disk as "disk".
func createBody(params CreateParams) map[string]any {
	body := map[string]any{"name": params.Name}
	if params.Image != "" {
		body["image"] = params.Image
	}
	if params.TemplateID != "" {
		body["templateId"] = params.TemplateID
	}
	if params.GPUTypeID != "" {
		body["gpu"] = map[string]any{
			"id":    params.GPUTypeID,
			"count": params.GPUCount,
		}
	}
	if params.CPUFlavorID != "" {
		body["cpu"] = map[string]any{
			"id":        params.CPUFlavorID,
			"vcpuCount": params.VCPUCount,
		}
	}
	if params.CloudType != "" {
		body["cloud"] = params.CloudType
	}
	if params.ContainerDiskGB > 0 {
		body["disk"] = params.ContainerDiskGB
	}
	if params.VolumeGB > 0 {
		body["mounts"] = map[string]any{
			"persistent": map[string]any{
				"size": params.VolumeGB,
				"path": params.VolumePath,
			},
		}
	}
	if params.DataCenterID != "" {
		body["dataCenterIds"] = []string{params.DataCenterID}
	}
	if len(params.Ports) > 0 {
		body["ports"] = params.Ports
	}
	if len(params.Env) > 0 {
		body["env"] = params.Env
	}
	if params.StartSSH {
		body["startSsh"] = true
	}
	return body
}

func (c *HTTPClient) CreatePod(
	ctx context.Context, params CreateParams,
) (*Pod, error) {
	var pod Pod
	if err := c.api(
		ctx, http.MethodPost, "/v2/pods",
		createBody(params), &pod,
	); err != nil {
		return nil, err
	}
	return &pod, nil
}

func (c *HTTPClient) GetPod(
	ctx context.Context, id string,
) (*Pod, error) {
	var pod Pod
	if err := c.api(
		ctx, http.MethodGet, podPath(id), nil, &pod,
	); err != nil {
		return nil, err
	}
	return &pod, nil
}

func (c *HTTPClient) ListPods(
	ctx context.Context,
) ([]Pod, error) {
	// v2 list responses wrap the array in an object keyed by
	// the resource name.
	var out struct {
		Pods []Pod `json:"pods"`
	}
	if err := c.api(
		ctx, http.MethodGet, "/v2/pods", nil, &out,
	); err != nil {
		return nil, err
	}
	return out.Pods, nil
}

func (c *HTTPClient) PodAction(
	ctx context.Context, id, action string,
) (*Pod, error) {
	var pod Pod
	if err := c.api(
		ctx, http.MethodPost, podPath(id, "action"),
		map[string]any{"action": action}, &pod,
	); err != nil {
		return nil, err
	}
	return &pod, nil
}

func (c *HTTPClient) TerminatePod(
	ctx context.Context, id string,
) error {
	// 204, no body.
	return c.api(
		ctx, http.MethodDelete, podPath(id), nil, nil,
	)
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
				"runpod: encode %s %s request: %w",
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
			"runpod: build %s %s: %w", method, apiPath, err,
		)
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.hc.Do(req)
	if err != nil {
		return fmt.Errorf(
			"runpod: %s %s: %w", method, apiPath, err,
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
			"runpod: decode %s %s response: %w",
			method, apiPath, err,
		)
	}
	return nil
}

// apiError turns a non-2xx response into an *APIError, parsing
// the RFC 7807 problem body when it decodes and keeping the raw
// (truncated) body either way.
func apiError(
	method, apiPath string, resp *http.Response,
) error {
	raw, _ := io.ReadAll(
		io.LimitReader(resp.Body, 4096),
	)
	apiErr := &APIError{
		Method:     method,
		Path:       apiPath,
		StatusCode: resp.StatusCode,
		Body:       string(bytes.TrimSpace(raw)),
	}
	var problem struct {
		Title  string `json:"title"`
		Detail string `json:"detail"`
	}
	if json.Unmarshal(raw, &problem) == nil {
		apiErr.Title = problem.Title
		apiErr.Detail = problem.Detail
	}
	return apiErr
}
