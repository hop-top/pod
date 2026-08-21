package cli

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"hop.top/pod/internal/computeruse"
	"hop.top/pod/internal/config"
	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/ssh"
)

// --- the production driver -------------------------------------------

// fakeStackClient replays canned probe output and records every remote
// script, so the production driver can be exercised without SSH.
type fakeStackClient struct {
	Commands []string
	// Live makes the health probe report a running stack.
	Live bool
	// ExecErr fails every remote command.
	ExecErr error
}

func (c *fakeStackClient) Connect(
	context.Context, *domain.Pod, *domain.SSHConfig, ssh.ConnectOptions,
) error {
	return nil
}

func (c *fakeStackClient) Exec(
	ctx context.Context,
	_ *domain.Pod,
	_ *domain.SSHConfig,
	cmd []string,
	_ ssh.ExecOptions,
) ([]byte, error) {
	out, _, err := c.execScript(ctx, strings.Join(cmd, " "))
	return []byte(out), err
}

// execScript is the Connector-shaped body: the provisioner runs the
// display stack through domain.Connector.Exec now, so this is the path
// the recorded scripts actually arrive on.
func (c *fakeStackClient) execScript(
	_ context.Context, script string,
) (string, string, error) {
	c.Commands = append(c.Commands, script)
	if c.ExecErr != nil {
		return "", "", c.ExecErr
	}
	// The binary preflight: this pod carries the TigerVNC stack, so
	// echo back what the real probe would. Matched on the probe's own
	// marker, not "command -v" — start scripts resolve the noVNC
	// bridge with that too, and would be answered by mistake.
	if strings.Contains(script, ": pod-computer-use-probe") {
		return "Xvnc\nvncpasswd\nnovnc_proxy\n", "", nil
	}
	if strings.Contains(script, "xdpyinfo") {
		if !c.Live {
			// A failed probe is how "no stack" reaches Ensure.
			return "", "", errors.New("no stack")
		}
		return "1 5901 6080\n", "", nil
	}
	return "", "", nil
}

func (c *fakeStackClient) count(substr string) int {
	n := 0
	for _, s := range c.Commands {
		if strings.Contains(s, substr) {
			n++
		}
	}
	return n
}

// sshDriver builds a production driver over a fake client and a session
// store rooted in a temp dir, so nothing touches real state.
func sshDriver(
	t *testing.T, client *fakeStackClient,
) *sshDisplayDriver {
	t.Helper()
	// Both XDG roots are redirected: the store resolves its path
	// through XDG_STATE_HOME, and the local-port lookup reads the
	// config file under XDG_CONFIG_HOME.
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	store, err := computeruse.NewSessionStore("")
	if err != nil {
		t.Fatalf("session store: %v", err)
	}
	return &sshDisplayDriver{
		prov:  computeruse.NewProvisioner(client),
		store: store,
	}
}

// tunnelConn is the sshonly shape: SSH details plus a working
// forward. Both are needed — the driver gates the tunnel on
// forwarding and reaches for SSHConfig to run the stack.
func tunnelConn() domain.Connector { return tunnelConnFor(nil) }

// tunnelConnFor is tunnelConn with a scripted stack behind Exec.
func tunnelConnFor(c *fakeStackClient) domain.Connector {
	return &stubConnector{
		ssh:      &domain.SSHConfig{Host: "10.0.0.1", Port: 22, User: "pod"},
		forwards: true,
		stack:    c,
	}
}

func cuDomainPod() *domain.Pod {
	return &domain.Pod{
		ID:   "pod_1",
		Name: "rig",
		Spec: domain.PodSpec{
			Provider:    domain.ProviderSSH,
			ComputerUse: true,
		},
	}
}

// The driver's whole reason to exist is that a second start must not
// stack a second Xvnc on the first.
func TestSSHDriverUpTwiceStartsOneXvnc(t *testing.T) {
	client := &fakeStackClient{}
	d := sshDriver(t, client)
	pod, conn := cuDomainPod(), tunnelConnFor(client)
	ctx := context.Background()

	first, reused, err := d.Up(ctx, pod, conn)
	if err != nil {
		t.Fatalf("first Up: %v", err)
	}
	if reused {
		t.Error("first Up reported reuse")
	}
	if first.ViewURL() == "" {
		t.Error("first Up produced no view URL")
	}

	// The stack the first Up left behind is now live.
	client.Live = true

	second, reused, err := d.Up(ctx, pod, conn)
	if err != nil {
		t.Fatalf("second Up: %v", err)
	}
	if !reused {
		t.Error("second Up did not reuse the live stack")
	}
	if n := client.count("Xvnc :"); n != 1 {
		t.Fatalf("Xvnc starts = %d, want 1", n)
	}
	if second.LocalPort != first.LocalPort {
		t.Errorf("reuse moved the local port %d -> %d",
			first.LocalPort, second.LocalPort)
	}
	if second.ID != first.ID {
		t.Errorf("reuse replaced the session %q -> %q",
			first.ID, second.ID)
	}
}

func TestSSHDriverDownClearsSession(t *testing.T) {
	client := &fakeStackClient{}
	d := sshDriver(t, client)
	pod, conn := cuDomainPod(), tunnelConnFor(client)
	ctx := context.Background()

	if _, _, err := d.Up(ctx, pod, conn); err != nil {
		t.Fatalf("Up: %v", err)
	}
	if _, err := d.store.Get(pod.ID); err != nil {
		t.Fatalf("Up recorded no session: %v", err)
	}

	if err := d.Down(
		ctx, pod, conn, computeruse.ReasonPodDestroyed,
	); err != nil {
		t.Fatalf("Down: %v", err)
	}
	if _, err := d.store.Get(pod.ID); !errors.Is(
		err, computeruse.ErrNoSession,
	) {
		t.Errorf("Down left session state behind: %v", err)
	}
	if n := client.count("vncserver -kill"); n != 1 {
		t.Errorf("teardown scripts = %d, want 1", n)
	}
}

// A remote teardown that failed must still clear local state: a record
// naming a tunnel that may be gone is worse than no record.
func TestSSHDriverDownClearsSessionEvenWhenTeardownFails(t *testing.T) {
	client := &fakeStackClient{}
	d := sshDriver(t, client)
	pod, conn := cuDomainPod(), tunnelConnFor(client)
	ctx := context.Background()

	if _, _, err := d.Up(ctx, pod, conn); err != nil {
		t.Fatalf("Up: %v", err)
	}
	client.ExecErr = errors.New("ssh: connection refused")

	if err := d.Down(
		ctx, pod, conn, computeruse.ReasonPodStopped,
	); err == nil {
		t.Fatal("Down hid a failing teardown")
	}
	if _, err := d.store.Get(pod.ID); !errors.Is(
		err, computeruse.ErrNoSession,
	) {
		t.Errorf("failed teardown left session state behind: %v", err)
	}
}

// Down on a pod that never had a display converges silently — there is
// nothing to tear down and nothing to clear.
func TestSSHDriverDownWithoutSessionConverges(t *testing.T) {
	client := &fakeStackClient{}
	d := sshDriver(t, client)
	if err := d.Down(
		context.Background(), cuDomainPod(), tunnelConn(),
		computeruse.ReasonPodStopped,
	); err != nil {
		t.Fatalf("Down with no session: %v", err)
	}
}

// A reused stack keeps its session, and reuse is itself a heartbeat:
// the pod is demonstrably being used, so the idle reaper must not
// carry off the viewer it just re-attached to.
func TestSSHDriverReuseTouchesSession(t *testing.T) {
	client := &fakeStackClient{}
	d := sshDriver(t, client)
	pod, conn := cuDomainPod(), tunnelConnFor(client)
	ctx := context.Background()

	if _, _, err := d.Up(ctx, pod, conn); err != nil {
		t.Fatalf("first Up: %v", err)
	}
	// Backdate the heartbeat past any plausible idle timeout.
	stale, err := d.store.Get(pod.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	stale.LastSeen = time.Now().UTC().Add(-2 * time.Hour)
	if err := d.store.Save(stale); err != nil {
		t.Fatalf("Save: %v", err)
	}

	client.Live = true
	if _, reused, err := d.Up(ctx, pod, conn); err != nil || !reused {
		t.Fatalf("second Up: reused=%v err=%v", reused, err)
	}

	idle, err := d.store.IdleSince(time.Now().UTC(), time.Hour)
	if err != nil {
		t.Fatalf("IdleSince: %v", err)
	}
	if len(idle) != 0 {
		t.Errorf("reuse left the session reapable as idle: %+v", idle)
	}
}

// A GUI view is nothing but a tunnel. If the forward cannot be opened
// the driver must say so rather than record a session whose URL points
// at a port nothing is listening on.
func TestSSHDriverUpFailsWithoutATunnel(t *testing.T) {
	client := &fakeStackClient{}
	d := sshDriver(t, client)
	pod := cuDomainPod()

	// A connector with no SSH config cannot forward. The driver
	// normally never sees one — manageDisplay skips those pods — but
	// the failure must be an error, never a session.
	_, _, err := d.Up(context.Background(), pod, &stubConnector{})
	if !errors.Is(err, computeruse.ErrNoTunnel) {
		t.Fatalf("err = %v, want ErrNoTunnel", err)
	}
	if _, getErr := d.store.Get(pod.ID); !errors.Is(
		getErr, computeruse.ErrNoSession,
	) {
		t.Errorf("a failed tunnel recorded a session anyway: %v",
			getErr)
	}
}

// A stack that would not come up is an error out of the driver. It is
// manageDisplay's job to keep that from failing the pod verb; the
// driver's job is to report it rather than hand back an empty session.
func TestSSHDriverUpReportsProvisionFailure(t *testing.T) {
	client := &fakeStackClient{
		ExecErr: errors.New("Xvnc: command not found"),
	}
	d := sshDriver(t, client)
	pod := cuDomainPod()

	sess, reused, err := d.Up(
		context.Background(), pod, tunnelConnFor(client))
	if err == nil {
		t.Fatal("Up hid a failing provision")
	}
	if !strings.Contains(err.Error(), "command not found") {
		t.Errorf("error lost the cause: %v", err)
	}
	if reused || sess.ID != "" {
		t.Errorf("failed Up returned a session: %+v (reused=%v)",
			sess, reused)
	}
	if _, getErr := d.store.Get(pod.ID); !errors.Is(
		getErr, computeruse.ErrNoSession,
	) {
		t.Errorf("failed Up recorded a session anyway: %v", getErr)
	}
}

// --- events ----------------------------------------------------------

// recordingPublisher captures published events. cmd/pod wires a nil
// publisher today, so this is what a bus will see once one is attached.
type recordingPublisher struct {
	Topics   []string
	Payloads []any
}

func (p *recordingPublisher) Publish(
	_ context.Context, topic string, payload any,
) error {
	p.Topics = append(p.Topics, topic)
	p.Payloads = append(p.Payloads, payload)
	return nil
}

func TestSSHDriverPublishesLifecycleEvents(t *testing.T) {
	client := &fakeStackClient{}
	d := sshDriver(t, client)
	pub := &recordingPublisher{}
	d.pub = pub
	pod, conn := cuDomainPod(), tunnelConnFor(client)
	ctx := context.Background()

	sess, _, err := d.Up(ctx, pod, conn)
	if err != nil {
		t.Fatalf("Up: %v", err)
	}
	if err := d.Down(
		ctx, pod, conn, computeruse.ReasonPodStopped,
	); err != nil {
		t.Fatalf("Down: %v", err)
	}

	want := []string{
		computeruse.TopicStarted, computeruse.TopicStopped,
	}
	if len(pub.Topics) != len(want) {
		t.Fatalf("topics = %v, want %v", pub.Topics, want)
	}
	for i, w := range want {
		if pub.Topics[i] != w {
			t.Errorf("topic[%d] = %q, want %q",
				i, pub.Topics[i], w)
		}
	}

	started, ok := pub.Payloads[0].(computeruse.StartedEvent)
	if !ok {
		t.Fatalf("started payload = %T", pub.Payloads[0])
	}
	if started.SessionID != sess.ID {
		t.Errorf("started session = %q, want %q",
			started.SessionID, sess.ID)
	}
	if started.LocalPort != sess.LocalPort {
		t.Errorf("started local_port = %d, want %d",
			started.LocalPort, sess.LocalPort)
	}

	stopped, ok := pub.Payloads[1].(computeruse.StoppedEvent)
	if !ok {
		t.Fatalf("stopped payload = %T", pub.Payloads[1])
	}
	// The stopped event must name the session that actually ran, so
	// a consumer can pair it with the started event.
	if stopped.SessionID != sess.ID {
		t.Errorf("stopped session = %q, want %q",
			stopped.SessionID, sess.ID)
	}
	if stopped.Reason != computeruse.ReasonPodStopped {
		t.Errorf("stopped reason = %q, want %q",
			stopped.Reason, computeruse.ReasonPodStopped)
	}
	if stopped.Mode != computeruse.ModeGUI {
		t.Errorf("stopped mode = %q, want %q",
			stopped.Mode, computeruse.ModeGUI)
	}
}

// A pod with no recorded session has nothing to report stopped: there
// is no session id to name and no start time to measure against.
func TestSSHDriverPublishesNoStoppedWithoutSession(t *testing.T) {
	d := sshDriver(t, &fakeStackClient{})
	pub := &recordingPublisher{}
	d.pub = pub

	if err := d.Down(
		context.Background(), cuDomainPod(), tunnelConn(),
		computeruse.ReasonPodDestroyed,
	); err != nil {
		t.Fatalf("Down: %v", err)
	}
	if len(pub.Topics) != 0 {
		t.Errorf("published %v for a pod with no session", pub.Topics)
	}
}

// TestSSHDriverDownKillsAForwardItDidNotOpen pins the leak fix: the
// usual shape is one process opening the forward and a LATER one
// tearing it down, so the in-memory closer map is empty and the
// recorded pid is the only handle on the socat still holding the port.
func TestSSHDriverDownKillsAForwardItDidNotOpen(t *testing.T) {
	// A real process that outlives its parent, standing in for the
	// reparented socat.
	proc := exec.Command("sleep", "30")
	if err := proc.Start(); err != nil {
		t.Fatalf("spawn: %v", err)
	}
	pid := proc.Process.Pid
	t.Cleanup(func() { _ = proc.Process.Kill(); _, _ = proc.Process.Wait() })

	client := &fakeStackClient{Live: true}
	d := sshDriver(t, client)
	pod := cuDomainPod()

	// A session recorded by an earlier command: no closer in the
	// map, only the pid on disk.
	if err := d.store.Save(computeruse.Session{
		ID:         "sess-1",
		PodID:      pod.ID,
		PodName:    pod.Name,
		Mode:       computeruse.ModeGUI,
		LocalPort:  62089,
		RemotePort: 6080,
		Display:    1,
		ForwardPID: pid,
		StartedAt:  time.Now().UTC(),
		LastSeen:   time.Now().UTC(),
	}); err != nil {
		t.Fatalf("seed session: %v", err)
	}

	if err := d.Down(
		context.Background(), pod, tunnelConnFor(client),
		computeruse.ReasonPodStopped,
	); err != nil {
		t.Fatalf("Down: %v", err)
	}

	// The forward must be gone. Wait() reaps it; a still-running
	// process would keep holding the local port.
	done := make(chan error, 1)
	go func() { _, err := proc.Process.Wait(); done <- err }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Down left the forward running; the local port leaks")
	}
}

// TestSSHDriverPublishesToAConfiguredEventLog is the end-to-end half
// of the events work: the payloads and topics were implemented long
// before anything consumed them, because cmd/pod handed the driver a
// nil publisher and Publish absorbs nil. This asserts that a
// configured log actually receives the viewer lifecycle.
func TestSSHDriverPublishesToAConfiguredEventLog(t *testing.T) {
	client := &fakeStackClient{}
	d := sshDriver(t, client)

	// sshDriver redirects XDG_CONFIG_HOME itself, so the event log
	// is configured AFTER it, into the dir the driver will read.
	dir := os.Getenv("XDG_CONFIG_HOME")
	logPath := filepath.Join(dir, "events.jsonl")
	if err := config.Init(); err != nil {
		t.Fatalf("config init: %v", err)
	}
	if err := config.Set(
		config.KeyComputerUseEventLog, logPath,
	); err != nil {
		t.Fatalf("config set: %v", err)
	}
	// Rebuild the driver through the production constructor so this
	// exercises the real wiring: assigning d.pub by hand would pass
	// even if newDisplayDriver never attached a publisher at all.
	built, skip, err := newDisplayDriver(resolvedConnector{
		Pod:  cuDomainPod(),
		Conn: tunnelConnFor(client),
	})
	if err != nil || skip != "" {
		t.Fatalf("newDisplayDriver: err=%v skip=%q", err, skip)
	}
	wired, ok := built.(*sshDisplayDriver)
	if !ok {
		t.Fatalf("driver is %T", built)
	}
	if wired.pub == nil {
		t.Fatal("newDisplayDriver attached no publisher despite a " +
			"configured event log")
	}
	d.pub = wired.pub

	pod, conn := cuDomainPod(), tunnelConnFor(client)
	if _, _, err := d.Up(context.Background(), pod, conn); err != nil {
		t.Fatalf("Up: %v", err)
	}
	if err := d.Down(
		context.Background(), pod, conn, computeruse.ReasonPodStopped,
	); err != nil {
		t.Fatalf("Down: %v", err)
	}

	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("no event log was written: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 2 {
		t.Fatalf("events = %d; want 2 (started, stopped):\n%s",
			len(lines), raw)
	}
	for i, want := range []string{
		computeruse.TopicStarted, computeruse.TopicStopped,
	} {
		if !strings.Contains(lines[i], want) {
			t.Errorf("event %d = %s; want topic %s",
				i, lines[i], want)
		}
	}
}

// TestSSHDriverPublishesOnAReusedStack pins the case the first cut
// missed: a repeat `pod start` returns the recorded session early, and
// emitting nothing there would make the event log claim a viewer was
// opened once when it was opened every time.
func TestSSHDriverPublishesOnAReusedStack(t *testing.T) {
	client := &fakeStackClient{Live: true}
	d := sshDriver(t, client)

	dir := os.Getenv("XDG_CONFIG_HOME")
	logPath := filepath.Join(dir, "events.jsonl")
	if err := config.Init(); err != nil {
		t.Fatalf("config init: %v", err)
	}
	if err := config.Set(
		config.KeyComputerUseEventLog, logPath,
	); err != nil {
		t.Fatalf("config set: %v", err)
	}
	pub, _ := eventPublisher()
	d.pub = pub

	pod, conn := cuDomainPod(), tunnelConnFor(client)
	if _, _, err := d.Up(context.Background(), pod, conn); err != nil {
		t.Fatalf("first Up: %v", err)
	}
	_, reused, err := d.Up(context.Background(), pod, conn)
	if err != nil {
		t.Fatalf("second Up: %v", err)
	}
	if !reused {
		t.Fatal("second Up did not reuse the live stack")
	}

	raw, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("no event log: %v", err)
	}
	n := strings.Count(string(raw), computeruse.TopicStarted)
	if n != 2 {
		t.Errorf("started events = %d; want 2 — a reused stack is "+
			"still a viewer being opened:\n%s", n, raw)
	}
}
