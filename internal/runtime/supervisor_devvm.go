package runtime

import (
	"context"
	"fmt"
	"strings"

	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/domain"
)

// Supervisor in a devvm VM. UNVERIFIED: devvm cannot be vetted before
// 2026-11-27, so the guest's init system, accounts, sudo rules and
// socket permissions are assumptions, covered by fakes only. They
// follow hsd's deploy/hsd.service: a systemd unit `hsd` running as
// user `hsd`, state /var/lib/hsd, socket /run/hsd/hsd.sock (both
// closed to every other account), and passwordless sudo for the VM
// user to run commands as `hsd`. The guest needs only hsd (`hsd ready`, `hsd bridge`).

const (
	vmSock  = "/run/hsd/hsd.sock"
	vmToken = "/tmp/pod-token"
	vmUser  = "hsd"
)

func (devvm) Isolated() bool       { return true }
func (devvm) ScratchHostDir() bool { return true }

func vmAsHSD(cmd string) string { return "sudo -n -u " + vmUser + " " + cmd }

// SupervisorUp readies the project's VM like Prepare does, requires
// the hsd binary in it, and enables the hsd unit when it is not
// active. pod never installs hsd or its unit.
func (d devvm) SupervisorUp(
	ctx context.Context, conn domain.Connector,
	spec SupervisorSpec, _ string,
) (SupervisorTarget, error) {
	hostSpec := Spec{Pod: spec.Pod, Workdir: spec.Workdir, Session: spec.Name()}
	out, stderr, err := conn.Exec(ctx, devvmHostCmd(hostSpec))
	if err != nil {
		return SupervisorTarget{}, devvmHostError(hostSpec, err, out+stderr)
	}
	alias := devvmAlias(out + "\n" + stderr)
	if alias == "" {
		alias = devvmFallbackAlias(devvmMarker(out+"\n"+stderr, "POD_DIR"))
	}

	bin, _, err := conn.Exec(ctx, devvmHop(alias, "command -v hsd"))
	if err != nil || strings.TrimSpace(bin) == "" {
		return SupervisorTarget{}, &output.Error{
			Code: output.CodeNotFound,
			Message: fmt.Sprintf("hsd not found in the devvm VM %s on pod %q",
				alias, spec.Pod),
			SuggestedFix: "install hsd and its systemd unit (deploy/hsd.service " +
				"in the hsd repo) in the VM; pod never installs it",
			ExitCode: 3,
		}
	}
	up := "systemctl is-active --quiet hsd || sudo -n systemctl enable --now hsd"
	if _, stderr, err := conn.Exec(ctx, devvmHop(alias, up)); err != nil {
		return SupervisorTarget{}, fmt.Errorf(
			"start the hsd unit in VM %s: %w %s", alias, err, strings.TrimSpace(stderr))
	}
	return SupervisorTarget{
		ReadyCmd: devvmHop(alias, vmAsHSD("hsd ready --socket "+vmSock)),
		LogsCmd:  devvmHop(alias, "journalctl -u hsd -n 20 --no-pager"),
		DropCmd:  devvmHop(alias, vmAsHSD("rm -f "+vmToken)),
		MintCmd: devvmHop(alias, vmAsHSD("env HSD_STATE_DIR=/var/lib/hsd hsd token create"+
			" --principal user --label pod --out "+vmToken)),
		FetchCmd: func(hostFile string) string {
			return "umask 077; " + devvmHop(alias, vmAsHSD("cat "+vmToken)) +
				" > " + Word(hostFile)
		},
		BridgeCmd: devvmHop(alias, vmAsHSD("hsd bridge --socket "+vmSock)),
	}, nil
}

// SupervisorDown leaves the guest alone: the unit is always-on and
// the VM is per-folder state other sessions may use (see Stop).
func (devvm) SupervisorDown(context.Context, domain.Connector, SupervisorSpec) error {
	return nil
}
