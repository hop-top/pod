package runtime

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/domain"
)

// DevcontainerName is the registry name of the devcontainer runtime.
const DevcontainerName = "devcontainer"

// Environment knobs read from the pod process. Neither carries a
// secret.
const (
	// EnvDevcontainerImage overrides the harness image reference.
	EnvDevcontainerImage = "POD_DEVCONTAINER_IMAGE"
	// EnvDevcontainerBuild allows Prepare to build the image on the
	// pod host when it is missing (1, true or yes).
	EnvDevcontainerBuild = "POD_DEVCONTAINER_BUILD"
	// EnvHSDSrc is the path, on the pod host, of a checkout of the
	// supervisor (hsd) source. The image build compiles the
	// supervisor from it as the named build context "hsd". Once hsd
	// publishes releases the image downloads the pinned release
	// instead and this variable goes away.
	EnvHSDSrc = "POD_HSD_SRC"
)

// Output shapes of the read-only probes. A transport that echoes or
// swallows commands (no real docker behind it) fails them, so the
// runtime never claims availability from a bare exit 0.
var (
	serverVersion = regexp.MustCompile(`^\d+\.\d+`)
	imageID       = regexp.MustCompile(`^sha256:[0-9a-f]+$`)
)

// harnessDockerfile is the one image all harnesses and the supervisor
// run from. It carries no build context of its own, so it is piped
// to `docker build -` on the pod host with the supervisor source as
// the named context "hsd".
//
//go:embed harnessimage/Dockerfile
var harnessDockerfile string

// HarnessDockerfile returns the embedded harness image definition.
func HarnessDockerfile() string { return harnessDockerfile }

// harnessUID is the uid of the unprivileged harness account in the
// image (the supervisor drops harness children to it).
const harnessUID = "1001"

// harnessHome maps a supported harness to the directory its login
// state lives in. Each gets its own named volume, created by docker
// on first run and filled by the harness's own login flow; pod
// never copies tokens in.
var harnessHome = map[string]string{
	"claude":   "/home/pod/.claude",
	"codex":    "/home/pod/.codex",
	"opencode": "/home/pod/.local/share/opencode",
	"pi":       "/home/pod/.pi",
}

// VolumePrefix prefixes the per-harness named volumes.
const VolumePrefix = "pod-harness-"

// DevcontainerConfig tunes the runtime.
type DevcontainerConfig struct {
	// Image is the harness image reference. Empty means the
	// content-addressed default (see DefaultHarnessImage).
	Image string
	// AllowBuild lets Prepare build Image on the pod host when it
	// is missing.
	AllowBuild bool
	// HSDSrc is the hsd source checkout on the pod host, passed to
	// the build as the named context "hsd". Required to build.
	HSDSrc string
	// VolumePrefix prefixes the per-harness home volumes. Empty means
	// VolumePrefix ("pod-harness-"). Tests set a test-only prefix so
	// they never touch an operator's real harness volumes.
	VolumePrefix string
}

// DefaultHarnessImage is pod-harness:<12 hex of the Dockerfile
// hash>, so a changed pin set is a new tag and never reuses a stale
// image.
func DefaultHarnessImage() string {
	sum := sha256.Sum256([]byte(harnessDockerfile))
	return "pod-harness:" + hex.EncodeToString(sum[:])[:12]
}

func init() {
	Register(NewDevcontainer(DevcontainerConfig{
		Image:      os.Getenv(EnvDevcontainerImage),
		AllowBuild: truthy(os.Getenv(EnvDevcontainerBuild)),
		HSDSrc:     os.Getenv(EnvHSDSrc),
	}))
}

func truthy(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes":
		return true
	}
	return false
}

// NewDevcontainer returns the devcontainer runtime.
func NewDevcontainer(cfg DevcontainerConfig) Runtime {
	if cfg.Image == "" {
		cfg.Image = DefaultHarnessImage()
	}
	return devcontainer{cfg: cfg}
}

// devcontainer runs the harness in a long-lived container on the
// pod host (one per session name), inside a tmux session, so the
// ADR-014 view-only viewer can attach. Every docker call goes
// through the pod Connector.
type devcontainer struct{ cfg DevcontainerConfig }

func (devcontainer) Name() string { return DevcontainerName }

func (d devcontainer) Available(
	ctx context.Context, conn domain.Connector, _ *domain.Pod,
) (bool, string) {
	if conn == nil {
		return false, "no transport to the pod"
	}
	if err := d.dockerUp(ctx, conn); err != nil {
		return false, "docker not usable on the pod host"
	}
	if d.imagePresent(ctx, conn) {
		return true, "image " + d.cfg.Image + " present"
	}
	if d.cfg.AllowBuild {
		if d.cfg.HSDSrc == "" {
			return false, fmt.Sprintf(
				"image %s absent and %s (supervisor source) is not set",
				d.cfg.Image, EnvHSDSrc)
		}
		return true, "image " + d.cfg.Image + " absent; will build it"
	}
	return false, fmt.Sprintf(
		"image %s not on the pod host (set %s=1 to build it)",
		d.cfg.Image, EnvDevcontainerBuild)
}

func (d devcontainer) Prepare(
	ctx context.Context, conn domain.Connector, spec Spec,
) (Session, error) {
	if !ValidSession(spec.Session) {
		return Session{}, fmt.Errorf(
			"invalid session name %q", spec.Session)
	}
	home, ok := harnessHome[spec.Tool]
	if !ok {
		return Session{}, &output.Error{
			Code: output.CodeGeneric,
			Message: fmt.Sprintf(
				"harness %q is not supported by the devcontainer runtime",
				spec.Tool),
			SuggestedFix: "supported: claude, codex, opencode, pi; " +
				"or use --runtime host",
			ExitCode: 1,
		}
	}
	if spec.Workdir != "" && !validMountPath(spec.Workdir) {
		return Session{}, fmt.Errorf(
			"invalid workdir %q: want an absolute path without ':' or spaces",
			spec.Workdir)
	}
	name := spec.Session

	if err := d.dockerUp(ctx, conn); err != nil {
		return Session{}, fmt.Errorf(
			"docker not usable on the pod host: %w", err)
	}
	if err := d.ensureImage(ctx, conn, spec.Pod); err != nil {
		return Session{}, err
	}
	if err := d.ensureContainer(ctx, conn, name, spec, home); err != nil {
		return Session{}, err
	}
	if err := d.requireBinary(ctx, conn, name, spec); err != nil {
		return Session{}, err
	}

	sess := Session{
		Runtime:   DevcontainerName,
		Name:      spec.Session,
		AttachCmd: DevcontainerAttachCmd(name, spec.Session),
		ViewCmd:   DevcontainerViewCmd(name, spec.Session),
	}
	out, _, err := conn.Exec(ctx, DevcontainerHasSessionCmd(name, spec.Session))
	if err != nil {
		return Session{}, fmt.Errorf("probe session: %w", err)
	}
	if strings.TrimSpace(out) == "yes" {
		sess.Reused = true
		return sess, nil
	}
	if _, stderr, err := conn.Exec(ctx, "docker exec "+name+" "+
		newSessionCmd(spec)); err != nil {
		return Session{}, fmt.Errorf(
			"start session %s: %w %s", spec.Session, err,
			strings.TrimSpace(stderr))
	}
	return sess, nil
}

// Stop ends the tmux session and leaves the container running;
// removing containers is a separate verb.
func (devcontainer) Stop(
	ctx context.Context, conn domain.Connector, sess Session,
) error {
	if !ValidSession(sess.Name) {
		return fmt.Errorf("invalid session name %q", sess.Name)
	}
	_, _, err := conn.Exec(ctx, "docker exec "+sess.Name+" "+
		HostKillCmd(sess.Name))
	return err
}

func (devcontainer) dockerUp(ctx context.Context, conn domain.Connector) error {
	out, _, err := conn.Exec(ctx, "docker info --format "+Quote("{{.ServerVersion}}"))
	if err == nil && !serverVersion.MatchString(strings.TrimSpace(out)) {
		return errors.New("docker reported no server version")
	}
	return err
}

func (d devcontainer) imagePresent(ctx context.Context, conn domain.Connector) bool {
	out, _, err := conn.Exec(ctx,
		"docker image inspect --format "+Quote("{{.Id}}")+" "+Word(d.cfg.Image))
	return err == nil && imageID.MatchString(strings.TrimSpace(out))
}

// ensureImage builds the embedded Dockerfile only when the image is
// missing and building is allowed; otherwise it returns the
// corrective envelope.
func (d devcontainer) ensureImage(
	ctx context.Context, conn domain.Connector, pod string,
) error {
	if d.imagePresent(ctx, conn) {
		return nil
	}
	if !d.cfg.AllowBuild {
		return &output.Error{
			Code: output.CodeNotFound,
			Message: fmt.Sprintf(
				"harness image %q not found on the pod host of pod %q",
				d.cfg.Image, pod),
			SuggestedFix: fmt.Sprintf(
				"rerun with %s=1 to build it on the pod host, or build "+
					"internal/runtime/harnessimage/Dockerfile there as %s",
				EnvDevcontainerBuild, d.cfg.Image),
			ExitCode: 3,
		}
	}
	if !strings.HasPrefix(d.cfg.HSDSrc, "/") {
		return &output.Error{
			Code: output.CodeUsage,
			Message: fmt.Sprintf(
				"cannot build %s: %s (path of the hsd source on the pod host) is not set",
				d.cfg.Image, EnvHSDSrc),
			SuggestedFix: "check out the hsd repo on the pod host and set " +
				EnvHSDSrc + "=/abs/path; until hsd has a release the " +
				"image compiles it from source",
			ExitCode: 2,
		}
	}
	cmd := "printf %s " + Quote(harnessDockerfile) +
		" | docker build --build-context hsd=" + Word(d.cfg.HSDSrc) +
		" -t " + Word(d.cfg.Image) + " -"
	if _, stderr, err := conn.Exec(ctx, cmd); err != nil {
		return fmt.Errorf("build image %s: %w %s", d.cfg.Image, err,
			strings.TrimSpace(stderr))
	}
	return nil
}

// ensureContainer reuses a running container, starts a stopped one,
// or creates it. The workdir is bind-mounted at the same path so
// paths match the host's.
func (d devcontainer) ensureContainer(
	ctx context.Context, conn domain.Connector,
	name string, spec Spec, home string,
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

	run := "docker run -d --init --security-opt no-new-privileges" +
		" --name " + name +
		" --label pod.runtime=" + DevcontainerName +
		" -v " + VolumePrefix + spec.Tool + ":" + home
	if spec.Workdir != "" {
		run += " -v " + Word(spec.Workdir+":"+spec.Workdir) +
			" -w " + Word(spec.Workdir)
	}
	run += " " + Word(d.cfg.Image) + " sleep infinity"
	if _, stderr, err := conn.Exec(ctx, run); err != nil {
		return fmt.Errorf("create container %s: %w %s", name, err,
			strings.TrimSpace(stderr))
	}
	// Volumes filled by an earlier image belong to uid 1000; the
	// harness account is uid 1001 now.
	if _, stderr, err := conn.Exec(ctx, "docker exec -u 0 "+name+
		" chown -R "+harnessUID+":"+harnessUID+" "+home); err != nil {
		return fmt.Errorf("chown %s in %s: %w %s", home, name, err,
			strings.TrimSpace(stderr))
	}
	return nil
}

func (devcontainer) requireBinary(
	ctx context.Context, conn domain.Connector, name string, spec Spec,
) error {
	out, _, err := conn.Exec(ctx,
		"docker exec "+name+" "+HostCheckBinaryCmd(spec.Binary))
	if err == nil && strings.TrimSpace(out) != "" {
		return nil
	}
	return ErrBinaryMissing(spec.Binary, spec.Pod, DevcontainerName)
}

// validMountPath accepts absolute paths docker can take in a -v
// spec: no ':' and no whitespace or control characters.
func validMountPath(p string) bool {
	if !strings.HasPrefix(p, "/") {
		return false
	}
	for _, r := range p {
		if r == ':' || r <= ' ' || r == 0x7f {
			return false
		}
	}
	return true
}

// newSessionCmd is HostNewSessionCmd with the workdir unquoted when
// plain (validMountPath already vetted it).
func newSessionCmd(spec Spec) string {
	wd := spec.Workdir
	spec.Workdir = ""
	cmd := HostNewSessionCmd(spec)
	if wd == "" {
		return cmd
	}
	at := "-s " + spec.Session
	return strings.Replace(cmd, at, at+" -c "+Word(wd), 1)
}

// DevcontainerHasSessionCmd prints yes or no.
func DevcontainerHasSessionCmd(container, session string) string {
	return "docker exec " + container + " tmux has-session -t " + session +
		" 2>/dev/null && echo yes || echo no"
}

// DevcontainerAttachCmd attaches interactively (run with a tty).
func DevcontainerAttachCmd(container, session string) string {
	return "docker exec -it " + container + " tmux attach-session -t " + session
}

// DevcontainerViewCmd attaches read-only (ADR-014).
func DevcontainerViewCmd(container, session string) string {
	return "docker exec -it " + container + " tmux attach-session -r -t " + session
}
