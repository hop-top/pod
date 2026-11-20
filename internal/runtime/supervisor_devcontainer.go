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

func (devcontainer) Isolated() bool       { return true }
func (devcontainer) ScratchHostDir() bool { return true }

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
		if err := d.prepareHomes(ctx, conn, name); err != nil {
			return err
		}
		if _, stderr, err := conn.Exec(ctx, "docker start "+name); err != nil {
			return fmt.Errorf("start container %s: %w %s", name, err,
				strings.TrimSpace(stderr))
		}
		return nil
	}

	if err := d.prepareHomes(ctx, conn, name); err != nil {
		return err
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
		run += " -v " + d.volumePrefix() + tool + ":" + harnessHome[tool]
	}
	if spec.Workdir != "" {
		run += " -v " + Word(spec.Workdir+":"+spec.Workdir)
	}
	run += " " + Word(d.cfg.Image) + " hsd-entrypoint"
	if _, stderr, err := conn.Exec(ctx, run); err != nil {
		return fmt.Errorf("create container %s: %w %s", name, err,
			strings.TrimSpace(stderr))
	}
	return nil
}

// HomeVolumes is the per-harness home volume name for a prefix.
func homeVolume(prefix, tool string) string { return prefix + tool }

func (d devcontainer) volumePrefix() string {
	if d.cfg.VolumePrefix != "" {
		return d.cfg.VolumePrefix
	}
	return VolumePrefix
}

// prepareHomes makes every harness home volume root owned by the
// harness uid and 0700 BEFORE the supervisor starts: hsd binds the
// home at launch and refuses a home it cannot own, so the volume must
// be right first (and a fresh volume is root-owned). It runs a
// one-shot container off the harness image with only CHOWN, FOWNER and
// DAC_OVERRIDE, no network, mounting just the home volumes. It only
// changes owner and mode: contents are never deleted or rewritten, and
// a volume that is already right is left as it is (idempotent).
func (d devcontainer) prepareHomes(
	ctx context.Context, conn domain.Connector, name string,
) error {
	prep := name + "-prep"
	// A crashed earlier prep may still hold the name.
	_, _, _ = conn.Exec(ctx, "docker rm -f "+prep)
	var homes []string
	run := "docker run --rm --name " + prep +
		" --user 0:0 --network none --cap-drop ALL" +
		" --cap-add CHOWN --cap-add FOWNER --cap-add DAC_OVERRIDE" +
		" --security-opt no-new-privileges --entrypoint sh"
	for _, tool := range sortedTools() {
		run += " -v " + homeVolume(d.volumePrefix(), tool) + ":" + harnessHome[tool]
		homes = append(homes, harnessHome[tool])
	}
	list := strings.Join(homes, " ")
	script := "chown -R " + harnessUID + ":" + harnessUID + " " + list +
		" && chmod 0700 " + list
	run += " " + Word(d.cfg.Image) + " -c " + Quote(script)
	if _, stderr, err := conn.Exec(ctx, run); err != nil {
		return fmt.Errorf("prepare harness homes for %s: %w %s", name, err,
			strings.TrimSpace(stderr))
	}
	return nil
}

// SecretExec runs script as root (the supervisor user) in the
// supervisor container; the harness account is uid 1001 and has no
// path to /var/lib/hsd.
func (devcontainer) SecretExec(spec SupervisorSpec, stdin bool, script string) string {
	flags := " "
	if stdin {
		flags = " -i "
	}
	return "docker exec" + flags + "-u 0:0 " + spec.Name() + " sh -c " + Quote(script)
}

func (devcontainer) supervisorTarget(name string) SupervisorTarget {
	return SupervisorTarget{
		ReadyCmd: "docker exec " + name + " hsd ready --socket " + containerSock,
		LogsCmd:  "docker logs --tail 20 " + name + " 2>&1",
		DropCmd:  "docker exec " + name + " rm -f " + containerToken,
		MintCmd: "docker exec " + name + " hsd token create --principal user" +
			" --label pod --out " + containerToken,
		FetchCmd: func(hostFile string) string {
			return "umask 077; docker exec " + name + " cat " + containerToken +
				" > " + Word(hostFile)
		},
		BridgeCmd: "docker exec -i " + name + " hsd bridge --socket " + containerSock,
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

// SupervisorInspect reports whether the supervisor container exists,
// runs, which image id it was created from and which id the
// configured image resolves to now. Read-only. An absent container is
// a state, not an error.
func (d devcontainer) SupervisorInspect(
	ctx context.Context, conn domain.Connector, spec SupervisorSpec,
) (SandboxState, error) {
	name := spec.Name()
	if !ValidSession(name) {
		return SandboxState{}, fmt.Errorf("invalid sandbox name %q", name)
	}
	var st SandboxState
	out, stderr, err := conn.Exec(ctx, "docker container inspect --format "+
		Quote("{{.State.Running}} {{.Image}}")+" "+name)
	switch {
	case err == nil:
		run, img, _ := strings.Cut(strings.TrimSpace(out), " ")
		st.Exists, st.Running = true, run == "true"
		if imageID.MatchString(img) {
			st.Image = img
		}
	case strings.Contains(stderr, "No such"):
		// absent: Exists stays false
	default:
		return SandboxState{}, fmt.Errorf("inspect container %s: %w %s", name, err,
			strings.TrimSpace(stderr))
	}
	cfg, _, cerr := conn.Exec(ctx,
		"docker image inspect --format "+Quote("{{.Id}}")+" "+Word(d.cfg.Image))
	if cerr == nil && imageID.MatchString(strings.TrimSpace(cfg)) {
		st.ConfiguredImage = strings.TrimSpace(cfg)
	}
	return st, nil
}

// SupervisorRemove removes the stopped supervisor container, by exact
// name and without -v or -f: named volumes (harness homes, hsd state,
// declared secrets) are never touched and a running container is
// refused by docker.
func (devcontainer) SupervisorRemove(
	ctx context.Context, conn domain.Connector, spec SupervisorSpec,
) error {
	name := spec.Name()
	if !ValidSession(name) {
		return fmt.Errorf("invalid sandbox name %q", name)
	}
	if _, stderr, err := conn.Exec(ctx, "docker rm "+name); err != nil {
		return fmt.Errorf("remove container %s: %w %s", name, err,
			strings.TrimSpace(stderr))
	}
	return nil
}
