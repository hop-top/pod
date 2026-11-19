package runtime

import (
	"context"
	"fmt"
	"strings"

	"hop.top/pod/internal/domain"
)

// Inside the container the supervisor listens here (the image's
// entrypoint default); it is never published or bind-mounted.
const (
	containerSock  = "/run/hsd/hsd.sock"
	containerToken = "/tmp/pod-token"
	// StateVolumePrefix prefixes the per-sandbox supervisor state
	// volume (journal, tokens), mounted only into the supervisor
	// container at /var/lib/hsd.
	StateVolumePrefix = "pod-hsd-state-"
	supervisorStop    = "20"
)

// supervisorCaps are the only capabilities the root-in-container
// supervisor keeps: switch to the harness uid, signal its processes,
// chown.
var supervisorCaps = []string{"SETUID", "SETGID", "KILL", "CHOWN"}

func (devcontainer) Isolated() bool   { return true }
func (devcontainer) NeedsRelay() bool { return true }

// SupervisorUp reuses a running supervisor container, starts a
// stopped one, or creates it. The container runs as root with minimal
// capabilities and the image's hsd entrypoint; the harness runs later
// as uid 1001 under the supervisor, and /var/lib/hsd is a volume the
// harness account cannot read.
func (d devcontainer) SupervisorUp(
	ctx context.Context, conn domain.Connector,
	spec SupervisorSpec, _ string,
) (SupervisorTarget, error) {
	name := spec.Name()
	if !ValidSession(name) {
		return SupervisorTarget{}, fmt.Errorf("invalid sandbox name %q", name)
	}
	if spec.Workdir != "" && !validMountPath(spec.Workdir) {
		return SupervisorTarget{}, fmt.Errorf(
			"invalid workdir %q: want an absolute path without ':' or spaces",
			spec.Workdir)
	}
	if err := d.dockerUp(ctx, conn); err != nil {
		return SupervisorTarget{}, fmt.Errorf(
			"docker not usable on the pod host: %w", err)
	}
	if err := d.ensureImage(ctx, conn, spec.Pod); err != nil {
		return SupervisorTarget{}, err
	}
	if err := d.ensureSupervisorContainer(ctx, conn, name, spec); err != nil {
		return SupervisorTarget{}, err
	}
	return d.supervisorTarget(name), nil
}

func (d devcontainer) ensureSupervisorContainer(
	ctx context.Context, conn domain.Connector, name string, spec SupervisorSpec,
) error {
	out, _, err := conn.Exec(ctx,
		"docker inspect --format "+Quote("{{.State.Running}}")+" "+name)
	if err == nil {
		if strings.TrimSpace(out) == "true" {
			return nil
		}
		if _, stderr, err := conn.Exec(ctx, "docker start "+name); err != nil {
			return fmt.Errorf("start container %s: %w %s", name, err,
				strings.TrimSpace(stderr))
		}
		return nil
	}

	run := "docker run -d --init --user 0:0 --cap-drop ALL"
	for _, c := range supervisorCaps {
		run += " --cap-add " + c
	}
	run += " --security-opt no-new-privileges" +
		" --name " + name +
		" --label pod.runtime=" + DevcontainerName +
		" --label pod.supervisor=1" +
		" -v " + StateVolumePrefix + name + ":/var/lib/hsd"
	for _, tool := range sortedTools() {
		run += " -v " + VolumePrefix + tool + ":" + harnessHome[tool]
	}
	if spec.Workdir != "" {
		run += " -v " + Word(spec.Workdir+":"+spec.Workdir)
	}
	run += " " + Word(d.cfg.Image) + " hsd-entrypoint"
	if _, stderr, err := conn.Exec(ctx, run); err != nil {
		return fmt.Errorf("create container %s: %w %s", name, err,
			strings.TrimSpace(stderr))
	}
	// Volumes filled by an earlier image belong to uid 1000.
	var homes []string
	for _, tool := range sortedTools() {
		homes = append(homes, harnessHome[tool])
	}
	if _, stderr, err := conn.Exec(ctx, "docker exec "+name+" chown -R "+
		harnessUID+":"+harnessUID+" "+strings.Join(homes, " ")); err != nil {
		return fmt.Errorf("chown harness homes in %s: %w %s", name, err,
			strings.TrimSpace(stderr))
	}
	return nil
}

func (devcontainer) supervisorTarget(name string) SupervisorTarget {
	return SupervisorTarget{
		ReadyCmd: "docker exec " + name + " curl -fsS --unix-socket " +
			containerSock + " http://hsd/ready",
		LogsCmd: "docker logs --tail 20 " + name + " 2>&1",
		DropCmd: "docker exec " + name + " rm -f " + containerToken,
		MintCmd: "docker exec " + name + " hsd token create --principal user" +
			" --label pod --out " + containerToken,
		FetchCmd: func(hostFile string) string {
			return "umask 077; docker exec " + name + " cat " + containerToken +
				" > " + Word(hostFile)
		},
		BridgeCmd: "docker exec -i " + name + " socat - UNIX-CONNECT:" + containerSock,
	}
}

// SupervisorDown stops the container (SIGTERM, then a bounded wait:
// hsd drains on SIGTERM). The container and its volumes stay; removing
// them is a separate verb.
func (devcontainer) SupervisorDown(
	ctx context.Context, conn domain.Connector, spec SupervisorSpec,
) error {
	name := spec.Name()
	if !ValidSession(name) {
		return fmt.Errorf("invalid sandbox name %q", name)
	}
	_, stderr, err := conn.Exec(ctx, "docker stop -t "+supervisorStop+" "+name)
	if err != nil && !strings.Contains(stderr, "No such container") {
		return fmt.Errorf("stop container %s: %w %s", name, err,
			strings.TrimSpace(stderr))
	}
	return nil
}

func sortedTools() []string {
	return []string{"claude", "codex", "opencode", "pi"}
}
