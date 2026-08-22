package sprites

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	poddomain "hop.top/pod/internal/domain"
)

// fakeClient records every call and answers from canned fields.
type fakeClient struct {
	createName string
	createCfg  SpriteConfig
	createErr  error
	creates    int

	getName string
	getInfo *SpriteInfo
	getErr  error
	gets    int

	deleteName string
	deleteErr  error
	deletes    int

	execName   string
	execCmd    string
	execHadDL  bool
	execStdout string
	execStderr string
	execErr    error
	execs      int

	readName string
	readPath string
	readData []byte
	readErr  error

	writeName string
	writePath string
	writeData []byte
	writeErr  error

	proxyName   string
	proxyLocal  int
	proxyRemote int
	proxyCloser io.Closer
	proxyErr    error
}

var _ SpritesClient = (*fakeClient)(nil)

func (f *fakeClient) CreateSprite(
	_ context.Context, name string, cfg SpriteConfig,
) error {
	f.creates++
	f.createName = name
	f.createCfg = cfg
	return f.createErr
}

func (f *fakeClient) GetSprite(
	_ context.Context, name string,
) (*SpriteInfo, error) {
	f.gets++
	f.getName = name
	if f.getErr != nil {
		return nil, f.getErr
	}
	if f.getInfo != nil {
		return f.getInfo, nil
	}
	return &SpriteInfo{Name: name, Status: "running"}, nil
}

func (f *fakeClient) DeleteSprite(
	_ context.Context, name string,
) error {
	f.deletes++
	f.deleteName = name
	return f.deleteErr
}

func (f *fakeClient) Exec(
	ctx context.Context, name, cmd string,
) (string, string, error) {
	f.execs++
	f.execName = name
	f.execCmd = cmd
	_, f.execHadDL = ctx.Deadline()
	return f.execStdout, f.execStderr, f.execErr
}

func (f *fakeClient) ReadFile(
	_ context.Context, name, path string,
) ([]byte, error) {
	f.readName = name
	f.readPath = path
	return f.readData, f.readErr
}

func (f *fakeClient) WriteFile(
	_ context.Context, name, path string, data []byte,
) error {
	f.writeName = name
	f.writePath = path
	f.writeData = data
	return f.writeErr
}

func (f *fakeClient) ProxyPort(
	_ context.Context, name string, localPort, remotePort int,
) (io.Closer, error) {
	f.proxyName = name
	f.proxyLocal = localPort
	f.proxyRemote = remotePort
	if f.proxyErr != nil {
		return nil, f.proxyErr
	}
	return f.proxyCloser, nil
}

type nopCloser struct{ closed bool }

func (n *nopCloser) Close() error {
	n.closed = true
	return nil
}

func newTestAdapter(
	t *testing.T, f *fakeClient, opts ...Option,
) *Adapter {
	t.Helper()
	a, err := New(f, opts...)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return a
}

func TestNew_NilClient(t *testing.T) {
	if _, err := New(nil); err == nil {
		t.Fatal("expected error for nil client")
	}
}

func TestNew_SkipsNilOptions(t *testing.T) {
	// discoverAdapters-style call sites can grow a nil Option;
	// construction must survive it (see cmd/pod discover tests).
	a, err := New(&fakeClient{}, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if got := a.Provider(); got != poddomain.ProviderSprites {
		t.Fatalf("Provider() = %v, want %v",
			got, poddomain.ProviderSprites)
	}
}

func TestProvider(t *testing.T) {
	a := newTestAdapter(t, &fakeClient{})
	if got := a.Provider(); got != poddomain.ProviderSprites {
		t.Fatalf("Provider() = %v, want %v",
			got, poddomain.ProviderSprites)
	}
}

func TestCreate_MapsSpec(t *testing.T) {
	f := &fakeClient{}
	a := newTestAdapter(t, f)

	spec := poddomain.PodSpec{
		Name: "demo",
		CPU:  2,
		RAM:  4,
		Disk: 10,
		Overrides: map[string]any{
			"sprites.region": "ord",
		},
	}
	pod, conn, err := a.Create(context.Background(), spec)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	if f.createName != "demo" {
		t.Errorf("created name = %q, want %q",
			f.createName, "demo")
	}
	want := SpriteConfig{
		CPUs:      2,
		RAMMB:     4096, // spec.RAM is GB; the API takes MB.
		StorageGB: 10,
		Region:    "ord",
	}
	if f.createCfg != want {
		t.Errorf("config = %+v, want %+v", f.createCfg, want)
	}

	if pod.ID != "demo" || pod.Name != "demo" {
		t.Errorf("pod ID/Name = %q/%q, want demo/demo",
			pod.ID, pod.Name)
	}
	if pod.Status != poddomain.StatusRunning {
		t.Errorf("status = %v, want %v",
			pod.Status, poddomain.StatusRunning)
	}
	if !pod.Active {
		t.Error("pod not active")
	}
	if pod.Metadata["sprite"] != "demo" {
		t.Errorf("metadata sprite = %q, want demo",
			pod.Metadata["sprite"])
	}
	if pod.Metadata["region"] != "ord" {
		t.Errorf("metadata region = %q, want ord",
			pod.Metadata["region"])
	}

	sc, ok := conn.(*spritesConnector)
	if !ok {
		t.Fatalf("connector type = %T", conn)
	}
	if sc.name != "demo" {
		t.Errorf("connector name = %q, want demo", sc.name)
	}
}

func TestCreate_RegionOverrideBeatsDefault(t *testing.T) {
	f := &fakeClient{}
	a := newTestAdapter(t, f, WithRegion("iad"))

	// No override: adapter default applies.
	_, _, err := a.Create(
		context.Background(), poddomain.PodSpec{Name: "a"},
	)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if f.createCfg.Region != "iad" {
		t.Errorf("region = %q, want iad", f.createCfg.Region)
	}

	// Override wins over the default.
	_, _, err = a.Create(
		context.Background(), poddomain.PodSpec{
			Name: "b",
			Overrides: map[string]any{
				"sprites.region": "ord",
			},
		},
	)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if f.createCfg.Region != "ord" {
		t.Errorf("region = %q, want ord", f.createCfg.Region)
	}
}

func TestCreate_GeneratesNameWhenEmpty(t *testing.T) {
	f := &fakeClient{}
	a := newTestAdapter(t, f)

	pod, _, err := a.Create(
		context.Background(), poddomain.PodSpec{},
	)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !strings.HasPrefix(f.createName, "pod-sprite-") {
		t.Errorf("generated name = %q, want pod-sprite-*",
			f.createName)
	}
	if pod.ID != f.createName || pod.Name != f.createName {
		t.Errorf("pod ID/Name = %q/%q, want %q",
			pod.ID, pod.Name, f.createName)
	}
}

func TestCreate_RejectsUnsupportedSpecFields(t *testing.T) {
	cases := []struct {
		name string
		spec poddomain.PodSpec
		want string
	}{
		{
			"gpu count",
			poddomain.PodSpec{
				Name: "x",
				GPUs: poddomain.GPUSpec{Count: 1},
			},
			"GPUs",
		},
		{
			"gpu type",
			poddomain.PodSpec{
				Name: "x",
				GPUs: poddomain.GPUSpec{Type: "A100"},
			},
			"GPUs",
		},
		{
			"image",
			poddomain.PodSpec{
				Name: "x", Image: "ubuntu:24.04",
			},
			"images",
		},
		{
			"env vars",
			poddomain.PodSpec{
				Name:    "x",
				EnvVars: map[string]string{"A": "1"},
			},
			"env vars",
		},
		{
			"storage",
			poddomain.PodSpec{
				Name: "x",
				Storage: []poddomain.MountSpec{
					{Source: "s", Target: "/t"},
				},
			},
			"storage",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeClient{}
			a := newTestAdapter(t, f)
			_, _, err := a.Create(
				context.Background(), tc.spec,
			)
			if err == nil {
				t.Fatal("expected error")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q does not mention %q",
					err, tc.want)
			}
			if f.creates != 0 {
				t.Errorf("CreateSprite called %d times, "+
					"want 0", f.creates)
			}
		})
	}
}

func TestCreate_Error(t *testing.T) {
	f := &fakeClient{createErr: errors.New("boom")}
	a := newTestAdapter(t, f)
	_, _, err := a.Create(
		context.Background(), poddomain.PodSpec{Name: "x"},
	)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("err = %v, want wrapped boom", err)
	}
}

func TestDestroy(t *testing.T) {
	f := &fakeClient{}
	a := newTestAdapter(t, f)
	err := a.Destroy(
		context.Background(), "demo", poddomain.DestroyOpts{},
	)
	if err != nil {
		t.Fatalf("Destroy: %v", err)
	}
	if f.deleteName != "demo" {
		t.Errorf("deleted %q, want demo", f.deleteName)
	}
}

func TestDestroy_Error(t *testing.T) {
	f := &fakeClient{deleteErr: errors.New("boom")}
	a := newTestAdapter(t, f)
	err := a.Destroy(
		context.Background(), "demo", poddomain.DestroyOpts{},
	)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("err = %v, want wrapped boom", err)
	}
}

// TestStart_WakesViaExec pins the wake vector: the API has no
// resume verb, so Start must actually touch the sprite (a no-op
// exec) rather than construct a connector and hope.
func TestStart_WakesViaExec(t *testing.T) {
	f := &fakeClient{}
	a := newTestAdapter(t, f)
	conn, err := a.Start(context.Background(), "demo")
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if f.execs != 1 {
		t.Fatalf("Exec called %d times, want 1", f.execs)
	}
	if f.execName != "demo" || f.execCmd != "true" {
		t.Errorf("Exec(%q, %q), want (demo, true)",
			f.execName, f.execCmd)
	}
	sc, ok := conn.(*spritesConnector)
	if !ok {
		t.Fatalf("connector type = %T", conn)
	}
	if sc.name != "demo" {
		t.Errorf("connector name = %q, want demo", sc.name)
	}
}

// TestStart_AppliesWakeDeadline pins Start's own leash: with a
// deadline-free caller context the wake probe must still reach
// the client bounded, so a wedged transport fails the verb in
// seconds instead of borrowing Exec's long command budget.
func TestStart_AppliesWakeDeadline(t *testing.T) {
	f := &fakeClient{}
	a := newTestAdapter(t, f)
	if _, err := a.Start(
		context.Background(), "demo",
	); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if !f.execHadDL {
		t.Error("wake exec ran without a deadline")
	}
}

func TestStart_Error(t *testing.T) {
	f := &fakeClient{execErr: errors.New("no such sprite")}
	a := newTestAdapter(t, f)
	conn, err := a.Start(context.Background(), "demo")
	if err == nil ||
		!strings.Contains(err.Error(), "no such sprite") {
		t.Fatalf("err = %v, want wrapped", err)
	}
	if conn != nil {
		t.Errorf("connector = %v, want nil", conn)
	}
}

// TestStop_ValidatesExistence pins Stop's honest half: suspend
// is automatic and unaddressable, but stopping a sprite that
// does not exist must fail instead of returning a comfortable
// nil.
func TestStop_ValidatesExistence(t *testing.T) {
	f := &fakeClient{}
	a := newTestAdapter(t, f)
	if err := a.Stop(
		context.Background(), "demo",
	); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if f.gets != 1 || f.getName != "demo" {
		t.Errorf("GetSprite(%q) x%d, want (demo) x1",
			f.getName, f.gets)
	}
}

func TestStop_Error(t *testing.T) {
	f := &fakeClient{getErr: errors.New("sprite not found")}
	a := newTestAdapter(t, f)
	err := a.Stop(context.Background(), "gone")
	if err == nil ||
		!strings.Contains(err.Error(), "not found") {
		t.Fatalf("err = %v, want wrapped not-found", err)
	}
}

func TestConnect(t *testing.T) {
	f := &fakeClient{}
	a := newTestAdapter(t, f)
	conn, err := a.Connect(context.Background(), "demo")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	sc, ok := conn.(*spritesConnector)
	if !ok {
		t.Fatalf("connector type = %T", conn)
	}
	if sc.name != "demo" {
		t.Errorf("connector name = %q, want demo", sc.name)
	}
	// Reconnect-by-name needs no round-trip; the first real
	// call wakes the sprite on its own.
	if f.gets != 0 || f.execs != 0 {
		t.Errorf("Connect touched the network: gets=%d execs=%d",
			f.gets, f.execs)
	}
}

func TestConnector_Exec(t *testing.T) {
	f := &fakeClient{
		execStdout: "out", execStderr: "err",
	}
	c := &spritesConnector{name: "demo", client: f}
	stdout, stderr, err := c.Exec(
		context.Background(), "echo hi",
	)
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}
	if stdout != "out" || stderr != "err" {
		t.Errorf("Exec = (%q, %q), want (out, err)",
			stdout, stderr)
	}
	if f.execName != "demo" || f.execCmd != "echo hi" {
		t.Errorf("client.Exec(%q, %q)", f.execName, f.execCmd)
	}
}

func TestConnector_ExecError(t *testing.T) {
	f := &fakeClient{
		execStdout: "partial",
		execStderr: "oops",
		execErr:    fmt.Errorf("exit code 3"),
	}
	c := &spritesConnector{name: "demo", client: f}
	stdout, stderr, err := c.Exec(
		context.Background(), "false",
	)
	if err == nil ||
		!strings.Contains(err.Error(), "exit code 3") {
		t.Fatalf("err = %v, want wrapped exit code", err)
	}
	// The captured streams survive the failure so callers see
	// what the command printed before dying.
	if stdout != "partial" || stderr != "oops" {
		t.Errorf("streams = (%q, %q), want (partial, oops)",
			stdout, stderr)
	}
}

func TestConnector_Upload(t *testing.T) {
	local := filepath.Join(t.TempDir(), "in.txt")
	if err := os.WriteFile(
		local, []byte("payload"), 0o644,
	); err != nil {
		t.Fatal(err)
	}

	f := &fakeClient{}
	c := &spritesConnector{name: "demo", client: f}
	if err := c.Upload(
		context.Background(), local, "/tmp/in.txt",
	); err != nil {
		t.Fatalf("Upload: %v", err)
	}
	if f.writeName != "demo" ||
		f.writePath != "/tmp/in.txt" ||
		string(f.writeData) != "payload" {
		t.Errorf("WriteFile(%q, %q, %q)",
			f.writeName, f.writePath, f.writeData)
	}
}

func TestConnector_UploadMissingLocal(t *testing.T) {
	f := &fakeClient{}
	c := &spritesConnector{name: "demo", client: f}
	err := c.Upload(
		context.Background(),
		filepath.Join(t.TempDir(), "absent"),
		"/tmp/x",
	)
	if err == nil {
		t.Fatal("expected error for missing local file")
	}
	if f.writeData != nil {
		t.Error("WriteFile called despite read failure")
	}
}

func TestConnector_Download(t *testing.T) {
	f := &fakeClient{readData: []byte("payload")}
	c := &spritesConnector{name: "demo", client: f}
	local := filepath.Join(t.TempDir(), "out.txt")
	if err := c.Download(
		context.Background(), "/tmp/out.txt", local,
	); err != nil {
		t.Fatalf("Download: %v", err)
	}
	if f.readName != "demo" || f.readPath != "/tmp/out.txt" {
		t.Errorf("ReadFile(%q, %q)", f.readName, f.readPath)
	}
	got, err := os.ReadFile(local)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "payload" {
		t.Errorf("local content = %q, want payload", got)
	}
}

func TestConnector_DownloadError(t *testing.T) {
	f := &fakeClient{readErr: errors.New("boom")}
	c := &spritesConnector{name: "demo", client: f}
	err := c.Download(
		context.Background(), "/tmp/x",
		filepath.Join(t.TempDir(), "out"),
	)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("err = %v, want wrapped boom", err)
	}
}

func TestConnector_Forward(t *testing.T) {
	closer := &nopCloser{}
	f := &fakeClient{proxyCloser: closer}
	c := &spritesConnector{name: "demo", client: f}
	got, err := c.Forward(context.Background(), 8080, 80)
	if err != nil {
		t.Fatalf("Forward: %v", err)
	}
	if f.proxyName != "demo" ||
		f.proxyLocal != 8080 || f.proxyRemote != 80 {
		t.Errorf("ProxyPort(%q, %d, %d)",
			f.proxyName, f.proxyLocal, f.proxyRemote)
	}
	if err := got.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if !closer.closed {
		t.Error("Close did not reach the proxy session")
	}
}

func TestConnector_ForwardError(t *testing.T) {
	f := &fakeClient{proxyErr: errors.New("boom")}
	c := &spritesConnector{name: "demo", client: f}
	_, err := c.Forward(context.Background(), 8080, 80)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("err = %v, want wrapped boom", err)
	}
}

// TestConnector_CanForward pins the capability the whole
// computer-use path gates on: ProxyPort hands the caller a real
// loopback listener, so this connector opts into PortForwarder
// with a constant true — including through a typed nil, which is
// how domain.CanForward may reach it.
func TestConnector_CanForward(t *testing.T) {
	c := &spritesConnector{name: "demo", client: &fakeClient{}}
	if !c.CanForward() {
		t.Error("CanForward() = false, want true")
	}
	if !poddomain.CanForward(c) {
		t.Error("domain.CanForward(conn) = false, want true")
	}
	var typedNil *spritesConnector
	if !typedNil.CanForward() {
		t.Error("typed-nil CanForward() = false, want true")
	}
}

func TestConnector_SSHConfigNil(t *testing.T) {
	c := &spritesConnector{name: "demo", client: &fakeClient{}}
	if got := c.SSHConfig(); got != nil {
		t.Errorf("SSHConfig() = %+v, want nil", got)
	}
}
