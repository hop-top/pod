package runtime

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/domain"
)

// HostName is the registry name of the host runtime.
const HostName = "host"

func init() { Register(host{}) }

// host runs the harness directly on the pod host inside a detached
// tmux session, so the ADR-014 view-only viewer can attach.
type host struct{}

func (host) Name() string { return HostName }

func (host) Available(
	ctx context.Context, conn domain.Connector, _ *domain.Pod,
) (bool, string) {
	if conn == nil {
		return false, "no transport to the pod"
	}
	if _, _, err := conn.Exec(ctx, "command -v tmux"); err != nil {
		return false, "tmux not installed on the pod host"
	}
	return true, ""
}

func (h host) Prepare(
	ctx context.Context, conn domain.Connector, spec Spec,
) (Session, error) {
	if !ValidSession(spec.Session) {
		return Session{}, fmt.Errorf(
			"invalid session name %q", spec.Session)
	}
	if err := h.requireBinary(ctx, conn, spec); err != nil {
		return Session{}, err
	}

	sess := Session{
		Runtime:   HostName,
		Name:      spec.Session,
		AttachCmd: HostAttachCmd(spec.Session),
		ViewCmd:   HostViewCmd(spec.Session),
	}
	out, _, err := conn.Exec(ctx, HostHasSessionCmd(spec.Session))
	if err != nil {
		return Session{}, fmt.Errorf("probe session: %w", err)
	}
	if strings.TrimSpace(out) == "yes" {
		sess.Reused = true
		return sess, nil
	}
	if _, stderr, err := conn.Exec(ctx, HostNewSessionCmd(spec)); err != nil {
		return Session{}, fmt.Errorf(
			"start session %s: %w %s", spec.Session, err,
			strings.TrimSpace(stderr))
	}
	return sess, nil
}

func (host) Stop(
	ctx context.Context, conn domain.Connector, sess Session,
) error {
	if !ValidSession(sess.Name) {
		return fmt.Errorf("invalid session name %q", sess.Name)
	}
	_, _, err := conn.Exec(ctx, HostKillCmd(sess.Name))
	return err
}

// requireBinary fails with a corrective envelope when the harness
// binary is not on the host's login PATH. It never installs.
func (host) requireBinary(
	ctx context.Context, conn domain.Connector, spec Spec,
) error {
	out, _, err := conn.Exec(ctx, HostCheckBinaryCmd(spec.Binary))
	if err == nil && strings.TrimSpace(out) != "" {
		return nil
	}
	return ErrBinaryMissing(spec.Binary, spec.Pod, HostName)
}

// ErrBinaryMissing is the corrective envelope for a harness binary
// absent inside a runtime. Runtimes share it so the remediation
// reads the same everywhere. Pod never installs and never moves
// tokens: the user installs the harness and logs in on the pod.
func ErrBinaryMissing(binary, pod, rt string) error {
	return &output.Error{
		Code: output.CodeNotFound,
		Message: fmt.Sprintf(
			"%q not found in the %s runtime on pod %q",
			binary, rt, pod),
		SuggestedFix: fmt.Sprintf(
			"install %s on the pod (`pod ssh %s`, then follow the "+
				"harness install docs), run it once to log in with "+
				"its own flow, then retry; or use --local to run it "+
				"on this machine", binary, pod),
		ExitCode: 3,
	}
}

// HostCheckBinaryCmd resolves bin on the login-shell PATH.
func HostCheckBinaryCmd(bin string) string {
	return "bash -lc " + Quote("command -v "+Word(bin))
}

// HostHasSessionCmd prints yes or no.
func HostHasSessionCmd(name string) string {
	return "tmux has-session -t " + name +
		" 2>/dev/null && echo yes || echo no"
}

// HostNewSessionCmd starts the harness in a detached session
// through a login shell, so the user's PATH applies.
func HostNewSessionCmd(spec Spec) string {
	var inner strings.Builder
	keys := make([]string, 0, len(spec.Env))
	for k := range spec.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if len(keys) > 0 {
		inner.WriteString("env")
		for _, k := range keys {
			inner.WriteString(" " + Quote(k+"="+spec.Env[k]))
		}
		inner.WriteString(" ")
	}
	argv := append([]string{spec.Binary}, spec.Args...)
	inner.WriteString(QuoteAll(argv))

	cmd := "tmux new-session -d -s " + spec.Session
	if spec.Workdir != "" {
		cmd += " -c " + Quote(spec.Workdir)
	}
	return cmd + " " + Quote("bash -lc "+Quote(inner.String()))
}

// HostAttachCmd attaches interactively.
func HostAttachCmd(name string) string {
	return "tmux attach-session -t " + name
}

// HostViewCmd attaches read-only.
func HostViewCmd(name string) string {
	return "tmux attach-session -r -t " + name
}

// HostKillCmd ends the session; absent sessions are not an error.
func HostKillCmd(name string) string {
	return "tmux kill-session -t " + name + " 2>/dev/null || true"
}
