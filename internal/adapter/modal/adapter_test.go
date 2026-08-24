package modal

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	poddomain "hop.top/pod/internal/domain"
)

// fakeClient implements ModalClient for testing.
type fakeClient struct {
	createdParams []CreateParams
	createID      string
	createErr     error

	terminated   []string
	terminateErr error

	execCmds []string
	execRes  ExecResult
	execErr  error

	uploads   [][2]string
	uploadErr error

	downloads   [][2]string
	downloadErr error

	tunnelHost string
	tunnelPort int
	tunnelErr  error
}

func newFakeClient() *fakeClient {
	return &fakeClient{createID: "sb-test123"}
}

func (f *fakeClient) CreateSandbox(
	_ context.Context, params CreateParams,
) (string, error) {
	if f.createErr != nil {
		return "", f.createErr
	}
	f.createdParams = append(f.createdParams, params)
	return f.createID, nil
}

func (f *fakeClient) TerminateSandbox(
	_ context.Context, id string,
) error {
	if f.terminateErr != nil {
		return f.terminateErr
	}
	f.terminated = append(f.terminated, id)
	return nil
}

func (f *fakeClient) Exec(
	_ context.Context, _ string, cmd string,
) (ExecResult, error) {
	f.execCmds = append(f.execCmds, cmd)
	return f.execRes, f.execErr
}

func (f *fakeClient) Upload(
	_ context.Context, _ string, local, remote string,
) error {
	if f.uploadErr != nil {
		return f.uploadErr
	}
	f.uploads = append(f.uploads, [2]string{local, remote})
	return nil
}

func (f *fakeClient) Download(
	_ context.Context, _ string, remote, local string,
) error {
	if f.downloadErr != nil {
		return f.downloadErr
	}
	f.downloads = append(
		f.downloads, [2]string{remote, local},
	)
	return nil
}

func (f *fakeClient) TunnelAddr(
	_ context.Context, _ string, _ int,
) (string, int, error) {
	if f.tunnelErr != nil {
		return "", 0, f.tunnelErr
	}
	return f.tunnelHost, f.tunnelPort, nil
}

func mustNew(
	t *testing.T, client ModalClient, opts ...Option,
) *Adapter {
	t.Helper()
	a, err := New(client, opts...)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return a
}

func TestNew_NilClient(t *testing.T) {
	if _, err := New(nil); err == nil {
		t.Fatal("New(nil) did not error")
	}
}

func TestNew_SkipsNilOptions(t *testing.T) {
	a := mustNew(t, newFakeClient(), nil, nil)
	if got := a.Provider(); got != poddomain.ProviderModal {
		t.Fatalf("Provider() = %v", got)
	}
}

func TestProvider(t *testing.T) {
	a := mustNew(t, newFakeClient())
	if got := a.Provider(); got != poddomain.ProviderModal {
		t.Fatalf(
			"Provider() = %v, want %v",
			got, poddomain.ProviderModal,
		)
	}
}

func TestCreate_Defaults(t *testing.T) {
	fc := newFakeClient()
	a := mustNew(t, fc)

	pod, conn, err := a.Create(
		context.Background(), poddomain.PodSpec{},
	)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if pod.ID != "sb-test123" {
		t.Errorf("pod.ID = %q", pod.ID)
	}
	if pod.Name != "sb-test123" {
		t.Errorf(
			"pod.Name = %q, want fallback to ID", pod.Name,
		)
	}
	if pod.Status != poddomain.StatusRunning {
		t.Errorf("pod.Status = %v", pod.Status)
	}
	if !pod.Active {
		t.Error("pod.Active = false")
	}
	if conn == nil {
		t.Fatal("nil connector")
	}

	if len(fc.createdParams) != 1 {
		t.Fatalf(
			"CreateSandbox calls = %d", len(fc.createdParams),
		)
	}
	p := fc.createdParams[0]
	if p.AppName != defaultAppName {
		t.Errorf("AppName = %q", p.AppName)
	}
	if p.Image != defaultImage {
		t.Errorf("Image = %q", p.Image)
	}
	if p.Timeout != defaultTimeout {
		t.Errorf("Timeout = %v", p.Timeout)
	}
	if p.IdleTimeout != defaultIdleTimeout {
		t.Errorf("IdleTimeout = %v", p.IdleTimeout)
	}
	if p.GPU != "" {
		t.Errorf("GPU = %q, want empty", p.GPU)
	}
	if p.Tags != nil {
		t.Errorf(
			"Tags = %v, want none without a name", p.Tags,
		)
	}
	if len(p.UnencryptedPorts) != 0 {
		t.Errorf(
			"UnencryptedPorts = %v, want none by default; "+
				"ports are public endpoints and must be "+
				"opt-in", p.UnencryptedPorts,
		)
	}
}

func TestCreate_SpecMapping(t *testing.T) {
	fc := newFakeClient()
	a := mustNew(t, fc)

	spec := poddomain.PodSpec{
		Name:  "rig",
		Image: "python:3.13-slim",
		GPUs:  poddomain.GPUSpec{Type: "T4", Count: 2},
		CPU:   4,
		RAM:   8,
		EnvVars: map[string]string{
			"FOO": "bar",
		},
	}
	pod, _, err := a.Create(context.Background(), spec)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if pod.Name != "rig" {
		t.Errorf("pod.Name = %q", pod.Name)
	}

	p := fc.createdParams[0]
	if p.Image != "python:3.13-slim" {
		t.Errorf("Image = %q", p.Image)
	}
	if p.GPU != "T4:2" {
		t.Errorf("GPU = %q, want T4:2", p.GPU)
	}
	if p.CPUCores != 4 {
		t.Errorf("CPUCores = %v", p.CPUCores)
	}
	if p.MemoryMiB != 8*1024 {
		t.Errorf("MemoryMiB = %d, want 8192", p.MemoryMiB)
	}
	if p.Env["FOO"] != "bar" {
		t.Errorf("Env = %v", p.Env)
	}
	if p.Tags["pod.name"] != "rig" {
		t.Errorf(
			"Tags = %v, want pod.name=rig (name rides on "+
				"tags, not the unique-per-app sandbox name)",
			p.Tags,
		)
	}
}

func TestCreate_Overrides(t *testing.T) {
	fc := newFakeClient()
	a := mustNew(t, fc)

	spec := poddomain.PodSpec{
		Overrides: map[string]any{
			"modal.app":               "my-app",
			"modal.timeout":           "30m",
			"modal.idle_timeout":      "5m",
			"modal.unencrypted_ports": "6080,8888",
		},
	}
	pod, _, err := a.Create(context.Background(), spec)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	p := fc.createdParams[0]
	if p.AppName != "my-app" {
		t.Errorf("AppName = %q", p.AppName)
	}
	if p.Timeout != 30*time.Minute {
		t.Errorf("Timeout = %v", p.Timeout)
	}
	if p.IdleTimeout != 5*time.Minute {
		t.Errorf("IdleTimeout = %v", p.IdleTimeout)
	}
	if len(p.UnencryptedPorts) != 2 ||
		p.UnencryptedPorts[0] != 6080 ||
		p.UnencryptedPorts[1] != 8888 {
		t.Errorf(
			"UnencryptedPorts = %v", p.UnencryptedPorts,
		)
	}
	if pod.Metadata["app"] != "my-app" {
		t.Errorf("Metadata = %v", pod.Metadata)
	}
}

func TestCreate_AdapterOptions(t *testing.T) {
	fc := newFakeClient()
	a := mustNew(t, fc,
		WithAppName("opt-app"),
		WithImage("alpine:3"),
		WithTimeout(2*time.Hour),
		WithIdleTimeout(20*time.Minute),
	)
	if _, _, err := a.Create(
		context.Background(), poddomain.PodSpec{},
	); err != nil {
		t.Fatalf("Create: %v", err)
	}
	p := fc.createdParams[0]
	if p.AppName != "opt-app" || p.Image != "alpine:3" ||
		p.Timeout != 2*time.Hour ||
		p.IdleTimeout != 20*time.Minute {
		t.Errorf("params = %+v", p)
	}
}

func TestCreate_RejectsBadOverrides(t *testing.T) {
	cases := []struct {
		name      string
		overrides map[string]any
		wantIn    string
	}{
		{"unknown key",
			map[string]any{"modal.bogus": "x"},
			"unknown override key"},
		{"bad duration",
			map[string]any{"modal.timeout": "soon"},
			"not a valid duration"},
		{"non-positive timeout",
			map[string]any{"modal.timeout": "0s"},
			"must be positive"},
		{"bad ports",
			map[string]any{
				"modal.unencrypted_ports": "80,nope",
			},
			"invalid port"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := mustNew(t, newFakeClient())
			_, _, err := a.Create(
				context.Background(),
				poddomain.PodSpec{Overrides: tc.overrides},
			)
			if err == nil {
				t.Fatal("Create did not error")
			}
			if !strings.Contains(err.Error(), tc.wantIn) {
				t.Errorf(
					"error %q does not contain %q",
					err, tc.wantIn,
				)
			}
		})
	}
}

// TestCreate_ComputerUseNeedsDeclaredPorts pins the refusal
// shape: a computer-use pod without modal.unencrypted_ports is
// rejected at create time, with the remedy and the public-
// endpoint warning in the message, and nothing is provisioned.
func TestCreate_ComputerUseNeedsDeclaredPorts(t *testing.T) {
	fc := newFakeClient()
	a := mustNew(t, fc)

	_, _, err := a.Create(
		context.Background(),
		poddomain.PodSpec{ComputerUse: true},
	)
	if err == nil {
		t.Fatal("Create did not error")
	}
	for _, want := range []string{
		"modal.unencrypted_ports", "PUBLIC",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf(
				"error %q does not name %q", err, want,
			)
		}
	}
	if len(fc.createdParams) != 0 {
		t.Error("sandbox was created despite refusal")
	}
}

func TestCreate_ComputerUseWithDeclaredPorts(t *testing.T) {
	fc := newFakeClient()
	a := mustNew(t, fc)

	_, _, err := a.Create(
		context.Background(),
		poddomain.PodSpec{
			ComputerUse: true,
			Overrides: map[string]any{
				"modal.unencrypted_ports": "6080",
			},
		},
	)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
}

func TestCreate_ClientError(t *testing.T) {
	fc := newFakeClient()
	fc.createErr = fmt.Errorf("quota exceeded")
	a := mustNew(t, fc)

	_, _, err := a.Create(
		context.Background(), poddomain.PodSpec{},
	)
	if err == nil ||
		!strings.Contains(err.Error(), "quota exceeded") {
		t.Fatalf("err = %v, want wrapped client error", err)
	}
}

func TestDestroy(t *testing.T) {
	fc := newFakeClient()
	a := mustNew(t, fc)

	if err := a.Destroy(
		context.Background(), "sb-1",
		poddomain.DestroyOpts{},
	); err != nil {
		t.Fatalf("Destroy: %v", err)
	}
	if len(fc.terminated) != 1 || fc.terminated[0] != "sb-1" {
		t.Errorf("terminated = %v", fc.terminated)
	}
}

func TestDestroy_Error(t *testing.T) {
	fc := newFakeClient()
	fc.terminateErr = fmt.Errorf("gone already")
	a := mustNew(t, fc)

	err := a.Destroy(
		context.Background(), "sb-1",
		poddomain.DestroyOpts{},
	)
	if err == nil ||
		!strings.Contains(err.Error(), "gone already") {
		t.Fatalf("err = %v", err)
	}
}

// TestStartStop_HonestErrors pins that neither verb pretends.
// Start has nothing to resume; Stop returning nil would mark
// the pod stopped while Modal keeps billing per-second until
// the timeout, so both refuse with the real story.
func TestStartStop_HonestErrors(t *testing.T) {
	a := mustNew(t, newFakeClient())

	if _, err := a.Start(
		context.Background(), "sb-1",
	); err == nil ||
		!strings.Contains(err.Error(), "not supported") {
		t.Errorf("Start err = %v", err)
	}

	err := a.Stop(context.Background(), "sb-1")
	if err == nil {
		t.Fatal("Stop did not error; a nil Stop would " +
			"pretend the sandbox stopped billing")
	}
	for _, want := range []string{"billing", "destroy"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf(
				"Stop error %q does not name %q",
				err, want,
			)
		}
	}
}

func TestConnect(t *testing.T) {
	fc := newFakeClient()
	a := mustNew(t, fc)

	conn, err := a.Connect(context.Background(), "sb-9")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	mc, ok := conn.(*modalConnector)
	if !ok {
		t.Fatalf("connector type %T", conn)
	}
	if mc.sandboxID != "sb-9" {
		t.Errorf("sandboxID = %q", mc.sandboxID)
	}
}

func TestGPUString(t *testing.T) {
	cases := []struct {
		in   poddomain.GPUSpec
		want string
	}{
		{poddomain.GPUSpec{}, ""},
		{poddomain.GPUSpec{Type: "", Count: 4}, ""},
		{poddomain.GPUSpec{Type: "T4"}, "T4"},
		{poddomain.GPUSpec{Type: "T4", Count: 1}, "T4"},
		{poddomain.GPUSpec{Type: "A100", Count: 2}, "A100:2"},
	}
	for _, tc := range cases {
		if got := gpuString(tc.in); got != tc.want {
			t.Errorf(
				"gpuString(%+v) = %q, want %q",
				tc.in, got, tc.want,
			)
		}
	}
}
