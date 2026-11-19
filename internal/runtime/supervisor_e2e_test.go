//go:build supervisor_e2e

package runtime_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/runtime"
	"hop.top/pod/internal/svcreg"
)

// End-to-end smoke of the supervisor seam against a real Docker host
// reached over SSH. Not part of the normal suite:
//
//	POD_E2E_SSH=user@host POD_E2E_HSD_SRC=/abs/hsd/checkout/on/host \
//	  go test -tags supervisor_e2e -run TestSupervisorE2E -v ./internal/runtime/
//
// Optional: POD_E2E_PATH (prepended to the remote PATH, for hosts whose
// non-interactive shell lacks docker), POD_E2E_IMAGE (default
// pod-sup-test-harness:1).

type sshHost struct{ target, path string }

func (h sshHost) Exec(ctx context.Context, cmd string) (string, string, error) {
	var out, errb bytes.Buffer
	c := exec.CommandContext(ctx, "ssh", "-o", "BatchMode=yes", h.target,
		"export PATH="+h.path+":$PATH; "+cmd)
	c.Stdout, c.Stderr = &out, &errb
	err := c.Run()
	return out.String(), errb.String(), err
}

func (h sshHost) Upload(context.Context, string, string) error { return fmt.Errorf("unused") }

func (h sshHost) Download(ctx context.Context, remote, local string) error {
	return exec.CommandContext(ctx, "scp", "-o", "BatchMode=yes",
		h.target+":"+remote, local).Run()
}

func (h sshHost) Forward(context.Context, int, int) (io.Closer, error) {
	return nil, fmt.Errorf("unused")
}

func (h sshHost) SSHConfig() *domain.SSHConfig {
	user, host, _ := strings.Cut(h.target, "@")
	return &domain.SSHConfig{User: user, Host: host, Port: 22}
}

func TestSupervisorE2E(t *testing.T) {
	target, src := os.Getenv("POD_E2E_SSH"), os.Getenv("POD_E2E_HSD_SRC")
	if target == "" || src == "" {
		t.Skip("POD_E2E_SSH and POD_E2E_HSD_SRC not set")
	}
	image := os.Getenv("POD_E2E_IMAGE")
	if image == "" {
		image = "pod-sup-test-harness:1"
	}
	h := sshHost{target: target, path: os.Getenv("POD_E2E_PATH")}
	if h.path == "" {
		h.path = "/usr/local/bin"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()

	dir, err := os.MkdirTemp("/tmp", "podsupe2e")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	regPath := filepath.Join(dir, "hop", "registry.json")
	svc := runtime.NewSupervisorService(runtime.SupervisorConfig{
		StateDir:     filepath.Join(dir, "state"),
		RegistryPath: regPath,
		Note:         func(f string, a ...any) { t.Logf(f, a...) },
	})
	rt := runtime.NewDevcontainer(runtime.DevcontainerConfig{
		Image: image, AllowBuild: true, HSDSrc: src,
	})
	spec := runtime.SupervisorSpec{Pod: "sup-test-e2e"}
	name := spec.Name() // pod-sup-test-e2e-hsd

	// Only ever touch what this test creates, by exact name.
	cleanup := func() {
		_, _, _ = h.Exec(ctx, "docker rm -f "+name)
		_, _, _ = h.Exec(ctx, "docker volume rm "+runtime.StateVolumePrefix+name)
	}
	cleanup()
	defer cleanup()

	info, err := svc.Start(ctx, rt, h, spec)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Logf("started: %s socket=%s pid=%d", info.Instance, info.Socket, info.PID)

	// registry entry
	ent, ok := mustReg(t, regPath).Get("hsd", "sup-test-e2e/devcontainer")
	if !ok || ent.Owner.Forwarder != "ssh" || ent.Owner.PID != info.PID {
		t.Fatalf("registry entry = %+v ok=%v", ent, ok)
	}
	fi, err := os.Stat(info.Socket)
	if err != nil || fi.Mode().Perm() != 0o600 || fi.Mode()&os.ModeSocket == 0 {
		t.Fatalf("local socket: %v %v", err, fi)
	}

	// talk to the supervisor through the forward, with the token from
	// the file the registry entry points at (never printed)
	tok, err := os.ReadFile(strings.TrimPrefix(ent.TokenRef, "file://"))
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", info.Socket)
		}}, Timeout: 10 * time.Second}
	get := func(path, bearer string) int {
		req, _ := http.NewRequest("GET", "http://hsd"+path, nil)
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(bearer))
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if c := get("/ready", ""); c != 200 {
		t.Errorf("/ready = %d", c)
	}
	if c := get("/v1/whoami", string(tok)); c != 200 {
		t.Errorf("/v1/whoami with the minted token = %d", c)
	}
	if c := get("/v1/whoami", ""); c != 401 {
		t.Errorf("/v1/whoami without a token = %d, want 401", c)
	}

	// account split, as the supervisor reports it
	if out, _, err := h.Exec(ctx, "docker exec "+name+" hsd capabilities show --json"); err != nil ||
		!strings.Contains(out, `"account_split": true`) ||
		!strings.Contains(out, `"journal_isolated": true`) {
		t.Errorf("capabilities: %v\n%s", err, out)
	}
	// the harness uid cannot read the state dir or the token file
	if _, _, err := h.Exec(ctx, "docker exec --user 1001 "+name+" ls /var/lib/hsd"); err == nil {
		t.Error("harness uid can list /var/lib/hsd")
	}

	// a second concurrent connection works and leaves no ssh behind
	if c := get("/ready", ""); c != 200 {
		t.Errorf("second /ready = %d", c)
	}
	// every per-connection ssh is a child of the helper and ends with
	// its connection; the multiplexing master (ControlPersist) is
	// detached from the helper and retired on Stop
	client.CloseIdleConnections() // keep-alive holds a bridged connection open
	time.Sleep(3 * time.Second)
	if out, _ := exec.Command("pgrep", "-P", strconv.Itoa(info.PID)).Output(); strings.TrimSpace(string(out)) != "" {
		t.Errorf("per-connection ssh leaked: %s", out)
	}

	// stop: entry, socket, bridge helper, container all gone
	if err := svc.Stop(ctx, rt, h, spec); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if _, ok := mustReg(t, regPath).Get("hsd", "sup-test-e2e/devcontainer"); ok {
		t.Error("registry entry survived stop")
	}
	if _, err := os.Stat(info.Socket); err == nil {
		t.Error("local socket survived stop")
	}
	if err := exec.Command("kill", "-0", strconv.Itoa(info.PID)).Run(); err == nil {
		t.Error("bridge helper still running")
	}
	if out, _, _ := h.Exec(ctx, "docker inspect --format '{{.State.Running}}' "+name); strings.TrimSpace(out) == "true" {
		t.Error("container still running")
	}
	if out, _, _ := h.Exec(ctx, "ls $HOME/.pod/supervisor/"+name+" 2>/dev/null"); strings.TrimSpace(out) != "" {
		t.Errorf("pod host scratch dir survived stop: %s", out)
	}
	if out, _ := exec.Command("pgrep", "-f", "ssh.*"+name+" hsd bridge").Output(); strings.TrimSpace(string(out)) != "" {
		t.Errorf("bridge ssh processes survived stop: %s", out)
	}
}

func mustReg(t *testing.T, path string) *svcreg.Registry {
	t.Helper()
	r, err := svcreg.NewStore(path).Read()
	if err != nil {
		t.Fatal(err)
	}
	return r
}
