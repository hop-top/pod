package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"hop.top/kit/go/console/output"
	"hop.top/kit/go/core/xdg"
	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/svcreg"
)

// SupervisorTool is the registry tool name of the session supervisor.
const SupervisorTool = "hsd"

// maxSocketPath is the longest unix socket path that binds on every
// platform pod runs on (macOS sun_path is 104 bytes with the NUL).
const maxSocketPath = 103

// hostDirRe limits the pod-host directory to characters socat and the
// shell pass through untouched.
var hostDirRe = regexp.MustCompile(`^/[A-Za-z0-9_./-]+$`)

// SupervisorSpec names the sandbox whose supervisor pod manages.
type SupervisorSpec struct {
	// Pod is the pod name.
	Pod string
	// Workdir is bind-mounted into the sandbox where the runtime
	// supports it; empty means none.
	Workdir string
	// InsecureSameUser lets a runtime without account isolation (host)
	// run the supervisor and the harness as the same user, passing
	// hsd's --insecure-same-user. Ignored by isolated runtimes.
	InsecureSameUser bool
}

// Name is the sandbox name (container, tmux session): pod-<pod>-hsd.
func (s SupervisorSpec) Name() string { return SessionName(s.Pod, SupervisorTool) }

// instance is the registry instance, "<pod>/<runtime>".
func (s SupervisorSpec) instance(rt string) string {
	return unsafeName.ReplaceAllString(s.Pod, "-") + "/" + rt
}

// SupervisorTarget holds the commands that drive a started
// supervisor. Every command runs on the pod host through the
// Connector; none of them prints the bearer token.
type SupervisorTarget struct {
	// ReadyCmd exits 0 once the supervisor's /ready answers 200.
	ReadyCmd string
	// LogsCmd prints the supervisor's recent log, for failure notes.
	LogsCmd string
	// DropCmd removes the token file in the sandbox (no error when
	// absent); MintCmd writes a new user token there with
	// `hsd token create --out`.
	DropCmd, MintCmd string
	// FetchCmd copies the sandbox token file to hostFile on the pod
	// host, redirecting on the pod host so the secret never reaches
	// the command's stdout.
	FetchCmd func(hostFile string) string
	// BridgeCmd connects its stdio to the supervisor socket. Empty
	// means the socket is already on the pod host at Socket.
	BridgeCmd string
	// Socket is the supervisor socket on the pod host when BridgeCmd
	// is empty.
	Socket string
}

// SupervisorSandbox is the optional half of a Runtime that can host
// the harness session supervisor (hsd). The runtime owns how hsd is
// started inside its boundary; SupervisorService owns everything
// pod-side (token, forward, registry).
type SupervisorSandbox interface {
	Runtime
	// Isolated reports whether the runtime separates the supervisor
	// account from the harness account. A runtime returning false is
	// refused unless SupervisorSpec.InsecureSameUser is set.
	Isolated() bool
	// NeedsRelay reports whether the supervisor socket lives inside
	// the sandbox and must be bridged to a socket on the pod host.
	NeedsRelay() bool
	// SupervisorUp makes sure the sandbox runs hsd, starting it when
	// absent, and returns the commands to drive it. hostDir is the
	// pod-host directory pod keeps this supervisor's files in.
	SupervisorUp(
		ctx context.Context, conn domain.Connector,
		spec SupervisorSpec, hostDir string,
	) (SupervisorTarget, error)
	// SupervisorDown stops the supervisor's sandbox side. No error
	// when it is already gone.
	SupervisorDown(
		ctx context.Context, conn domain.Connector, spec SupervisorSpec,
	) error
}

// Forwarder keeps a local unix socket forwarded to a socket on the
// pod host, in a process that outlives the pod CLI.
type Forwarder interface {
	// Start returns the pid of the process that owns the forward
	// once local exists, mode 0600.
	Start(
		ctx context.Context, cfg *domain.SSHConfig, local, remote string,
	) (pid int, err error)
	// Stop ends the forward owned by pid and removes local. It never
	// signals a pid that is not that forwarder; gone is success.
	Stop(pid int, local string) error
}

// SupervisorConfig tunes SupervisorService. Zero values pick pod's
// defaults.
type SupervisorConfig struct {
	// StateDir is pod's local state directory; supervisor files live
	// under <StateDir>/supervisor/<name>. Default: XDG state "pod".
	StateDir string
	// RegistryPath is hop's registry.json. Default: XDG state "hop",
	// registry/registry.json.
	RegistryPath string
	Forwarder    Forwarder
	Now          func() time.Time
	Sleep        func(time.Duration)
	// ReadyTimeout bounds the wait for /ready (default 60s).
	ReadyTimeout time.Duration
	// Note receives advisory lines (never secrets).
	Note func(format string, args ...any)
}

// SupervisorInfo describes a started supervisor.
type SupervisorInfo struct {
	// Instance is the registry instance, "<pod>/<runtime>".
	Instance string `json:"instance"`
	// Runtime is the runtime that hosts it.
	Runtime string `json:"runtime"`
	// Socket is the local, forwarded unix socket (mode 0600).
	Socket string `json:"socket"`
	// TokenRef is the registry token reference (a file reference).
	TokenRef string `json:"token_ref"`
	// PID is the forwarder process that keeps the endpoint true.
	PID int `json:"pid"`
}

// SupervisorService installs and starts the supervisor in a sandbox,
// forwards its socket to the local machine and publishes the endpoint
// in hop's service registry.
type SupervisorService struct{ cfg SupervisorConfig }

// NewSupervisorService returns a service with defaults filled in.
func NewSupervisorService(cfg SupervisorConfig) *SupervisorService {
	if cfg.Forwarder == nil {
		cfg.Forwarder = SSHForwarder{}
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Sleep == nil {
		cfg.Sleep = time.Sleep
	}
	if cfg.ReadyTimeout <= 0 {
		cfg.ReadyTimeout = 60 * time.Second
	}
	if cfg.Note == nil {
		cfg.Note = func(string, ...any) {}
	}
	return &SupervisorService{cfg: cfg}
}

const readyPoll = 500 * time.Millisecond

// state is what Stop needs from a Start in another process.
type supState struct {
	PID    int    `json:"pid"`
	Socket string `json:"socket"`
}

func (s *SupervisorService) stateDir() (string, error) {
	if s.cfg.StateDir != "" {
		return s.cfg.StateDir, nil
	}
	return xdg.StateDir("pod")
}

func (s *SupervisorService) registry() (*svcreg.Store, error) {
	if s.cfg.RegistryPath != "" {
		return svcreg.NewStore(s.cfg.RegistryPath), nil
	}
	st, err := xdg.StateDir("hop")
	if err != nil {
		return nil, err
	}
	return svcreg.NewStore(filepath.Join(st, "registry", "registry.json")), nil
}

func (s *SupervisorService) localDir(name string) (string, error) {
	st, err := s.stateDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(st, "supervisor", name), nil
}

func sandboxOf(rt Runtime) (SupervisorSandbox, error) {
	sb, ok := rt.(SupervisorSandbox)
	if !ok {
		return nil, &output.Error{
			Code: output.CodeUsage,
			Message: fmt.Sprintf(
				"runtime %q has no supervisor support", rt.Name()),
			SuggestedFix: "use --runtime devvm, devcontainer or host",
			ExitCode:     2,
		}
	}
	return sb, nil
}

// Start runs the supervisor in rt, waits for /ready, mints a token
// into a 0600 file, forwards the socket to a 0600 local socket and
// publishes the registry entry. On any failure it undoes what it
// did here (forward, token, relay, entry); the sandbox itself is
// left for inspection.
func (s *SupervisorService) Start(
	ctx context.Context, rt Runtime, conn domain.Connector, spec SupervisorSpec,
) (SupervisorInfo, error) {
	var zero SupervisorInfo
	sb, err := sandboxOf(rt)
	if err != nil {
		return zero, err
	}
	if !sb.Isolated() && !spec.InsecureSameUser {
		return zero, &output.Error{
			Code: output.CodeUsage,
			Message: fmt.Sprintf(
				"runtime %q is insecure for the supervisor: it runs it and the "+
					"harness as the same user, so approvals and journal integrity "+
					"cannot be enforced",
				rt.Name()),
			SuggestedFix: "use --runtime devvm or devcontainer, or pass the " +
				"insecure flag to accept the risk (hsd --insecure-same-user)",
			ExitCode: 2,
		}
	}
	if sb.Isolated() {
		spec.InsecureSameUser = false
	}
	if conn == nil || conn.SSHConfig() == nil {
		return zero, errors.New(
			"the supervisor endpoint is forwarded over SSH: this pod has no SSH transport")
	}
	name := spec.Name()
	dir, err := s.localDir(name)
	if err != nil {
		return zero, err
	}
	sock := filepath.Join(dir, "hsd.sock")
	if len(sock) > maxSocketPath {
		return zero, fmt.Errorf(
			"local socket path too long (%d > %d bytes): %s; set a shorter XDG_STATE_HOME",
			len(sock), maxSocketPath, sock)
	}
	store, err := s.registry()
	if err != nil {
		return zero, err
	}

	home, err := podHome(ctx, conn)
	if err != nil {
		return zero, err
	}
	hostDir := home + "/.pod/supervisor/" + name
	if !hostDirRe.MatchString(hostDir) {
		return zero, fmt.Errorf("pod host home %q has characters pod does not pass through a shell", home)
	}
	if sb.NeedsRelay() {
		if _, _, err := conn.Exec(ctx, "command -v socat"); err != nil {
			return zero, &output.Error{
				Code:         output.CodeNotFound,
				Message:      "socat not found on the pod host (it relays the supervisor socket)",
				SuggestedFix: "install socat on the pod host, then retry",
				ExitCode:     3,
			}
		}
	}

	if err := os.MkdirAll(dir, 0o700); err != nil {
		return zero, err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return zero, err
	}
	// A restart retires the forwarder of the previous start first.
	if old, ok := readSupState(dir); ok && old.PID > 0 {
		if err := s.cfg.Forwarder.Stop(old.PID, old.Socket); err != nil {
			s.cfg.Note("stop previous forwarder: %v\n", err)
		}
	}

	var undo []func()
	fail := func(err error) (SupervisorInfo, error) {
		for i := len(undo) - 1; i >= 0; i-- {
			undo[i]()
		}
		return zero, err
	}

	t, err := sb.SupervisorUp(ctx, conn, spec, hostDir)
	if err != nil {
		return fail(err)
	}
	if err := s.waitReady(ctx, conn, rt.Name(), t); err != nil {
		return fail(err)
	}

	remote := t.Socket
	if t.BridgeCmd != "" {
		remote = hostDir + "/hsd.sock"
		undo = append(undo, func() { _, _, _ = conn.Exec(ctx, relayStopCmd(hostDir)) })
		if _, stderr, err := conn.Exec(ctx, relayStartCmd(hostDir, t.BridgeCmd)); err != nil {
			return fail(fmt.Errorf("start relay on the pod host: %w %s",
				err, clip(stderr)))
		}
	}

	tokPath := filepath.Join(dir, "token")
	undo = append(undo, func() { _ = os.Remove(tokPath) })
	if err := s.fetchToken(ctx, conn, rt.Name(), t, hostDir, dir, tokPath); err != nil {
		return fail(err)
	}

	pid, err := s.cfg.Forwarder.Start(ctx, conn.SSHConfig(), sock, remote)
	if err != nil {
		return fail(fmt.Errorf("forward supervisor socket: %w", err))
	}
	undo = append(undo, func() { _ = s.cfg.Forwarder.Stop(pid, sock) })
	if err := os.Chmod(sock, 0o600); err != nil {
		return fail(fmt.Errorf("local socket: %w", err))
	}
	if fi, err := os.Stat(sock); err != nil || fi.Mode().Perm() != 0o600 {
		return fail(fmt.Errorf("local socket %s is not mode 0600", sock))
	}

	now := s.cfg.Now().UTC()
	ent := svcreg.Entry{
		Tool:        SupervisorTool,
		Instance:    spec.instance(rt.Name()),
		Kind:        svcreg.KindRemote,
		Transport:   svcreg.TransportUnix,
		Address:     sock,
		TokenRef:    svcreg.FileRef(tokPath),
		Health:      svcreg.Health{Status: svcreg.HealthUp, CheckedAt: now},
		PublishedAt: now,
		Owner:       svcreg.Owner{PID: pid, Forwarder: "ssh"},
	}
	if err := store.Upsert(ent); err != nil {
		return fail(fmt.Errorf("publish registry entry: %w", err))
	}
	if err := writeSupState(dir, supState{PID: pid, Socket: sock}); err != nil {
		_, _ = store.Remove(ent.Tool, ent.Instance)
		return fail(err)
	}
	return SupervisorInfo{
		Instance: ent.Instance, Runtime: rt.Name(),
		Socket: sock, TokenRef: ent.TokenRef, PID: pid,
	}, nil
}

// Stop retires the forward, removes the registry entry and the local
// files, stops the relay and the sandbox side. Every step runs even
// when an earlier one fails; the registry entry is removed first so a
// half-failed stop never leaves a published endpoint behind.
func (s *SupervisorService) Stop(
	ctx context.Context, rt Runtime, conn domain.Connector, spec SupervisorSpec,
) error {
	sb, err := sandboxOf(rt)
	if err != nil {
		return err
	}
	name := spec.Name()
	dir, err := s.localDir(name)
	if err != nil {
		return err
	}
	store, err := s.registry()
	if err != nil {
		return err
	}
	var errs []error
	if _, err := store.Remove(SupervisorTool, spec.instance(rt.Name())); err != nil {
		errs = append(errs, fmt.Errorf("remove registry entry: %w", err))
	}
	if st, ok := readSupState(dir); ok && st.PID > 0 {
		if err := s.cfg.Forwarder.Stop(st.PID, st.Socket); err != nil {
			errs = append(errs, fmt.Errorf("stop forwarder: %w", err))
		}
	}
	if sb.NeedsRelay() && conn != nil {
		if home, err := podHome(ctx, conn); err != nil {
			errs = append(errs, err)
		} else {
			hostDir := home + "/.pod/supervisor/" + name
			if _, _, err := conn.Exec(ctx, relayStopCmd(hostDir)); err != nil {
				errs = append(errs, fmt.Errorf("stop relay: %w", err))
			}
			if hostDirRe.MatchString(hostDir) {
				if _, _, err := conn.Exec(ctx, "rm -rf "+hostDir); err != nil {
					errs = append(errs, fmt.Errorf("remove pod host dir: %w", err))
				}
			}
		}
	}
	if conn != nil {
		if err := sb.SupervisorDown(ctx, conn, spec); err != nil {
			errs = append(errs, err)
		}
	}
	if err := os.RemoveAll(dir); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (s *SupervisorService) waitReady(
	ctx context.Context, conn domain.Connector, rt string, t SupervisorTarget,
) error {
	n := int(s.cfg.ReadyTimeout / readyPoll)
	if n < 1 {
		n = 1
	}
	for i := 0; i < n; i++ {
		if _, _, err := conn.Exec(ctx, t.ReadyCmd); err == nil {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		s.cfg.Sleep(readyPoll)
	}
	logs := ""
	if t.LogsCmd != "" {
		out, errOut, _ := conn.Exec(ctx, t.LogsCmd)
		logs = clip(out + errOut)
	}
	return fmt.Errorf("supervisor in %s not ready after %s; log: %s",
		rt, s.cfg.ReadyTimeout, logs)
}

// fetchToken mints a user token inside the sandbox into a file,
// copies it to a pod-host file by redirection, downloads it with the
// transport's file copy, then removes both copies. The secret is never
// in a command line, an Exec result that pod reads, a note or an
// error: failures report the exit status only.
func (s *SupervisorService) fetchToken(
	ctx context.Context, conn domain.Connector, rt string,
	t SupervisorTarget, hostDir, localDir, tokPath string,
) error {
	hostTmp := hostDir + "/token.tmp"
	_, _, _ = conn.Exec(ctx, t.DropCmd)
	defer func() {
		_, _, _ = conn.Exec(ctx, t.DropCmd)
		_, _, _ = conn.Exec(ctx, "rm -f "+hostTmp)
	}()
	if _, _, err := conn.Exec(ctx, "mkdir -p "+hostDir+" && chmod 700 "+hostDir); err != nil {
		return fmt.Errorf("prepare pod host dir: %w", err)
	}
	if _, _, err := conn.Exec(ctx, t.MintCmd); err != nil {
		return fmt.Errorf("mint supervisor token in %s: %w", rt, exitOnly(err))
	}
	if _, _, err := conn.Exec(ctx, t.FetchCmd(hostTmp)); err != nil {
		return fmt.Errorf("copy supervisor token out of %s: %w", rt, exitOnly(err))
	}
	tmp := filepath.Join(localDir, "token.tmp")
	if err := conn.Download(ctx, hostTmp, tmp); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("download supervisor token: %w", exitOnly(err))
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	fi, err := os.Stat(tmp)
	if err != nil || fi.Size() == 0 {
		_ = os.Remove(tmp)
		return errors.New("downloaded supervisor token is empty")
	}
	return os.Rename(tmp, tokPath)
}

// exitOnly reduces a transport error to what cannot carry command
// output: the exit status when there is one, a generic phrase
// otherwise.
func exitOnly(err error) error {
	var ec interface{ ExitCode() int }
	if errors.As(err, &ec) {
		return fmt.Errorf("exit status %d", ec.ExitCode())
	}
	return errors.New("command failed")
}

func podHome(ctx context.Context, conn domain.Connector) (string, error) {
	out, _, err := conn.Exec(ctx, `printf %s "$HOME"`)
	home := strings.TrimSpace(out)
	if err != nil || !strings.HasPrefix(home, "/") {
		return "", errors.New("cannot resolve the home directory on the pod host")
	}
	return strings.TrimRight(home, "/"), nil
}

// relayStartCmd runs on the pod host: it writes a bridge script,
// starts socat listening on hostDir/hsd.sock (0600) in the background
// and waits for the socket. The script keeps the bridge command out of
// socat's own address parsing.
func relayStartCmd(hostDir, bridge string) string {
	sock := hostDir + "/hsd.sock"
	return "mkdir -p " + hostDir + " && chmod 700 " + hostDir + " && " +
		relayStopCmd(hostDir) + " && " +
		"printf '%s\\n' " + Quote("#!/bin/sh") + " " + Quote("exec "+bridge) +
		" > " + hostDir + "/bridge.sh && chmod 700 " + hostDir + "/bridge.sh && " +
		"(nohup socat UNIX-LISTEN:" + sock + ",fork,mode=0600 EXEC:" +
		hostDir + "/bridge.sh </dev/null >" + hostDir + "/relay.log 2>&1 & " +
		"echo $! > " + hostDir + "/relay.pid) && " +
		"i=0; while [ ! -S " + sock + " ] && [ $i -lt 50 ]; do sleep 0.1; i=$((i+1)); done; " +
		"test -S " + sock
}

// relayStopCmd kills the relay recorded in hostDir/relay.pid when the
// pid still names a socat on that socket, then removes its files.
func relayStopCmd(hostDir string) string {
	sock := hostDir + "/hsd.sock"
	return "if [ -f " + hostDir + "/relay.pid ]; then p=$(cat " + hostDir + "/relay.pid); " +
		`case "$(ps -o command= -p "$p" 2>/dev/null)" in *` + sock +
		`*) kill "$p" 2>/dev/null;; esac; fi; ` +
		"rm -f " + hostDir + "/relay.pid " + sock
}

func clip(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 2048 {
		s = s[len(s)-2048:]
	}
	return s
}

func readSupState(dir string) (supState, bool) {
	b, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil {
		return supState{}, false
	}
	var st supState
	if json.Unmarshal(b, &st) != nil {
		return supState{}, false
	}
	return st, true
}

func writeSupState(dir string, st supState) error {
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, "state.json.tmp")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, "state.json"))
}
