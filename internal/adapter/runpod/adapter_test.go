package runpod

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	poddomain "hop.top/pod/internal/domain"
)

// fakeClient scripts RunpodClient behavior per test.
type fakeClient struct {
	createParams *CreateParams
	createPod    *Pod
	createErr    error

	// getQueue answers successive GetPod calls; the last entry
	// repeats once drained.
	getQueue []*Pod
	getErr   error
	getCalls int

	actions   []string
	actionPod *Pod
	actionErr error

	terminated   []string
	terminateErr error

	listPods []Pod
}

func (f *fakeClient) CreatePod(
	_ context.Context, params CreateParams,
) (*Pod, error) {
	f.createParams = &params
	return f.createPod, f.createErr
}

func (f *fakeClient) GetPod(
	_ context.Context, id string,
) (*Pod, error) {
	f.getCalls++
	if f.getErr != nil {
		return nil, f.getErr
	}
	if len(f.getQueue) == 0 {
		return nil, fmt.Errorf("fake: empty get queue")
	}
	pod := f.getQueue[0]
	if len(f.getQueue) > 1 {
		f.getQueue = f.getQueue[1:]
	}
	return pod, nil
}

func (f *fakeClient) ListPods(
	_ context.Context,
) ([]Pod, error) {
	return f.listPods, nil
}

func (f *fakeClient) PodAction(
	_ context.Context, id, action string,
) (*Pod, error) {
	f.actions = append(f.actions, action+":"+id)
	if f.actionErr != nil {
		return nil, f.actionErr
	}
	return f.actionPod, nil
}

func (f *fakeClient) TerminatePod(
	_ context.Context, id string,
) error {
	f.terminated = append(f.terminated, id)
	return f.terminateErr
}

// newTestAdapter wires an adapter with fast polling budgets and
// a temp-dir key so no test touches the real home directory.
func newTestAdapter(
	t *testing.T, fc *fakeClient, opts ...Option,
) *Adapter {
	t.Helper()
	opts = append([]Option{
		WithBootTimeout(200 * time.Millisecond),
		WithSSHKeyPath(
			filepath.Join(t.TempDir(), "absent_key"),
		),
	}, opts...)
	a, err := New(fc, opts...)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	a.pollEvery = time.Millisecond
	return a
}

// writeKeyPair drops a fake private/.pub pair and returns the
// private key path.
func writeKeyPair(t *testing.T, pub string) string {
	t.Helper()
	dir := t.TempDir()
	priv := filepath.Join(dir, "id_ed25519")
	if err := os.WriteFile(
		priv, []byte("PRIVATE"), 0o600,
	); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		priv+".pub", []byte(pub+"\n"), 0o644,
	); err != nil {
		t.Fatal(err)
	}
	return priv
}

func TestNewRejectsNilClient(t *testing.T) {
	if _, err := New(nil); err == nil {
		t.Fatal("want error for nil client")
	}
}

func gpuSpec() poddomain.PodSpec {
	return poddomain.PodSpec{
		Provider: poddomain.ProviderRunpod,
		Name:     "train",
		Image:    "runpod/pytorch:2.8",
		GPUs: poddomain.GPUSpec{
			Type: "NVIDIA GeForce RTX 4090",
		},
	}
}

func TestCreateHappyPath(t *testing.T) {
	fc := &fakeClient{
		createPod: &Pod{
			ID: "p1", Status: StatusProvisioning,
		},
		getQueue: []*Pod{
			{ID: "p1", Status: StatusProvisioning},
			{
				ID: "p1", Status: StatusRunning,
				Cloud:        "SECURE",
				DataCenterID: "EU-RO-1",
				CostPerHr:    0.69,
				GPU: &GPU{
					ID:    "NVIDIA GeForce RTX 4090",
					Count: 1,
				},
				SSH: &SSH{
					Direct: &SSHEndpoint{
						Host: "1.2.3.4", Port: 10022,
						Username: "root",
					},
				},
			},
		},
	}
	a := newTestAdapter(t, fc)

	pod, conn, err := a.Create(
		context.Background(), gpuSpec(),
	)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if pod.ID != "p1" || pod.Name != "train" {
		t.Errorf("pod = %+v", pod)
	}
	if pod.Status != poddomain.StatusRunning {
		t.Errorf("status = %v", pod.Status)
	}
	if pod.Metadata["cloud"] != "SECURE" ||
		pod.Metadata["gpu"] !=
			"1x NVIDIA GeForce RTX 4090" ||
		pod.Metadata["cost_per_hr"] != "0.6900" {
		t.Errorf("metadata = %v", pod.Metadata)
	}
	if conn == nil || conn.SSHConfig() == nil {
		t.Fatal("want SSH-capable connector")
	}
	if got := conn.SSHConfig(); got.Host != "1.2.3.4" ||
		got.Port != 10022 || got.User != "root" {
		t.Errorf("ssh config = %+v", got)
	}

	// The wire params carry the always-on invariants.
	p := fc.createParams
	if p == nil {
		t.Fatal("CreatePod never called")
	}
	if !p.StartSSH {
		t.Error("StartSSH must always be requested")
	}
	if len(p.Ports) == 0 || p.Ports[0] != "22/tcp" {
		t.Errorf(
			"ports = %v, want 22/tcp first (direct SSH "+
				"depends on it)", p.Ports,
		)
	}
	if p.GPUCount != 1 {
		t.Errorf(
			"GPUCount = %d, want 1 (defaulted)", p.GPUCount,
		)
	}
}

func TestCreateInjectsPublicKeyEnv(t *testing.T) {
	priv := writeKeyPair(t, "ssh-ed25519 AAAA test@host")
	fc := &fakeClient{
		createPod: &Pod{ID: "p1"},
		getQueue: []*Pod{
			{ID: "p1", Status: StatusRunning},
		},
	}
	a := newTestAdapter(t, fc, WithSSHKeyPath(priv))

	spec := gpuSpec()
	spec.EnvVars = map[string]string{"KEEP": "me"}
	if _, _, err := a.Create(
		context.Background(), spec,
	); err != nil {
		t.Fatalf("Create: %v", err)
	}
	env := fc.createParams.Env
	if env["PUBLIC_KEY"] != "ssh-ed25519 AAAA test@host" {
		t.Errorf("PUBLIC_KEY = %q", env["PUBLIC_KEY"])
	}
	if env["SSH_PUBLIC_KEY"] !=
		"ssh-ed25519 AAAA test@host" {
		t.Errorf("SSH_PUBLIC_KEY = %q",
			env["SSH_PUBLIC_KEY"])
	}
	if env["KEEP"] != "me" {
		t.Errorf("user env lost: %v", env)
	}
}

func TestCreateUserPublicKeyWins(t *testing.T) {
	priv := writeKeyPair(t, "ssh-ed25519 ADAPTER k")
	fc := &fakeClient{
		createPod: &Pod{ID: "p1"},
		getQueue: []*Pod{
			{ID: "p1", Status: StatusRunning},
		},
	}
	a := newTestAdapter(t, fc, WithSSHKeyPath(priv))

	spec := gpuSpec()
	spec.EnvVars = map[string]string{
		"PUBLIC_KEY": "ssh-ed25519 USERS k",
	}
	if _, _, err := a.Create(
		context.Background(), spec,
	); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if got := fc.createParams.Env["PUBLIC_KEY"]; got !=
		"ssh-ed25519 USERS k" {
		t.Errorf("PUBLIC_KEY = %q, user's must win", got)
	}
}

func TestCreateMissingDefaultKeySkipsInjection(
	t *testing.T,
) {
	fc := &fakeClient{
		createPod: &Pod{ID: "p1"},
		getQueue: []*Pod{
			{ID: "p1", Status: StatusRunning},
		},
	}
	a := newTestAdapter(t, fc) // key path points nowhere

	if _, _, err := a.Create(
		context.Background(), gpuSpec(),
	); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if _, has :=
		fc.createParams.Env["PUBLIC_KEY"]; has {
		t.Error(
			"absent default key must not inject PUBLIC_KEY",
		)
	}
	if !fc.createParams.StartSSH {
		t.Error(
			"startSsh still applies account keys; keep it",
		)
	}
}

func TestCreateExplicitMissingKeyFails(t *testing.T) {
	fc := &fakeClient{}
	a := newTestAdapter(t, fc)
	spec := gpuSpec()
	spec.Overrides = map[string]any{
		"runpod.ssh_key": filepath.Join(
			t.TempDir(), "nope",
		),
	}
	_, _, err := a.Create(context.Background(), spec)
	if err == nil ||
		!strings.Contains(err.Error(), "runpod.ssh_key") {
		t.Fatalf("err = %v, want runpod.ssh_key read error",
			err)
	}
	if fc.createParams != nil {
		t.Error("no request may be sent on bad input")
	}
}

func TestCreateRequiresComputeChoice(t *testing.T) {
	fc := &fakeClient{}
	a := newTestAdapter(t, fc)

	spec := gpuSpec()
	spec.GPUs.Type = ""
	_, _, err := a.Create(context.Background(), spec)
	if err == nil || !strings.Contains(
		err.Error(), "runpod.cpu_flavor",
	) {
		t.Fatalf("err = %v, want compute-choice error", err)
	}

	spec = gpuSpec()
	spec.Overrides = map[string]any{
		"runpod.cpu_flavor": "cpu3c",
	}
	_, _, err = a.Create(context.Background(), spec)
	if err == nil || !strings.Contains(
		err.Error(), "not both",
	) {
		t.Fatalf("err = %v, want GPU-or-CPU error", err)
	}
	if fc.createParams != nil {
		t.Error("no request may be sent on bad input")
	}
}

func TestCreateRequiresImageOrTemplate(t *testing.T) {
	fc := &fakeClient{}
	a := newTestAdapter(t, fc)
	spec := gpuSpec()
	spec.Image = ""
	_, _, err := a.Create(context.Background(), spec)
	if err == nil || !strings.Contains(
		err.Error(), "image",
	) {
		t.Fatalf("err = %v, want image error", err)
	}
}

func TestCreateCPUPod(t *testing.T) {
	fc := &fakeClient{
		createPod: &Pod{ID: "c1"},
		getQueue: []*Pod{
			{ID: "c1", Status: StatusRunning,
				CPU: &CPU{ID: "cpu3c"}},
		},
	}
	a := newTestAdapter(t, fc)

	spec := poddomain.PodSpec{
		Name:  "cheap",
		Image: "debian:bookworm",
		CPU:   4,
		Overrides: map[string]any{
			"runpod.cpu_flavor": "cpu3c",
			"runpod.cloud":      "community",
		},
	}
	pod, _, err := a.Create(context.Background(), spec)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	p := fc.createParams
	if p.CPUFlavorID != "cpu3c" || p.VCPUCount != 4 {
		t.Errorf("cpu params = %+v", p)
	}
	if p.GPUTypeID != "" {
		t.Error("CPU pod must not carry a GPU type")
	}
	if p.CloudType != "COMMUNITY" {
		t.Errorf("cloud = %q, want COMMUNITY (normalized)",
			p.CloudType)
	}
	if pod.Metadata["cpu_flavor"] != "cpu3c" {
		t.Errorf("metadata = %v", pod.Metadata)
	}
}

func TestCreateRejectsNonPowerOfTwoVCPUs(t *testing.T) {
	fc := &fakeClient{}
	a := newTestAdapter(t, fc)
	spec := poddomain.PodSpec{
		Name:  "cheap",
		Image: "debian:bookworm",
		CPU:   3,
		Overrides: map[string]any{
			"runpod.cpu_flavor": "cpu3c",
		},
	}
	_, _, err := a.Create(context.Background(), spec)
	if err == nil || !strings.Contains(
		err.Error(), "power-of-two",
	) {
		t.Fatalf("err = %v, want power-of-two error", err)
	}
}

func TestCreateFailureTerminatesOrphan(t *testing.T) {
	fc := &fakeClient{
		createPod: &Pod{ID: "p1"},
		getQueue: []*Pod{
			{ID: "p1", Status: StatusError},
		},
	}
	a := newTestAdapter(t, fc)

	_, _, err := a.Create(context.Background(), gpuSpec())
	if err == nil ||
		!strings.Contains(err.Error(), "ERROR") {
		t.Fatalf("err = %v, want ERROR-while-booting", err)
	}
	if len(fc.terminated) != 1 ||
		fc.terminated[0] != "p1" {
		t.Errorf(
			"terminated = %v, want [p1]: a failed Create "+
				"must not leave a billed orphan",
			fc.terminated,
		)
	}
}

func TestCreateBootTimeoutTerminatesOrphan(t *testing.T) {
	fc := &fakeClient{
		createPod: &Pod{ID: "p1"},
		getQueue: []*Pod{
			{ID: "p1", Status: StatusProvisioning},
		},
	}
	a := newTestAdapter(
		t, fc, WithBootTimeout(10*time.Millisecond),
	)
	_, _, err := a.Create(context.Background(), gpuSpec())
	if err == nil || !strings.Contains(
		err.Error(), StatusProvisioning,
	) {
		t.Fatalf(
			"err = %v, want timeout naming last status", err,
		)
	}
	if len(fc.terminated) != 1 {
		t.Errorf("terminated = %v, want the orphan gone",
			fc.terminated)
	}
}

func TestDestroyTolerates404(t *testing.T) {
	fc := &fakeClient{terminateErr: &APIError{
		StatusCode: http.StatusNotFound,
	}}
	a := newTestAdapter(t, fc)
	if err := a.Destroy(
		context.Background(), "gone",
		poddomain.DestroyOpts{},
	); err != nil {
		t.Fatalf("Destroy: %v, want nil on 404", err)
	}
}

func TestDestroyPropagatesRealErrors(t *testing.T) {
	fc := &fakeClient{terminateErr: &APIError{
		StatusCode: http.StatusForbidden,
		Detail:     "key lacks access",
	}}
	a := newTestAdapter(t, fc)
	err := a.Destroy(
		context.Background(), "p1",
		poddomain.DestroyOpts{},
	)
	if err == nil {
		t.Fatal("want error on 403")
	}
}

func TestStopHappyPath(t *testing.T) {
	fc := &fakeClient{
		actionPod: &Pod{ID: "p1", Status: StatusExited},
	}
	a := newTestAdapter(t, fc)
	if err := a.Stop(
		context.Background(), "p1",
	); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if len(fc.actions) != 1 ||
		fc.actions[0] != "stop:p1" {
		t.Errorf("actions = %v", fc.actions)
	}
}

func TestStopToleratesAlreadyExited(t *testing.T) {
	fc := &fakeClient{
		actionErr: &APIError{
			StatusCode: http.StatusConflict,
		},
		getQueue: []*Pod{
			{ID: "p1", Status: StatusExited},
		},
	}
	a := newTestAdapter(t, fc)
	if err := a.Stop(
		context.Background(), "p1",
	); err != nil {
		t.Fatalf("Stop: %v, want nil when already EXITED",
			err)
	}
}

func TestStop409OnNonExitedPropagates(t *testing.T) {
	fc := &fakeClient{
		actionErr: &APIError{
			StatusCode: http.StatusConflict,
			Detail:     "pod is locked",
		},
		getQueue: []*Pod{
			{ID: "p1", Status: StatusRunning},
		},
	}
	a := newTestAdapter(t, fc)
	err := a.Stop(context.Background(), "p1")
	if err == nil ||
		!strings.Contains(err.Error(), "locked") {
		t.Fatalf("err = %v, want the 409 surfaced", err)
	}
}

func TestStartHappyPath(t *testing.T) {
	fc := &fakeClient{
		actionPod: &Pod{ID: "p1", Status: StatusStarting},
		getQueue: []*Pod{
			{ID: "p1", Status: StatusRunning,
				GPU: &GPU{ID: "NVIDIA A40", Count: 1},
				SSH: &SSH{Direct: &SSHEndpoint{
					Host: "1.2.3.4", Port: 22,
					Username: "root",
				}},
			},
		},
	}
	a := newTestAdapter(t, fc)
	conn, err := a.Start(context.Background(), "p1")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if conn == nil || conn.SSHConfig() == nil {
		t.Fatal("want connector with SSH config")
	}
	if fc.actions[0] != "start:p1" {
		t.Errorf("actions = %v", fc.actions)
	}
}

func TestStartZeroGPURefusesSuccess(t *testing.T) {
	fc := &fakeClient{
		actionPod: &Pod{ID: "p1"},
		getQueue: []*Pod{
			{ID: "p1", Status: StatusRunning,
				GPU: &GPU{ID: "NVIDIA A40", Count: 0}},
		},
	}
	a := newTestAdapter(t, fc)
	_, err := a.Start(context.Background(), "p1")
	if err == nil || !strings.Contains(
		err.Error(), "zero GPUs",
	) {
		t.Fatalf(
			"err = %v, want zero-GPU refusal naming the "+
				"billing state", err,
		)
	}
}

func TestStartToleratesAlreadyRunning(t *testing.T) {
	fc := &fakeClient{
		actionErr: &APIError{
			StatusCode: http.StatusConflict,
		},
		getQueue: []*Pod{
			{ID: "p1", Status: StatusRunning,
				GPU: &GPU{Count: 1}},
		},
	}
	a := newTestAdapter(t, fc)
	if _, err := a.Start(
		context.Background(), "p1",
	); err != nil {
		t.Fatalf("Start: %v, want nil when already RUNNING",
			err)
	}
}

func TestConnectBuildsConnectorFromPod(t *testing.T) {
	fc := &fakeClient{
		getQueue: []*Pod{
			{ID: "p1", Status: StatusRunning,
				SSH: &SSH{Proxy: &SSHEndpoint{
					Host:     "ssh.runpod.io",
					Port:     22,
					Username: "p1-abcd",
				}},
			},
		},
	}
	a := newTestAdapter(t, fc)
	conn, err := a.Connect(context.Background(), "p1")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	cfg := conn.SSHConfig()
	if cfg == nil || cfg.Host != "ssh.runpod.io" ||
		cfg.User != "p1-abcd" {
		t.Errorf("ssh config = %+v", cfg)
	}
}

func TestProviderIsRunpod(t *testing.T) {
	a := newTestAdapter(t, &fakeClient{})
	if got := a.Provider(); got !=
		poddomain.ProviderRunpod {
		t.Errorf("Provider() = %v", got)
	}
}
