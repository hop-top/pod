package runtime

import (
	"context"
	"fmt"
	"strings"

	"hop.top/pod/internal/domain"
)

// host has no account boundary: the supervisor would run as the same
// user as the harness. SupervisorService refuses it unless the caller
// passes SupervisorSpec.InsecureSameUser, which becomes hsd's
// --insecure-same-user.
func (host) Isolated() bool       { return false }
func (host) ScratchHostDir() bool { return false }

// SupervisorUp runs `hsd serve --insecure-same-user` in a detached
// tmux session on the pod host, state under hostDir/state, socket
// hostDir/hsd.sock (0600, owned by the pod user), reached through
// `hsd bridge` like the other runtimes.
// hsd must be on the pod host's login PATH.
func (host) SupervisorUp(
	ctx context.Context, conn domain.Connector,
	spec SupervisorSpec, hostDir string,
) (SupervisorTarget, error) {
	if !spec.InsecureSameUser {
		return SupervisorTarget{}, fmt.Errorf(
			"host runtime needs the insecure flag (hsd --insecure-same-user)")
	}
	name := spec.Name()
	if !ValidSession(name) {
		return SupervisorTarget{}, fmt.Errorf("invalid sandbox name %q", name)
	}
	if out, _, err := conn.Exec(ctx, HostCheckBinaryCmd("hsd")); err != nil ||
		strings.TrimSpace(out) == "" {
		return SupervisorTarget{}, ErrBinaryMissing("hsd", spec.Pod, HostName)
	}
	state := hostDir + "/state"
	sock := hostDir + "/hsd.sock"
	t := SupervisorTarget{
		ReadyCmd: "bash -lc " + Quote("hsd ready --socket "+sock),
		LogsCmd:  "tmux capture-pane -p -t " + name + " 2>&1 | tail -20",
		DropCmd:  "rm -f " + hostDir + "/pod-token",
		MintCmd: "bash -lc " + Quote("hsd token create --state-dir "+state+
			" --principal user --label pod --out "+hostDir+"/pod-token"),
		FetchCmd: func(hostFile string) string {
			return "umask 077; cat " + hostDir + "/pod-token > " + Word(hostFile)
		},
		BridgeCmd: "bash -lc " + Quote("exec hsd bridge --socket "+sock),
	}
	has, _, err := conn.Exec(ctx, HostHasSessionCmd(name))
	if err != nil {
		return SupervisorTarget{}, fmt.Errorf("probe session: %w", err)
	}
	if strings.TrimSpace(has) == "yes" {
		return t, nil
	}
	inner := "mkdir -p " + state + " && chmod 700 " + state +
		" && hsd state init --state-dir " + state +
		" && exec hsd serve --insecure-same-user --state-dir " + state +
		" --socket " + sock
	cmd := "tmux new-session -d -s " + name + " " + Quote("bash -lc "+Quote(inner))
	if _, stderr, err := conn.Exec(ctx, cmd); err != nil {
		return SupervisorTarget{}, fmt.Errorf("start supervisor session %s: %w %s",
			name, err, strings.TrimSpace(stderr))
	}
	return t, nil
}

// SupervisorDown ends the tmux session; hsd drains on SIGTERM.
func (host) SupervisorDown(
	ctx context.Context, conn domain.Connector, spec SupervisorSpec,
) error {
	name := spec.Name()
	if !ValidSession(name) {
		return fmt.Errorf("invalid sandbox name %q", name)
	}
	_, _, err := conn.Exec(ctx, HostKillCmd(name))
	return err
}
