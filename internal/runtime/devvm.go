package runtime

import (
	"context"
	"fmt"
	"path"
	"regexp"
	"strings"

	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/domain"
)

// DevvmName is the registry name of the devvm runtime.
const DevvmName = "devvm"

func init() { Register(devvm{}) }

// devvmSupported is the static set of harnesses pod runs in a devvm
// VM: the agents devvm 0.1.0 installs (`devvm --agents` takes claude,
// codex, opencode; checked live). devvm v0.1.1-rc.2 and later also
// define pi and rc.3 cursor; pod widens the set only when a stable
// release carries them and they are checked live.
var devvmSupported = map[string]bool{
	"claude":   true,
	"codex":    true,
	"opencode": true,
}

// devvmSlugMax is the most of a folder name devvm puts in a VM name
// (project.slugMax in devvm).
const devvmSlugMax = 20

// devvm runs the harness inside a devvm VM (one Lima VM per project
// folder) on the pod host. Pod reaches the VM the way devvm
// documents for ssh: the pod host's own ssh through the config devvm
// writes, ssh_config, with one `Host devvm-<folder>` block per
// running VM bound to 127.0.0.1. devvm has no exec/create/start verb;
// `devvm host` is the headless "make ready" step.
//
// Credentials never pass through pod: devvm keeps harness logins on
// the pod host and the VM only holds placeholders its host proxy
// substitutes.
type devvm struct{}

func (devvm) Name() string { return DevvmName }

// Supports implements ToolFilter.
func (devvm) Supports(tool string) (bool, string) {
	if devvmSupported[tool] {
		return true, ""
	}
	return false, fmt.Sprintf(
		"devvm does not support %q (supports claude, codex, opencode)",
		tool)
}

func (devvm) Available(
	ctx context.Context, conn domain.Connector, _ *domain.Pod,
) (bool, string) {
	if conn == nil {
		return false, "no transport to the pod"
	}
	if _, _, err := conn.Exec(ctx,
		"bash -lc "+Quote("command -v devvm")); err != nil {
		return false, "devvm not installed on the pod host"
	}
	if _, _, err := conn.Exec(ctx, "command -v ssh"); err != nil {
		return false, "ssh not installed on the pod host"
	}
	out, _, err := conn.Exec(ctx, "uname -s")
	if err != nil {
		return false, "cannot detect the pod host OS"
	}
	switch strings.TrimSpace(out) {
	case "Darwin":
		return true, ""
	case "Linux":
		if _, _, err := conn.Exec(ctx,
			"test -r /dev/kvm && test -w /dev/kvm"); err != nil {
			return false, "/dev/kvm missing or not accessible " +
				"(devvm needs KVM; most cloud VMs lack nested virtualization)"
		}
		return true, ""
	default:
		return false, fmt.Sprintf(
			"devvm runs on macOS and Linux only (pod host: %q)",
			strings.TrimSpace(out))
	}
}

func (d devvm) Prepare(
	ctx context.Context, conn domain.Connector, spec Spec,
) (Session, error) {
	if !ValidSession(spec.Session) {
		return Session{}, fmt.Errorf(
			"invalid session name %q", spec.Session)
	}
	if ok, why := d.Supports(spec.Tool); !ok {
		return Session{}, fmt.Errorf("%s", why)
	}

	out, stderr, err := conn.Exec(ctx, devvmHostCmd(spec))
	if err != nil {
		return Session{}, devvmHostError(spec, err, out+stderr)
	}
	hostDir := devvmMarker(out+"\n"+stderr, "POD_DIR")
	alias := devvmAlias(out + "\n" + stderr)
	if alias == "" {
		// Parsing failed: devvm-<slug> by devvm's own rules.
		alias = devvmFallbackAlias(hostDir)
	}
	vmDir := devvmVMDir(out + "\n" + stderr)
	if vmDir == "" {
		vmDir = hostDir
	}

	// Binary inside the VM; never installed by pod.
	bin, _, err := conn.Exec(ctx, devvmHop(alias,
		HostCheckBinaryCmd(spec.Binary)))
	if err != nil || strings.TrimSpace(bin) == "" {
		return Session{}, devvmBinaryMissing(spec, hostDir)
	}

	sess := Session{
		Runtime:   DevvmName,
		Name:      spec.Session,
		AttachCmd: devvmHopTTY(alias, HostAttachCmd(spec.Session)),
		ViewCmd:   devvmHopTTY(alias, HostViewCmd(spec.Session)),
	}
	has, _, err := conn.Exec(ctx, devvmHop(alias,
		HostHasSessionCmd(spec.Session)))
	if err != nil {
		return Session{}, fmt.Errorf("probe session: %w", err)
	}
	if strings.TrimSpace(has) == "yes" {
		sess.Reused = true
		return sess, nil
	}
	inVM := spec
	inVM.Workdir = vmDir
	if _, stderr, err := conn.Exec(ctx,
		devvmHop(alias, HostNewSessionCmd(inVM))); err != nil {
		return Session{}, fmt.Errorf(
			"start session %s in devvm VM %s: %w %s", spec.Session,
			alias, err, strings.TrimSpace(stderr))
	}
	return sess, nil
}

// Stop ends the tmux session inside the VM. It deliberately leaves
// the VM running: the VM is per-folder state (installed tools,
// layers, the project checkout) that other sessions of the same
// folder may be using, `devvm rm` is destructive, and stopping it is
// the pod operator's call (`devvm stop` in the folder).
func (devvm) Stop(
	ctx context.Context, conn domain.Connector, sess Session,
) error {
	if !ValidSession(sess.Name) {
		return fmt.Errorf("invalid session name %q", sess.Name)
	}
	m := attachAlias.FindStringSubmatch(sess.AttachCmd)
	if m == nil {
		return fmt.Errorf(
			"cannot find the devvm host alias in %q", sess.AttachCmd)
	}
	_, stderr, err := conn.Exec(ctx,
		devvmHop(m[1], HostKillCmd(sess.Name)))
	if err != nil {
		// A stopped VM has no ssh_config entry or answers nothing:
		// the session is gone with it.
		if strings.Contains(stderr, "Could not resolve hostname") ||
			strings.Contains(stderr, "Connection refused") {
			return nil
		}
		return err
	}
	return nil
}

// --- command building -------------------------------------------------

// devvmSSHConfig is the pod-side shell expression for devvm's ssh
// config: $XDG_DATA_HOME/devvm/ssh_config, default
// ~/.local/share/devvm/ssh_config.
const devvmSSHConfig = `"${XDG_DATA_HOME:-$HOME/.local/share}/devvm/ssh_config"`

// devvmHop runs remote inside the VM, non-interactively, from the
// pod host.
func devvmHop(alias, remote string) string {
	return "ssh -o BatchMode=yes -F " + devvmSSHConfig +
		" " + alias + " " + Quote(remote)
}

// devvmHopTTY is the interactive hop (tmux attach needs a tty).
func devvmHopTTY(alias, remote string) string {
	return "ssh -t -F " + devvmSSHConfig + " " + alias + " " + Quote(remote)
}

// devvmProjectDir is the project folder expression on the pod host.
func devvmProjectDir(spec Spec) string {
	if spec.Workdir != "" {
		return Quote(spec.Workdir)
	}
	slug := unsafeName.ReplaceAllString(spec.Pod, "-")
	return `"$HOME/.pod/devvm/` + slug + `"`
}

// devvmHostCmd readies the project folder's VM headlessly from the
// project folder. --no-input makes devvm fail naming the flag where
// it would ask; its one non-fatal prompt (add an Include line to
// ~/.ssh/config) then declines, so the pod host's ssh config is never
// edited (pod always passes -F instead). stdin is closed for the same
// reason. The marker line reports the resolved host folder.
func devvmHostCmd(spec Spec) string {
	inner := `d=` + devvmProjectDir(spec) +
		`; mkdir -p "$d" && cd "$d" && ` +
		`devvm host --here --no-input </dev/null 2>&1; rc=$?; ` +
		`printf 'POD_DIR=%s\n' "$d"; exit $rc`
	return "bash -lc " + Quote(inner)
}

var (
	hostLine    = regexp.MustCompile(`Connect with ssh ([A-Za-z0-9][A-Za-z0-9_.-]*)[,\s]`)
	vmDirLine   = regexp.MustCompile(`(?m)The project folder in the VM is (\S.*?)\.?\s*$`)
	attachAlias = regexp.MustCompile(`-F \S+ (\S+) '`)
)

// devvmAlias parses the host name from `devvm host`'s
// "Connect with ssh {host}, ..." line.
func devvmAlias(out string) string {
	if m := hostLine.FindStringSubmatch(out); m != nil {
		return m[1]
	}
	return ""
}

// devvmVMDir parses "The project folder in the VM is {dir}."
func devvmVMDir(out string) string {
	if m := vmDirLine.FindStringSubmatch(out); m != nil {
		return m[1]
	}
	return ""
}

func devvmMarker(out, key string) string {
	for _, l := range strings.Split(out, "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), key+"="); ok {
			return v
		}
	}
	return ""
}

// devvmFallbackAlias is devvm-<slug> with devvm's project.Slug rules:
// lowercase, each run of characters outside a-z0-9 one dash, dashes
// trimmed at both ends, "root" when empty, at most 20 characters.
// Used only when the host line cannot be parsed.
func devvmFallbackAlias(dir string) string {
	s := strings.ToLower(path.Base(dir))
	s = regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		s = "root"
	}
	if len(s) > devvmSlugMax {
		s = strings.TrimRight(s[:devvmSlugMax], "-")
	}
	return "devvm-" + s
}

// --- errors -----------------------------------------------------------

func devvmBinaryMissing(spec Spec, dir string) error {
	err := ErrBinaryMissing(spec.Binary, spec.Pod, DevvmName)
	if oe, ok := err.(*output.Error); ok {
		oe.SuggestedFix = fmt.Sprintf(
			"on the pod (`pod ssh %s`) run `devvm setup --agents %s` "+
				"for new VMs, or `devvm tools add %s` in %s for this "+
				"VM, then log in with `devvm agent login %s`; pod "+
				"never installs it",
			spec.Pod, spec.Tool, spec.Tool, dir, spec.Tool)
	}
	return err
}

// devvmHostError wraps a failed `devvm host`. The common first-run
// failure is "There's no VM for <dir>": devvm host never creates a
// VM, and bare `devvm` asks questions, so the fix is the headless
// create, which --no-input makes fail instead of ask.
func devvmHostError(spec Spec, err error, out string) error {
	create := "devvm --here --no-input"
	if spec.Tool != "" {
		create += " --agents " + spec.Tool
	}
	fix := "on the pod (`pod ssh " + spec.Pod + "`) run `" + create + "` in "
	if dir := devvmMarker(out, "POD_DIR"); dir != "" {
		fix += dir
	} else {
		fix += "the project folder"
	}
	fix += " to create the VM (the first one builds the base image and " +
		"takes minutes), then retry"
	return &output.Error{
		Code: output.CodeGeneric,
		Message: fmt.Sprintf(
			"devvm host failed on pod %q: %v: %s", spec.Pod, err,
			strings.TrimSpace(out)),
		SuggestedFix: fix,
		ExitCode:     1,
	}
}
