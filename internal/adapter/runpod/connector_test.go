package runpod

import (
	"context"
	"fmt"
	"io"
	"strings"
	"testing"

	poddomain "hop.top/pod/internal/domain"
)

// fakeRunner records invocations and scripts one response.
type fakeRunner struct {
	calls  [][]string
	stdout string
	stderr string
	err    error
}

func (f *fakeRunner) Run(
	_ context.Context, name string, args ...string,
) (string, string, error) {
	f.calls = append(
		f.calls, append([]string{name}, args...),
	)
	return f.stdout, f.stderr, f.err
}

func direct() *SSHEndpoint {
	return &SSHEndpoint{
		Host: "195.26.233.3", Port: 34446,
		Username: "root",
	}
}

func proxy() *SSHEndpoint {
	return &SSHEndpoint{
		Host: "ssh.runpod.io", Port: 22,
		Username: "p1-64411eb2",
	}
}

func TestExecRidesDirectSSH(t *testing.T) {
	fr := &fakeRunner{stdout: "out", stderr: "err"}
	c := &runpodConnector{
		podID:   "p1",
		direct:  direct(),
		proxy:   proxy(),
		keyPath: "/keys/k",
		run:     fr,
	}
	stdout, stderr, err := c.Exec(
		context.Background(), "uname -a",
	)
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}
	if stdout != "out" || stderr != "err" {
		t.Errorf("streams = %q/%q", stdout, stderr)
	}
	if len(fr.calls) != 1 {
		t.Fatalf("calls = %v", fr.calls)
	}
	got := strings.Join(fr.calls[0], " ")
	for _, want := range []string{
		"ssh ",
		"-p 34446",
		"-i /keys/k",
		"root@195.26.233.3 uname -a",
		"StrictHostKeyChecking=accept-new",
		"BatchMode=yes",
		"ConnectTimeout=10",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("args %q missing %q", got, want)
		}
	}
	// The proxy must never carry Exec: it is documented as
	// interactive-shell-only, and a proxied exec could hang a
	// session instead of failing.
	if strings.Contains(got, "ssh.runpod.io") {
		t.Errorf("exec must not target the proxy: %q", got)
	}
}

func TestExecWithoutDirectRefuses(t *testing.T) {
	fr := &fakeRunner{}
	c := &runpodConnector{
		podID: "p1", proxy: proxy(), run: fr,
	}
	_, _, err := c.Exec(context.Background(), "true")
	if err == nil || !strings.Contains(
		err.Error(), "interactive shell only",
	) {
		t.Fatalf(
			"err = %v, want proxy-limitation refusal", err,
		)
	}
	if len(fr.calls) != 0 {
		t.Errorf("nothing may run: %v", fr.calls)
	}
}

func TestExecEmptyKeyPathOmitsIdentity(t *testing.T) {
	fr := &fakeRunner{}
	c := &runpodConnector{
		podID: "p1", direct: direct(), run: fr,
	}
	if _, _, err := c.Exec(
		context.Background(), "true",
	); err != nil {
		t.Fatalf("Exec: %v", err)
	}
	got := strings.Join(fr.calls[0], " ")
	if strings.Contains(got, "-i ") {
		t.Errorf(
			"empty key path must not add -i: %q", got,
		)
	}
}

func TestUploadDownloadUseSCP(t *testing.T) {
	fr := &fakeRunner{}
	c := &runpodConnector{
		podID: "p1", direct: direct(),
		keyPath: "/keys/k", run: fr,
	}
	if err := c.Upload(
		context.Background(), "/l/a.txt", "/r/a.txt",
	); err != nil {
		t.Fatalf("Upload: %v", err)
	}
	if err := c.Download(
		context.Background(), "/r/b.txt", "/l/b.txt",
	); err != nil {
		t.Fatalf("Download: %v", err)
	}
	up := strings.Join(fr.calls[0], " ")
	down := strings.Join(fr.calls[1], " ")
	if !strings.HasPrefix(up, "scp ") ||
		!strings.Contains(up, "-P 34446") ||
		!strings.Contains(up,
			"/l/a.txt root@195.26.233.3:/r/a.txt") {
		t.Errorf("upload args = %q", up)
	}
	if !strings.Contains(down,
		"root@195.26.233.3:/r/b.txt /l/b.txt") {
		t.Errorf("download args = %q", down)
	}
}

func TestUploadWithoutDirectRefuses(t *testing.T) {
	c := &runpodConnector{
		podID: "p1", proxy: proxy(), run: &fakeRunner{},
	}
	if err := c.Upload(
		context.Background(), "a", "b",
	); err == nil {
		t.Fatal("want refusal without direct SSH")
	}
	if err := c.Download(
		context.Background(), "a", "b",
	); err == nil {
		t.Fatal("want refusal without direct SSH")
	}
}

func TestUploadSurfacesStderr(t *testing.T) {
	fr := &fakeRunner{
		stderr: "scp: permission denied",
		err:    fmt.Errorf("exit status 1"),
	}
	c := &runpodConnector{
		podID: "p1", direct: direct(), run: fr,
	}
	err := c.Upload(context.Background(), "a", "b")
	if err == nil || !strings.Contains(
		err.Error(), "permission denied",
	) {
		t.Fatalf("err = %v, want stderr surfaced", err)
	}
}

func TestForwardArgsBindLoopbackOnly(t *testing.T) {
	c := &runpodConnector{
		podID: "p1", direct: direct(), keyPath: "/keys/k",
	}
	args, err := c.forwardArgs(8080, 80)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(args, " ")
	for _, want := range []string{
		"-L 127.0.0.1:8080:127.0.0.1:80",
		"-o ExitOnForwardFailure=yes",
		"-N root@195.26.233.3",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("forward args %q missing %q", got, want)
		}
	}
}

func TestForwardUsesInjectedStarter(t *testing.T) {
	var gotArgs []string
	c := &runpodConnector{
		podID: "p1", direct: direct(),
		startForward: func(
			_ context.Context, args []string,
		) (io.Closer, error) {
			gotArgs = args
			return io.NopCloser(nil), nil
		},
	}
	closer, err := c.Forward(
		context.Background(), 8080, 80,
	)
	if err != nil {
		t.Fatalf("Forward: %v", err)
	}
	defer closer.Close()
	if len(gotArgs) == 0 {
		t.Fatal("starter never invoked")
	}
}

func TestForwardWithoutDirectRefuses(t *testing.T) {
	c := &runpodConnector{podID: "p1", proxy: proxy()}
	if _, err := c.Forward(
		context.Background(), 8080, 80,
	); err == nil {
		t.Fatal("want refusal without direct SSH")
	}
}

func TestCanForwardFalseUntilMeasured(t *testing.T) {
	// Honest default: `ssh -L` has never been measured against
	// a live pod, so the connector must not advertise itself to
	// tunnelling callers — including via a typed nil.
	var c *runpodConnector
	if poddomain.CanForward(c) {
		t.Error(
			"CanForward must stay false until a live " +
				"`ssh -L` measurement flips it",
		)
	}
	full := &runpodConnector{direct: direct()}
	if full.CanForward() {
		t.Error("CanForward() = true, want false")
	}
}

func TestSSHConfigPrefersDirect(t *testing.T) {
	c := &runpodConnector{
		direct: direct(), proxy: proxy(),
		keyPath: "/keys/k",
	}
	cfg := c.SSHConfig()
	if cfg == nil || cfg.Host != "195.26.233.3" ||
		cfg.Port != 34446 || cfg.User != "root" ||
		cfg.KeyPath != "/keys/k" {
		t.Errorf("cfg = %+v", cfg)
	}
}

func TestSSHConfigFallsBackToProxy(t *testing.T) {
	c := &runpodConnector{proxy: proxy()}
	cfg := c.SSHConfig()
	if cfg == nil || cfg.Host != "ssh.runpod.io" ||
		cfg.User != "p1-64411eb2" {
		t.Errorf("cfg = %+v", cfg)
	}
}

func TestSSHConfigNilWithoutEndpoints(t *testing.T) {
	c := &runpodConnector{podID: "p1"}
	if cfg := c.SSHConfig(); cfg != nil {
		t.Errorf("cfg = %+v, want nil", cfg)
	}
}
