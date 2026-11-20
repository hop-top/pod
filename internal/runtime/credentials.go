package runtime

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/ssh"
)

// Declared harness secrets.
//
// A harness may need a static credential (an API key, a long-lived
// token) in its environment. pod provisions it into the sandbox as a
// file only the supervisor can read; the session spec carries the
// file's PATH, never the value. The supervisor (hsd) reads the file at
// launch and puts the value in the harness environment.
//
// pod provisions static secrets only. Rotating logins (a subscription
// OAuth session in ~/.claude, ~/.codex, pi or opencode auth files, the
// macOS Keychain) are never copied in: their refresh tokens rotate, so
// a refresh on either side invalidates the other copy. Those harnesses
// log in inside the sandbox with their own flow, and the login lives
// in the persistent harness home volume.

// SecretRoot is the directory in the supervisor sandbox that holds
// declared secret files: <root>/<harness>/<ENV>. It sits under the
// supervisor state dir, which is closed to the harness account.
const SecretRoot = "/var/lib/hsd/secrets"

// Secret value limits, matching what the supervisor accepts from a
// declared secret file: one line, 8 bytes to 8 KiB.
const (
	MinSecretLen = 8
	MaxSecretLen = 8 * 1024
)

// HarnessSecretEnv is the env names a harness may be given as a
// declared secret. It mirrors the per-driver AllowEnv lists in hsd
// (internal/driver/*/cred.go); a name outside it is refused, never
// dropped, because hsd would refuse the session. A test compares this
// table with an hsd checkout (POD_HSD_SRC) so the two cannot drift
// unnoticed.
var HarnessSecretEnv = map[string][]string{
	"claude": {"CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_API_KEY"},
	"codex":  {"OPENAI_API_KEY"},
	"opencode": {
		"ANTHROPIC_API_KEY", "OPENAI_API_KEY", "OPENROUTER_API_KEY",
		"GEMINI_API_KEY", "OPENCODE_API_KEY",
	},
	"pi": {
		"ANTHROPIC_API_KEY", "OPENAI_API_KEY", "GEMINI_API_KEY",
		"OPENROUTER_API_KEY", "GROQ_API_KEY", "XAI_API_KEY",
		"MISTRAL_API_KEY",
	},
}

var (
	envNameRe    = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)
	apsProfileRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
)

// SecretHarnesses lists the harnesses that accept declared secrets.
func SecretHarnesses() []string {
	out := make([]string, 0, len(HarnessSecretEnv))
	for h := range HarnessSecretEnv {
		out = append(out, h)
	}
	sort.Strings(out)
	return out
}

// CheckSecretName refuses an unknown harness, a name the harness does
// not declare, and the reserved HSD_ prefix. It names the accepted
// values so the fix is in the message.
func CheckSecretName(harness, env string) error {
	allowed, ok := HarnessSecretEnv[harness]
	if !ok {
		return fmt.Errorf("harness %q takes no declared secrets (known: %s)",
			harness, strings.Join(SecretHarnesses(), ", "))
	}
	if !envNameRe.MatchString(env) {
		return fmt.Errorf("invalid secret env name %q: want UPPER_SNAKE_CASE", env)
	}
	if strings.HasPrefix(env, "HSD_") {
		return fmt.Errorf("secret env %q uses the reserved HSD_ prefix", env)
	}
	for _, a := range allowed {
		if a == env {
			return nil
		}
	}
	return fmt.Errorf("harness %q does not declare secret %q (accepts: %s)",
		harness, env, strings.Join(allowed, ", "))
}

// SecretPath is the sandbox path of a declared secret; it is the only
// thing a session spec carries.
func SecretPath(harness, env string) string {
	return SecretRoot + "/" + harness + "/" + env
}

// NormalizeSecret strips one trailing newline and enforces the shape
// the supervisor accepts: one line of printable text, 8 B to 8 KiB.
// It refuses a value that looks like a login blob (JSON), the shape of
// a copied auth file. The error never contains the value.
func NormalizeSecret(raw []byte) ([]byte, error) {
	v := bytes.TrimSuffix(raw, []byte("\n"))
	v = bytes.TrimSuffix(v, []byte("\r"))
	switch {
	case len(v) < MinSecretLen:
		return nil, fmt.Errorf("secret is shorter than %d bytes", MinSecretLen)
	case len(v) > MaxSecretLen:
		return nil, fmt.Errorf("secret is longer than %d bytes", MaxSecretLen)
	}
	for _, b := range v {
		if b < 0x20 || b == 0x7f {
			return nil, errors.New(
				"secret must be a single line of printable text")
		}
	}
	if v[0] == '{' || v[0] == '[' {
		return nil, errors.New("secret looks like a JSON login file; " + rotatingReason)
	}
	return append([]byte(nil), v...), nil
}

// rotatingReason is why pod refuses to import a machine's login.
const rotatingReason = "pod does not copy rotating logins into a sandbox: a " +
	"refresh on either side invalidates the other copy. Log in inside the " +
	"sandbox (the harness's own login flow, kept in its home volume), or " +
	"for unattended use store a long-lived token (`claude setup-token`) in " +
	"aps and declare it as a secret"

// RefusedRotatingLogin is returned for a source that would import a
// rotating login.
type RefusedRotatingLogin struct{ What string }

func (e *RefusedRotatingLogin) Error() string {
	return fmt.Sprintf("refusing %s: %s", e.What, rotatingReason)
}

// Secret source kinds.
const (
	SourceAPS  = "aps"
	SourceFile = "file"
)

// SecretSource says where a secret's value comes from. The reference
// is never the value: a profile/key pair or a file path.
type SecretSource struct {
	Kind string `json:"kind"`
	// Ref is "<profile>/<KEY>" for aps, an absolute path for file.
	Ref string `json:"ref"`
}

// ParseAPSRef splits "<profile>/<KEY>".
func ParseAPSRef(ref string) (profile, key string, err error) {
	profile, key, ok := strings.Cut(ref, "/")
	if !ok || !apsProfileRe.MatchString(profile) || !envNameRe.MatchString(key) {
		return "", "", fmt.Errorf(
			"invalid aps reference %q: want <profile>/<KEY> (key is an UPPER_SNAKE env name)", ref)
	}
	return profile, key, nil
}

// Validate checks the source without reading its value. Anything that
// is not an aps secret or a local 0600 file is refused; a path inside
// a harness's login directory (or named like its auth file) is refused
// as a rotating-login import.
func (s SecretSource) Validate() error {
	switch s.Kind {
	case SourceAPS:
		_, _, err := ParseAPSRef(s.Ref)
		return err
	case SourceFile:
		if !filepath.IsAbs(s.Ref) {
			return fmt.Errorf("secret file %q must be an absolute path", s.Ref)
		}
		return refuseLoginPath(s.Ref)
	default:
		if loginKind(s.Kind) {
			return &RefusedRotatingLogin{What: "source " + s.Kind}
		}
		return fmt.Errorf("unknown secret source %q (use aps or file)", s.Kind)
	}
}

// loginKind reports a source kind that names a machine login store.
func loginKind(kind string) bool {
	k := strings.ToLower(kind)
	for _, w := range []string{"keychain", "login", "auth", "claude", "codex", "opencode", "pi", "home"} {
		if k == w || strings.Contains(k, w) {
			return true
		}
	}
	return false
}

// authFileNames are the credential files of the harnesses' own logins.
var authFileNames = map[string]bool{
	"auth.json":         true,
	".credentials.json": true,
	".claude.json":      true,
}

// loginDirs are the operator-machine homes of rotating logins.
func loginDirs() []string {
	var dirs []string
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		dirs = append(dirs,
			filepath.Join(h, ".claude"), filepath.Join(h, ".codex"),
			filepath.Join(h, ".pi"),
			filepath.Join(h, ".local", "share", "opencode"),
			filepath.Join(h, ".config", "opencode"),
			filepath.Join(h, "Library", "Keychains"),
		)
	}
	for _, e := range []string{"CLAUDE_CONFIG_DIR", "CODEX_HOME", "PI_CODING_AGENT_DIR"} {
		if v := os.Getenv(e); v != "" {
			dirs = append(dirs, v)
		}
	}
	if v := os.Getenv("XDG_DATA_HOME"); v != "" {
		dirs = append(dirs, filepath.Join(v, "opencode"))
	}
	return dirs
}

func within(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// refuseLoginPath refuses a file that is (or resolves into) a harness
// login on this machine.
func refuseLoginPath(path string) error {
	cands := []string{filepath.Clean(path)}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		cands = append(cands, real)
	}
	dirs := loginDirs()
	for _, d := range append([]string(nil), dirs...) {
		if real, err := filepath.EvalSymlinks(d); err == nil {
			dirs = append(dirs, real)
		}
	}
	for _, c := range cands {
		if authFileNames[filepath.Base(c)] {
			return &RefusedRotatingLogin{What: "file " + filepath.Base(c)}
		}
		for _, d := range dirs {
			if within(d, c) {
				return &RefusedRotatingLogin{What: "a file inside a harness login directory"}
			}
		}
	}
	return nil
}

// ResolveSecret reads the value a source names, normalized. The value
// is returned to the caller only; nothing here logs, prints or puts it
// on a command line.
func ResolveSecret(ctx context.Context, src SecretSource) ([]byte, error) {
	if err := src.Validate(); err != nil {
		return nil, err
	}
	var raw []byte
	var err error
	switch src.Kind {
	case SourceAPS:
		raw, err = readAPSSecret(ctx, src.Ref)
	case SourceFile:
		raw, err = readSecretFile(src.Ref)
	}
	if err != nil {
		return nil, err
	}
	defer zero(raw)
	v, err := NormalizeSecret(raw)
	if err != nil {
		return nil, fmt.Errorf("secret from %s %s: %w", src.Kind, src.Ref, err)
	}
	return v, nil
}

// readAPSSecret resolves a profile secret through `aps run`, so the
// profile's own isolation and scope rules apply. The value never
// travels in argv or on aps's stdout (which carries progress
// envelopes): the child writes it to a 0600 file in a private temp
// dir that is removed before return.
func readAPSSecret(ctx context.Context, ref string) ([]byte, error) {
	profile, key, err := ParseAPSRef(ref)
	if err != nil {
		return nil, err
	}
	bin, err := exec.LookPath("aps")
	if err != nil {
		return nil, errors.New("aps not found on PATH; install it or use --from-file")
	}
	dir, err := os.MkdirTemp("", "pod-secret-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, err
	}
	out := filepath.Join(dir, "v")
	script := `umask 077; printf %s "$` + key + `" > "$1"`
	cmd := exec.CommandContext(ctx, bin, "run", profile, "--", "sh", "-c", script, "sh", out)
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("aps run %s failed: %w", profile, exitOnly(err))
	}
	b, err := readLimited(out)
	if err != nil {
		return nil, err
	}
	if len(b) == 0 {
		return nil, fmt.Errorf("aps profile %q has no value for %s", profile, key)
	}
	return b, nil
}

func readLimited(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, MaxSecretLen+3))
	if err != nil {
		return nil, err
	}
	return b, nil
}

func zero(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

// StdinExecer is the optional half of a Connector that runs a command
// with a stdin. Connectors without it are reached through their SSH
// config.
type StdinExecer interface {
	ExecStdin(ctx context.Context, cmd string, stdin io.Reader) (stdout, stderr string, err error)
}

// execStdin runs cmd on the pod host with stdin. A secret rides stdin
// only: never argv, never a file on the pod host.
func execStdin(
	ctx context.Context, conn domain.Connector, cmd string, stdin io.Reader,
) (string, string, error) {
	if se, ok := conn.(StdinExecer); ok {
		return se.ExecStdin(ctx, cmd, stdin)
	}
	cfg := conn.SSHConfig()
	if cfg == nil {
		return "", "", errors.New(
			"secrets are streamed over SSH stdin: this pod has no SSH transport")
	}
	args := append([]string{"-T", "-o", "BatchMode=yes"}, ssh.BaseArgs(cfg)...)
	args = append(args, cfg.Target(), cmd)
	c := exec.CommandContext(ctx, "ssh", args...)
	var out, errb bytes.Buffer
	c.Stdin, c.Stdout, c.Stderr = stdin, &out, &errb
	err := c.Run()
	return out.String(), errb.String(), err
}

// SecretSandbox is the optional half of a Runtime that can hold
// declared secrets outside the harness account's reach.
type SecretSandbox interface {
	Runtime
	// SecretExec returns the pod-host command that runs script as
	// the supervisor user (root) inside the sandbox, with stdin
	// attached when stdin is true.
	SecretExec(spec SupervisorSpec, stdin bool, script string) string
}

func secretSandboxOf(rt Runtime) (SecretSandbox, error) {
	sb, ok := rt.(SecretSandbox)
	if !ok && rt.Name() == DevvmName {
		// The VM user has passwordless sudo, so no path in the VM is
		// out of a harness's reach; devvm keeps logins on the pod host
		// and hands the VM placeholders through its per-VM proxy.
		return nil, fmt.Errorf(
			"runtime %q does not take declared secrets: the VM user has root, "+
				"so devvm keeps logins on the pod host; there, run "+
				"`devvm agent login <tool>` (claude, codex, opencode) or "+
				"`devvm secret set claude` (or use --runtime devcontainer)", rt.Name())
	}
	if !ok {
		return nil, fmt.Errorf(
			"runtime %q cannot hold declared secrets out of the harness's reach "+
				"(use --runtime devcontainer)", rt.Name())
	}
	return sb, nil
}

// ProvisionSecret writes value as <SecretRoot>/<harness>/<env> in the
// sandbox: a 0600 regular file owned by the supervisor user, in 0700
// directories. The value is streamed over stdin; it appears in no
// command line, log or pod-host file. An existing secret is left
// alone unless rotate is set. It reports whether it wrote.
func ProvisionSecret(
	ctx context.Context, rt Runtime, conn domain.Connector,
	spec SupervisorSpec, harness, env string, value []byte, rotate bool,
) (bool, error) {
	if err := CheckSecretName(harness, env); err != nil {
		return false, err
	}
	sb, err := secretSandboxOf(rt)
	if err != nil {
		return false, err
	}
	if !ValidSession(spec.Name()) {
		return false, fmt.Errorf("invalid sandbox name %q", spec.Name())
	}
	v, err := NormalizeSecret(value)
	if err != nil {
		return false, err
	}
	defer zero(v)
	path := SecretPath(harness, env)

	out, stderr, err := conn.Exec(ctx, sb.SecretExec(spec, false, existsScript(path)))
	if err != nil {
		return false, fmt.Errorf("probe %s in sandbox: %w %s", path, exitOnly(err), clip(stderr))
	}
	switch state := strings.TrimSpace(out); {
	case state == "present" && !rotate:
		if err := verifySecret(ctx, sb, conn, spec, harness, env); err != nil {
			return false, fmt.Errorf("%w; pass --rotate to rewrite it", err)
		}
		return false, nil
	case state != "present" && state != "absent" && state != "link":
		return false, fmt.Errorf("unexpected probe answer for %s", path)
	case state == "link" && !rotate:
		return false, fmt.Errorf("%s is a symlink in the sandbox; pass --rotate to replace it", path)
	}

	body := append(append([]byte(nil), v...), '\n')
	defer zero(body)
	_, stderr, err = execStdin(ctx, conn,
		sb.SecretExec(spec, true, writeScript(harness, env, rotate)),
		bytes.NewReader(body))
	if err != nil {
		return false, fmt.Errorf("write %s in sandbox: %w %s", path, exitOnly(err), clip(stderr))
	}
	if err := verifySecret(ctx, sb, conn, spec, harness, env); err != nil {
		return false, err
	}
	return true, nil
}

// RemoveSecret deletes a declared secret file; absent is success.
func RemoveSecret(
	ctx context.Context, rt Runtime, conn domain.Connector,
	spec SupervisorSpec, harness, env string,
) error {
	if err := CheckSecretName(harness, env); err != nil {
		return err
	}
	sb, err := secretSandboxOf(rt)
	if err != nil {
		return err
	}
	_, stderr, err := conn.Exec(ctx, sb.SecretExec(spec, false,
		"rm -f "+SecretPath(harness, env)))
	if err != nil {
		return fmt.Errorf("remove %s in sandbox: %w %s",
			SecretPath(harness, env), exitOnly(err), clip(stderr))
	}
	return nil
}

// existsScript prints present, link or absent. harness and env are
// validated tokens, so the path needs no quoting.
func existsScript(path string) string {
	return "if [ -L " + path + " ]; then echo link; " +
		"elif [ -e " + path + " ]; then echo present; else echo absent; fi"
}

// writeScript reads the value from stdin into a 0600 temp file in the
// harness's secret directory and renames it into place: atomically,
// and without clobbering an existing file unless rotating.
func writeScript(harness, env string, rotate bool) string {
	mv := "mv -n"
	if rotate {
		mv = "mv -f"
	}
	d := SecretRoot + "/" + harness
	return strings.Join([]string{
		"set -eu",
		"umask 077",
		"mkdir -p " + SecretRoot + " " + d,
		"chown 0:0 " + SecretRoot + " " + d,
		"chmod 0700 " + SecretRoot + " " + d,
		`t=$(mktemp ` + d + `/.` + env + `.XXXXXX)`,
		`trap 'rm -f "$t"' EXIT`,
		`cat > "$t"`,
		`[ -s "$t" ]`,
		`chown 0:0 "$t"`,
		`chmod 0600 "$t"`,
		mv + ` "$t" ` + d + "/" + env,
	}, "\n")
}

// verifySecret checks the result the supervisor will insist on: a
// regular file, mode 0600, owned by root, in 0700 directories.
func verifySecret(
	ctx context.Context, sb SecretSandbox, conn domain.Connector,
	spec SupervisorSpec, harness, env string,
) error {
	path := SecretPath(harness, env)
	d := SecretRoot + "/" + harness
	out, stderr, err := conn.Exec(ctx, sb.SecretExec(spec, false,
		"stat -c '%a %u:%g %F' "+SecretRoot+" "+d+" "+path))
	if err != nil {
		return fmt.Errorf("stat %s in sandbox: %w %s", path, exitOnly(err), clip(stderr))
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	want := []string{"700 0:0 directory", "700 0:0 directory", "600 0:0 regular file"}
	if len(lines) != len(want) {
		return fmt.Errorf("unexpected stat answer for %s", path)
	}
	for i := range want {
		if strings.TrimSpace(lines[i]) != want[i] {
			return fmt.Errorf("%s is %q, want %q: the supervisor would refuse it",
				[]string{SecretRoot, d, path}[i], strings.TrimSpace(lines[i]), want[i])
		}
	}
	return nil
}

// DeclaredSecret is one secret a pod declares for a harness: the env
// name the harness sees, and where the value comes from.
type DeclaredSecret struct {
	Harness string       `json:"harness"`
	Env     string       `json:"env"`
	Source  SecretSource `json:"source"`
}

// Path is where the secret lives in the sandbox.
func (d DeclaredSecret) Path() string { return SecretPath(d.Harness, d.Env) }

// Validate checks name and source without reading a value.
func (d DeclaredSecret) Validate() error {
	if err := CheckSecretName(d.Harness, d.Env); err != nil {
		return err
	}
	return d.Source.Validate()
}

func validateDeclared(ds []DeclaredSecret) error {
	seen := map[string]bool{}
	for _, d := range ds {
		if err := d.Validate(); err != nil {
			return fmt.Errorf("declared secret %s/%s: %w", d.Harness, d.Env, err)
		}
		k := d.Harness + "/" + d.Env
		if seen[k] {
			return fmt.Errorf("declared secret %s listed twice", k)
		}
		seen[k] = true
	}
	return nil
}

// provisionDeclared writes every declared secret that is not yet in
// the sandbox. Existing files are kept (rotation is explicit).
func (s *SupervisorService) provisionDeclared(
	ctx context.Context, rt Runtime, conn domain.Connector, spec SupervisorSpec,
) error {
	for _, d := range spec.Secrets {
		v, err := ResolveSecret(ctx, d.Source)
		if err != nil {
			return fmt.Errorf("secret %s/%s: %w", d.Harness, d.Env, err)
		}
		wrote, err := ProvisionSecret(ctx, rt, conn, spec, d.Harness, d.Env, v, false)
		zero(v)
		if err != nil {
			return fmt.Errorf("secret %s/%s: %w", d.Harness, d.Env, err)
		}
		if wrote {
			s.cfg.Note("provisioned secret %s/%s\n", d.Harness, d.Env)
		}
	}
	return nil
}
