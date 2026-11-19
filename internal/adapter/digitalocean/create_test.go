package digitalocean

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

const createJSON = `[{"id": 4242, "name": "vm", "status": "active"}]`

// happy answers create, address lookup and delete; ssh probes are
// answered by sshFn.
func happy(sshFn func(n int) (string, string, error)) *script {
	n := 0
	s := &script{}
	s.handler = func(name string, args []string) (string, string, error) {
		switch {
		case name == "doctl" && args[1] == "droplet" && args[2] == "create":
			return createJSON, "", nil
		case name == "doctl" && args[1] == "droplet" && args[2] == "get":
			return "203.0.113.7\n", "", nil
		case name == "doctl" && args[1] == "droplet" && args[2] == "delete":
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
	o := map[string]any{"do.ssh_keys": []string{"ab:cd"}}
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
	if pod.ID != "4242" || pod.Metadata["droplet"] != "4242" {
		t.Errorf("pod = %+v", pod)
	}
	if conn == nil || conn.SSHConfig() == nil {
		t.Fatal("Create returned no ssh connector")
	}
	c := s.with("doctl compute droplet create")
	if len(c) != 1 {
		t.Fatalf("create calls = %v", c)
	}
	for _, w := range []string{
		"--size s-2vcpu-4gb", "--image ubuntu-24-04-x64",
		"--region nyc1", "--ssh-keys ab:cd", "--wait", "--output json",
	} {
		if !strings.Contains(c[0], w) {
			t.Errorf("create %q missing %q", c[0], w)
		}
	}
	if strings.Contains(c[0], "22-04") {
		t.Errorf("stale image in %q", c[0])
	}
}

func TestCreate_SizeFromCPURAM(t *testing.T) {
	cases := []struct {
		cpu, ram int
		want     string
	}{
		{1, 1, "s-1vcpu-1gb"},
		{1, 2, "s-1vcpu-2gb"},
		{2, 1, "s-2vcpu-2gb"}, // s-2vcpu-1gb does not exist
		{2, 4, "s-2vcpu-4gb"},
		{3, 4, "s-4vcpu-8gb"},
		{4, 8, "s-4vcpu-8gb"},
		{8, 16, "s-8vcpu-16gb"},
	}
	for _, tc := range cases {
		s := happy(sshOK)
		sp := specKeys(nil)
		sp.CPU, sp.RAM = tc.cpu, tc.ram
		if _, _, err := fast(s).Create(context.Background(), sp); err != nil {
			t.Fatalf("%d/%d: %v", tc.cpu, tc.ram, err)
		}
		if c := s.with("doctl compute droplet create")[0]; !strings.Contains(c, "--size "+tc.want+" ") {
			t.Errorf("%d/%d: %q; want size %s", tc.cpu, tc.ram, c, tc.want)
		}
	}
}

func TestCreate_SizeTooLargeIsUsageError(t *testing.T) {
	s := happy(sshOK)
	sp := specKeys(nil)
	sp.CPU, sp.RAM = 64, 256
	_, _, err := fast(s).Create(context.Background(), sp)
	var oe *output.Error
	if !errors.As(err, &oe) || oe.Code != output.CodeUsage {
		t.Fatalf("err = %v; want usage error", err)
	}
	if !strings.Contains(oe.SuggestedFix, "do.size") {
		t.Errorf("fix = %q", oe.SuggestedFix)
	}
	if len(s.calls) != 0 {
		t.Errorf("doctl called: %v", s.calls)
	}
}

func TestCreate_OverridesWin(t *testing.T) {
	s := happy(sshOK)
	sp := specKeys(map[string]any{
		"do.region": "fra1", "do.size": "c-4", "do.image": "debian-12-x64",
	})
	sp.CPU, sp.RAM, sp.Image = 8, 16, "ignored"
	if _, _, err := fast(s).Create(context.Background(), sp); err != nil {
		t.Fatal(err)
	}
	c := s.with("doctl compute droplet create")[0]
	for _, w := range []string{"--region fra1", "--size c-4", "--image debian-12-x64"} {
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
		sp := specKeys(map[string]any{"do.ssh_keys": v})
		if _, _, err := fast(s).Create(context.Background(), sp); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		c := s.with("doctl compute droplet create")[0]
		if !strings.Contains(c, "--ssh-keys k1") || !strings.Contains(c, "--ssh-keys k2") {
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
	if !strings.Contains(oe.SuggestedFix, "do.ssh_keys") ||
		!strings.Contains(oe.SuggestedFix, "doctl compute ssh-key list") {
		t.Errorf("fix = %q", oe.SuggestedFix)
	}
	if len(s.calls) != 0 {
		t.Errorf("created a droplet with no key: %v", s.calls)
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
	if cfg := conn.SSHConfig(); cfg.HostKeyAlias != "digitalocean-4242" || cfg.Host != "203.0.113.7" {
		t.Errorf("cfg = %+v", cfg)
	}
	if len(s.with("doctl compute droplet delete")) != 0 {
		t.Error("deleted a healthy droplet")
	}
}

func TestCreate_ReadyTimeoutDestroysDroplet(t *testing.T) {
	s := happy(func(int) (string, string, error) {
		return "", "Connection timed out", errors.New("exit 255")
	})
	sp := specKeys(map[string]any{"do.ready_timeout": "40ms"})
	pod, conn, err := fast(s).Create(context.Background(), sp)
	if err == nil || pod != nil || conn != nil {
		t.Fatalf("pod=%v conn=%v err=%v; want error only", pod, conn, err)
	}
	for _, w := range []string{"4242", "ssh", "Connection timed out"} {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("err %q missing %q", err, w)
		}
	}
	if d := s.with("doctl compute droplet delete 4242"); len(d) != 1 {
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
	if len(s.with("doctl compute droplet delete 4242")) != 1 {
		t.Errorf("droplet leaked after cancel: %v", s.calls)
	}
}

func TestCreate_HostKeyChangeIsFatalImmediately(t *testing.T) {
	s := happy(func(int) (string, string, error) {
		return "", "WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED!", errors.New("exit 255")
	})
	sp := specKeys(map[string]any{"do.ready_timeout": "2s"})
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
	sp := specKeys(map[string]any{"do.ready_timeout": "soon"})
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
		if n == "doctl" && a[2] == "create" {
			return "ID  Name\n", "", nil
		}
		return h(n, a)
	}
	_, _, err := fast(s).Create(context.Background(), specKeys(nil))
	var oe *output.Error
	if !errors.As(err, &oe) || !strings.Contains(oe.SuggestedFix, "droplet list") {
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
		{"auth", "Error: Unable to authenticate you", errors.New("exit 1"), output.CodeUnauthorized, "doctl auth init"},
		{"missing cli", "", &exec.Error{Name: "doctl", Err: exec.ErrNotFound}, output.CodeGeneric, "install doctl"},
		{"size", "Error: POST https://api.digitalocean.com/v2/droplets: 422 (request \"x\") You specified an invalid size for Droplet creation.", errors.New("exit 1"), output.CodeUsage, "doctl compute size list"},
		{"image", "Error: POST https://api.digitalocean.com/v2/droplets: 422 You specified an invalid image for Droplet creation.", errors.New("exit 1"), output.CodeUsage, "doctl compute image list"},
		{"limit", "Error: POST https://api.digitalocean.com/v2/droplets: 422 creating this/these droplet(s) will exceed your droplet limit", errors.New("exit 1"), output.CodeConflict, "limit"},
		{"rate", "Error: 429 Too Many Requests", errors.New("exit 1"), output.CodeRateLimited, "retry"},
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
		return "", "Error: DELETE https://api.digitalocean.com/v2/droplets/vm-1: 404 (request \"x\") The resource you were accessing could not be found.", errors.New("exit 1")
	}}
	if err := New(WithRunner(s)).Destroy(context.Background(), "vm-1", destroyOpts()); err != nil {
		t.Fatalf("Destroy of a gone droplet: %v", err)
	}
	if _, err := os.Stat(kh); !os.IsNotExist(err) {
		t.Errorf("pinned host keys survive destroy of a gone droplet")
	}
}

func TestDestroy_ErrorsAreMapped(t *testing.T) {
	s := &script{handler: func(string, []string) (string, string, error) {
		return "", "Error: Unable to authenticate you", errors.New("exit 1")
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
		t.Errorf("doctl called: %v", s.calls)
	}
}

func TestParseDropletID(t *testing.T) {
	for in, want := range map[string]string{
		`[{"id": 4242}]`:             "4242",
		`{"id": 7}`:                  "7",
		`[{"id": 9007199254740993}]`: "9007199254740993",
		"":                           "",
		"ID Name":                    "",
		`[]`:                         "",
	} {
		if got := parseDropletID(in); got != want {
			t.Errorf("parseDropletID(%q) = %q; want %q", in, got, want)
		}
	}
}
