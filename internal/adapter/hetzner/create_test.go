package hetzner

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"hop.top/kit/go/console/output"

	poddomain "hop.top/pod/internal/domain"
)

// script is a runner double: handler answers every call; calls
// are recorded as joined command lines.
type script struct {
	mu      sync.Mutex
	calls   []string
	handler func(name string, args []string) (string, string, error)
}

func (s *script) Run(
	_ context.Context, name string, args ...string,
) (string, string, error) {
	s.mu.Lock()
	s.calls = append(s.calls, name+" "+strings.Join(args, " "))
	s.mu.Unlock()
	return s.handler(name, args)
}

func (s *script) with(prefix string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, c := range s.calls {
		if strings.HasPrefix(c, prefix) {
			out = append(out, c)
		}
	}
	return out
}

const createJSON = `{"server": {"id": 4242, "name": "vm", "status": "running"}, "root_password": null}`

// happy answers create, address lookup and delete; ssh probes are
// answered by sshFn.
func happy(sshFn func(n int) (string, string, error)) *script {
	n := 0
	s := &script{}
	s.handler = func(name string, args []string) (string, string, error) {
		switch {
		case name == "hcloud" && args[0] == "server" && args[1] == "create":
			return createJSON, "", nil
		case name == "hcloud" && args[0] == "server" && args[1] == "ip":
			return "203.0.113.7\n", "", nil
		case name == "hcloud" && args[0] == "server" && args[1] == "delete":
			return "", "", nil
		case name == "ssh":
			n++
			return sshFn(n)
		}
		return "", "unexpected " + name, errors.New("unexpected")
	}
	return s
}

func sshOK(int) (string, string, error) { return "", "", nil }

func fast(s *script, opts ...Option) *Adapter {
	return New(append([]Option{
		WithRunner(s), WithPollInterval(time.Millisecond),
	}, opts...)...)
}

func specKeys(over map[string]any) poddomain.PodSpec {
	o := map[string]any{"hetzner.ssh_keys": []string{"ab:cd"}}
	for k, v := range over {
		o[k] = v
	}
	return poddomain.PodSpec{Name: "vm", Overrides: o}
}

func TestCreate_CurrentDefaults(t *testing.T) {
	s := happy(sshOK)
	pod, conn, err := fast(s).Create(context.Background(), specKeys(nil))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if pod.ID != "4242" || pod.Metadata["server"] != "4242" {
		t.Errorf("pod = %+v", pod)
	}
	if conn == nil || conn.SSHConfig() == nil {
		t.Fatal("Create returned no ssh connector")
	}
	c := s.with("hcloud server create")
	if len(c) != 1 {
		t.Fatalf("create calls = %v", c)
	}
	for _, w := range []string{
		"--type cx23", "--image ubuntu-24.04",
		"--location fsn1", "--ssh-key ab:cd", "-o json", "--name vm",
	} {
		if !strings.Contains(c[0], w) {
			t.Errorf("create %q missing %q", c[0], w)
		}
	}
	if strings.Contains(c[0], "cx11") {
		t.Errorf("stale image in %q", c[0])
	}
}

func TestCreate_TypeFromCPURAM(t *testing.T) {
	cases := []struct {
		cpu, ram int
		want     string
	}{
		{1, 1, "cx23"}, // no 1 vCPU shared type left
		{2, 4, "cx23"},
		{2, 8, "cx33"},
		{3, 4, "cx33"},
		{4, 8, "cx33"},
		{8, 16, "cx43"},
		{16, 32, "cx53"},
	}
	for _, tc := range cases {
		s := happy(sshOK)
		sp := specKeys(nil)
		sp.CPU, sp.RAM = tc.cpu, tc.ram
		if _, _, err := fast(s).Create(context.Background(), sp); err != nil {
			t.Fatalf("%d/%d: %v", tc.cpu, tc.ram, err)
		}
		if c := s.with("hcloud server create")[0]; !strings.Contains(c, "--type "+tc.want+" ") {
			t.Errorf("%d/%d: %q; want type %s", tc.cpu, tc.ram, c, tc.want)
		}
	}
}

func TestCreate_TypeTooLargeIsUsageError(t *testing.T) {
	s := happy(sshOK)
	sp := specKeys(nil)
	sp.CPU, sp.RAM = 64, 256
	_, _, err := fast(s).Create(context.Background(), sp)
	var oe *output.Error
	if !errors.As(err, &oe) || oe.Code != output.CodeUsage {
		t.Fatalf("err = %v; want usage error", err)
	}
	if !strings.Contains(oe.SuggestedFix, "hetzner.type") {
		t.Errorf("fix = %q", oe.SuggestedFix)
	}
	if len(s.calls) != 0 {
		t.Errorf("hcloud called: %v", s.calls)
	}
}

func TestCreate_OverridesWin(t *testing.T) {
	s := happy(sshOK)
	sp := specKeys(map[string]any{
		"hetzner.location": "nbg1", "hetzner.type": "cpx31", "hetzner.image": "debian-12",
	})
	sp.CPU, sp.RAM, sp.Image = 8, 16, "ignored"
	if _, _, err := fast(s).Create(context.Background(), sp); err != nil {
		t.Fatal(err)
	}
	c := s.with("hcloud server create")[0]
	for _, w := range []string{"--location nbg1", "--type cpx31", "--image debian-12"} {
		if !strings.Contains(c, w) {
			t.Errorf("%q missing %q", c, w)
		}
	}
}

func TestCreate_SSHKeyForms(t *testing.T) {
	for name, v := range map[string]any{
		"[]any":  []any{"k1", "k2"},
		"csv":    "k1, k2",
		"[]str":  []string{"k1", "k2"},
		"[]any1": []any{"k1", "k2", ""},
	} {
		s := happy(sshOK)
		sp := specKeys(map[string]any{"hetzner.ssh_keys": v})
		if _, _, err := fast(s).Create(context.Background(), sp); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		c := s.with("hcloud server create")[0]
		if !strings.Contains(c, "--ssh-key k1") || !strings.Contains(c, "--ssh-key k2") {
			t.Errorf("%s: %q", name, c)
		}
	}
}

func TestCreate_NoSSHKeysIsClearError(t *testing.T) {
	s := happy(sshOK)
	sp := poddomain.PodSpec{Name: "vm"}
	_, _, err := fast(s).Create(context.Background(), sp)
	var oe *output.Error
	if !errors.As(err, &oe) || oe.Code != output.CodeUsage {
		t.Fatalf("err = %v; want usage error", err)
	}
	if !strings.Contains(oe.SuggestedFix, "hetzner.ssh_keys") ||
		!strings.Contains(oe.SuggestedFix, "hcloud ssh-key list") {
		t.Errorf("fix = %q", oe.SuggestedFix)
	}
	if len(s.calls) != 0 {
		t.Errorf("created a server with no key: %v", s.calls)
	}
}

func TestCreate_WaitsForSSH(t *testing.T) {
	s := happy(func(n int) (string, string, error) {
		if n < 3 {
			return "", "ssh: connect to host 203.0.113.7 port 22: Connection refused", errors.New("exit 255")
		}
		return "", "", nil
	})
	pod, conn, err := fast(s).Create(context.Background(), specKeys(nil))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if got := len(s.with("ssh ")); got != 3 {
		t.Errorf("ssh probes = %d; want 3", got)
	}
	if pod == nil || conn == nil {
		t.Fatal("nil pod/connector after ready")
	}
	if cfg := conn.SSHConfig(); cfg.HostKeyAlias != "hetzner-4242" || cfg.Host != "203.0.113.7" {
		t.Errorf("cfg = %+v", cfg)
	}
	if len(s.with("hcloud server delete")) != 0 {
		t.Error("deleted a healthy server")
	}
}

func TestCreate_ReadyTimeoutDestroysServer(t *testing.T) {
	s := happy(func(int) (string, string, error) {
		return "", "Connection timed out", errors.New("exit 255")
	})
	sp := specKeys(map[string]any{"hetzner.ready_timeout": "40ms"})
	pod, conn, err := fast(s).Create(context.Background(), sp)
	if err == nil || pod != nil || conn != nil {
		t.Fatalf("pod=%v conn=%v err=%v; want error only", pod, conn, err)
	}
	for _, w := range []string{"4242", "ssh", "Connection timed out"} {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("err %q missing %q", err, w)
		}
	}
	if d := s.with("hcloud server delete 4242"); len(d) != 1 {
		t.Errorf("cleanup deletes = %v", d)
	}
}

func TestCreate_ContextCancelDuringWait(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	s := happy(func(n int) (string, string, error) {
		if n == 2 {
			cancel()
		}
		return "", "refused", errors.New("exit 255")
	})
	start := time.Now()
	_, _, err := fast(s).Create(ctx, specKeys(nil))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v; want context.Canceled", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Error("cancel not honored promptly")
	}
	if len(s.with("hcloud server delete 4242")) != 1 {
		t.Errorf("server leaked after cancel: %v", s.calls)
	}
}

func TestCreate_HostKeyChangeIsFatalImmediately(t *testing.T) {
	s := happy(func(int) (string, string, error) {
		return "", "WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED!", errors.New("exit 255")
	})
	sp := specKeys(map[string]any{"hetzner.ready_timeout": "2s"})
	_, _, err := fast(s).Create(context.Background(), sp)
	if err == nil || !strings.Contains(err.Error(), "host key changed") {
		t.Fatalf("err = %v", err)
	}
	if got := len(s.with("ssh ")); got != 1 {
		t.Errorf("ssh probes = %d; host-key refusal must not be retried", got)
	}
}

func TestCreate_BadReadyTimeoutIsUsage(t *testing.T) {
	s := happy(sshOK)
	sp := specKeys(map[string]any{"hetzner.ready_timeout": "soon"})
	_, _, err := fast(s).Create(context.Background(), sp)
	var oe *output.Error
	if !errors.As(err, &oe) || oe.Code != output.CodeUsage {
		t.Fatalf("err = %v", err)
	}
}

func TestCreate_UnparsableIDIsError(t *testing.T) {
	s := happy(sshOK)
	h := s.handler
	s.handler = func(n string, a []string) (string, string, error) {
		if n == "hcloud" && a[1] == "create" {
			return "no json here\n", "", nil
		}
		return h(n, a)
	}
	_, _, err := fast(s).Create(context.Background(), specKeys(nil))
	var oe *output.Error
	if !errors.As(err, &oe) || !strings.Contains(oe.SuggestedFix, "server list") {
		t.Fatalf("err = %v", err)
	}
}

func TestCreate_CLIErrorMapping(t *testing.T) {
	cases := []struct {
		name   string
		stderr string
		err    error
		code   string
		fix    string
	}{
		{"auth", "hcloud: unauthorized (unauthorized, abc)", errors.New("exit 1"), output.CodeUnauthorized, "hcloud context create"},
		{"no context", "Error: no active context or token", errors.New("exit 1"), output.CodeUnauthorized, "HCLOUD_TOKEN"},
		{"missing cli", "", &exec.Error{Name: "hcloud", Err: exec.ErrNotFound}, output.CodeGeneric, "install hcloud"},
		{"type", "hcloud: server type 'cx11' not found (invalid_input, abc)", errors.New("exit 1"), output.CodeUsage, "hcloud server-type list"},
		{"image", "hcloud: image not found (invalid_input, abc)", errors.New("exit 1"), output.CodeUsage, "hcloud image list"},
		{"location", "hcloud: location not found (invalid_input, abc)", errors.New("exit 1"), output.CodeUsage, "hcloud location list"},
		{"limit", "hcloud: server limit reached (resource_limit_exceeded, abc)", errors.New("exit 1"), output.CodeConflict, "limit"},
		{"name taken", "hcloud: server name is already used (uniqueness_error, abc)", errors.New("exit 1"), output.CodeConflict, "name"},
		{"rate", "hcloud: rate limit exceeded (rate_limit_exceeded, abc)", errors.New("exit 1"), output.CodeRateLimited, "retry"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := &script{handler: func(string, []string) (string, string, error) {
				return "", tc.stderr, tc.err
			}}
			_, _, err := fast(s).Create(context.Background(), specKeys(nil))
			var oe *output.Error
			if !errors.As(err, &oe) {
				t.Fatalf("err = %T %v; want *output.Error", err, err)
			}
			if oe.Code != tc.code {
				t.Errorf("code = %s; want %s", oe.Code, tc.code)
			}
			if !strings.Contains(oe.SuggestedFix, tc.fix) {
				t.Errorf("fix = %q; want %q", oe.SuggestedFix, tc.fix)
			}
			if tc.stderr != "" && !strings.Contains(oe.Message, strings.TrimPrefix(tc.stderr, "Error: ")) {
				t.Errorf("message %q drops the provider text", oe.Message)
			}
		})
	}
}

func TestDestroy_AlreadyGoneIsIdempotent(t *testing.T) {
	kh := hostKeyConnect(t)
	s := &script{handler: func(string, []string) (string, string, error) {
		return "", "hcloud: server not found (not_found, abc)", errors.New("exit 1")
	}}
	if err := New(WithRunner(s)).Destroy(context.Background(), "vm-1", destroyOpts()); err != nil {
		t.Fatalf("Destroy of a gone server: %v", err)
	}
	if _, err := os.Stat(kh); !os.IsNotExist(err) {
		t.Errorf("pinned host keys survive destroy of a gone server")
	}
}

func TestDestroy_ErrorsAreMapped(t *testing.T) {
	s := &script{handler: func(string, []string) (string, string, error) {
		return "", "hcloud: unauthorized (unauthorized, abc)", errors.New("exit 1")
	}}
	err := New(WithRunner(s)).Destroy(context.Background(), "vm-1", destroyOpts())
	var oe *output.Error
	if !errors.As(err, &oe) || oe.Code != output.CodeUnauthorized {
		t.Fatalf("err = %v", err)
	}
}

func TestDestroy_RejectsFlagLikeID(t *testing.T) {
	s := &script{handler: func(string, []string) (string, string, error) { return "", "", nil }}
	if err := New(WithRunner(s)).Destroy(context.Background(), "--all", destroyOpts()); err == nil {
		t.Fatal("flag-like id accepted")
	}
	if len(s.calls) != 0 {
		t.Errorf("hcloud called: %v", s.calls)
	}
}

func TestParseServerID(t *testing.T) {
	for in, want := range map[string]string{
		`{"server": {"id": 4242}}`:             "4242",
		`{"id": 7}`:                            "7",
		`{"server": {"id": 9007199254740993}}`: "9007199254740993",
		"":                                     "",
		"Server 1 created":                     "",
		`{}`:                                   "",
	} {
		if got := parseServerID(in); got != want {
			t.Errorf("parseServerID(%q) = %q; want %q", in, got, want)
		}
	}
}
