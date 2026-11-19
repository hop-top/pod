package runtime_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hop.top/pod/internal/runtime"
	"hop.top/pod/internal/runtime/runtimetest"
)

const secretVal = "sk-ant-oat01-TESTSECRETVALUE-123456"

const goodStat = "700 0:0 directory\n700 0:0 directory\n600 0:0 regular file\n"

func secretConn(probe string, extra ...runtimetest.Rule) *runtimetest.Conn {
	rules := append([]runtimetest.Rule{}, extra...)
	rules = append(rules,
		runtimetest.Rule{Match: "echo link", Reply: runtimetest.Reply{Stdout: probe + "\n"}},
		runtimetest.Rule{Match: "stat -c", Reply: runtimetest.Reply{Stdout: goodStat}},
	)
	return &runtimetest.Conn{Rules: rules}
}

func provision(t *testing.T, c *runtimetest.Conn, harness, env string, rotate bool) (bool, error) {
	t.Helper()
	return runtime.ProvisionSecret(context.Background(), dcSup(), c, supSpec(),
		harness, env, []byte(secretVal+"\n"), rotate)
}

// --- name allowlist ------------------------------------------------

func TestCheckSecretNameRefusesUnknown(t *testing.T) {
	for _, tc := range []struct{ h, e string }{
		{"claude", "OPENAI_API_KEY"},   // not declared for claude
		{"codex", "ANTHROPIC_API_KEY"}, // not declared for codex
		{"nope", "ANTHROPIC_API_KEY"},  // unknown harness
		{"claude", "HSD_TOKEN"},        // reserved
		{"claude", "claude_code_oauth_token"},
		{"claude", "PATH"},
	} {
		if err := runtime.CheckSecretName(tc.h, tc.e); err == nil {
			t.Errorf("%s/%s accepted", tc.h, tc.e)
		}
	}
	for _, tc := range []struct{ h, e string }{
		{"claude", "CLAUDE_CODE_OAUTH_TOKEN"},
		{"codex", "OPENAI_API_KEY"},
		{"pi", "MISTRAL_API_KEY"},
		{"opencode", "OPENCODE_API_KEY"},
	} {
		if err := runtime.CheckSecretName(tc.h, tc.e); err != nil {
			t.Errorf("%s/%s: %v", tc.h, tc.e, err)
		}
	}
}

// hsdDrivers maps pod's harness names to hsd driver directories.
var hsdDrivers = map[string]string{"claude": "claudecode", "codex": "codex", "opencode": "opencode", "pi": "pi"}

// hsdAllowEnv returns the names in the AllowEnv list of a driver's
// cred.go. A missing file, a missing AllowEnv, or an unterminated list
// is an error, never an empty list.
func hsdAllowEnv(src, dir string) ([]string, error) {
	b, err := os.ReadFile(filepath.Join(src, "internal", "driver", dir, "cred.go"))
	if err != nil {
		return nil, err
	}
	s := string(b)
	i := strings.Index(s, "AllowEnv:")
	if i < 0 {
		return nil, errors.New("no AllowEnv")
	}
	rest := s[i:]
	j := strings.Index(rest, "}")
	if j < 0 {
		return nil, errors.New("AllowEnv list not terminated")
	}
	rest = rest[:j]
	var names []string
	// Quoted strings sit at the odd positions of a split on quotes.
	for k, f := range strings.Split(rest, `"`) {
		if k%2 == 1 {
			names = append(names, f)
		}
	}
	return names, nil
}

// diffHSDEnvTable lists every way table differs from the hsd checkout
// at src, one problem per entry. Empty means equal.
func diffHSDEnvTable(src string, table map[string][]string) []string {
	var out []string
	for h, d := range hsdDrivers {
		got, err := hsdAllowEnv(src, d)
		if err != nil {
			out = append(out, h+": "+err.Error())
			continue
		}
		have := map[string]bool{}
		for _, e := range got {
			have[e] = true
		}
		want := map[string]bool{}
		for _, e := range table[h] {
			want[e] = true
			if !have[e] {
				out = append(out, h+": pod allows "+e+", hsd does not")
			}
		}
		for _, e := range got {
			if !want[e] {
				out = append(out, h+": hsd allows "+e+", pod does not")
			}
		}
	}
	return out
}

// The table must equal hsd's per-driver AllowEnv lists. Needs an hsd
// checkout; skipped without one. A set but unusable checkout fails.
func TestSecretEnvTableMatchesHSD(t *testing.T) {
	src := os.Getenv("POD_HSD_SRC")
	if src == "" {
		t.Skip("POD_HSD_SRC not set")
	}
	for _, p := range diffHSDEnvTable(src, runtime.HarnessSecretEnv) {
		t.Error(p)
	}
}

func writeDriver(t *testing.T, src, dir, body string) {
	t.Helper()
	d := filepath.Join(src, "internal", "driver", dir)
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "cred.go"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDiffHSDEnvTable(t *testing.T) {
	table := map[string][]string{
		"claude":   {"CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_API_KEY"},
		"codex":    {"OPENAI_API_KEY"},
		"opencode": {"OPENCODE_API_KEY"},
		"pi":       {"GROQ_API_KEY"},
	}
	build := func(t *testing.T, mut func(m map[string]string)) string {
		src := t.TempDir()
		m := map[string]string{
			"claudecode": "x := Spec{\n AllowEnv: []string{\"CLAUDE_CODE_OAUTH_TOKEN\", \"ANTHROPIC_API_KEY\"},\n}\n",
			"codex":      "x := Spec{\n AllowEnv:  []string{\"OPENAI_API_KEY\"},\n}\n",
			"opencode":   "x := Spec{\n AllowEnv: []string{\"OPENCODE_API_KEY\"},\n}\n",
			"pi":         "x := Spec{\n AllowEnv: []string{\"GROQ_API_KEY\"},\n}\n",
		}
		mut(m)
		for d, body := range m {
			if body != "" {
				writeDriver(t, src, d, body)
			}
		}
		return src
	}
	for name, tc := range map[string]struct {
		mut  func(m map[string]string)
		want string // substring of a problem; empty = no problems
	}{
		"equal":        {func(m map[string]string) {}, ""},
		"hsd extra":    {func(m map[string]string) { m["codex"] = "AllowEnv: []string{\"OPENAI_API_KEY\", \"CODEX_API_KEY\"}}" }, "hsd allows CODEX_API_KEY"},
		"hsd missing":  {func(m map[string]string) { m["claudecode"] = "AllowEnv: []string{\"ANTHROPIC_API_KEY\"}}" }, "pod allows CLAUDE_CODE_OAUTH_TOKEN"},
		"no AllowEnv":  {func(m map[string]string) { m["pi"] = "package pi\n" }, "pi: no AllowEnv"},
		"unterminated": {func(m map[string]string) { m["pi"] = "AllowEnv: []string{\"GROQ_API_KEY\"" }, "not terminated"},
		"dir renamed":  {func(m map[string]string) { m["opencode"] = "" }, "opencode:"},
	} {
		t.Run(name, func(t *testing.T) {
			got := diffHSDEnvTable(build(t, tc.mut), table)
			if tc.want == "" {
				if len(got) != 0 {
					t.Fatalf("problems on equal tables: %v", got)
				}
				return
			}
			if !strings.Contains(strings.Join(got, "\n"), tc.want) {
				t.Fatalf("problems %v lack %q", got, tc.want)
			}
		})
	}
	if got := diffHSDEnvTable(filepath.Join(t.TempDir(), "absent"), table); len(got) != len(hsdDrivers) {
		t.Fatalf("absent checkout: %v", got)
	}
}

// --- value shape ---------------------------------------------------

func TestNormalizeSecretShape(t *testing.T) {
	if v, err := runtime.NormalizeSecret([]byte("abcdefgh\n")); err != nil || string(v) != "abcdefgh" {
		t.Errorf("good: %q %v", v, err)
	}
	for name, in := range map[string]string{
		"short":     "abcdefg",
		"multiline": "abcdefgh\nijklmnop",
		"ctrl":      "abcdefgh\x01ijk",
		"json":      `{"claudeAiOauth":{"accessToken":"x","refreshToken":"y"}}`,
		"long":      strings.Repeat("a", runtime.MaxSecretLen+1),
	} {
		_, err := runtime.NormalizeSecret([]byte(in))
		if err == nil {
			t.Errorf("%s accepted", name)
			continue
		}
		if len(in) < 200 && strings.Contains(err.Error(), in) {
			t.Errorf("%s: error carries the value: %v", name, err)
		}
	}
}

// --- sources -------------------------------------------------------

func TestSourceRefusesRotatingLogins(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	t.Setenv("XDG_DATA_HOME", "")
	for _, p := range []string{
		filepath.Join(home, ".claude", ".credentials.json"),
		filepath.Join(home, ".claude", "anything"),
		filepath.Join(home, ".codex", "auth.json"),
		filepath.Join(home, ".pi", "agent", "token"),
		filepath.Join(home, ".local", "share", "opencode", "auth.json"),
		filepath.Join(home, "Library", "Keychains", "login.keychain-db"),
		filepath.Join(t.TempDir(), "auth.json"),
	} {
		err := runtime.SecretSource{Kind: runtime.SourceFile, Ref: p}.Validate()
		var rl *runtime.RefusedRotatingLogin
		if !errors.As(err, &rl) {
			t.Errorf("%s: err = %v, want rotating-login refusal", p, err)
		}
	}
	for _, k := range []string{"keychain", "claude-login", "codex-home", "auth-file"} {
		err := runtime.SecretSource{Kind: k, Ref: "x"}.Validate()
		var rl *runtime.RefusedRotatingLogin
		if !errors.As(err, &rl) {
			t.Errorf("kind %s: err = %v", k, err)
		}
	}
	err := runtime.SecretSource{Kind: runtime.SourceFile, Ref: filepath.Join(home, ".codex", "auth.json")}.Validate()
	if !strings.Contains(err.Error(), "refresh") || !strings.Contains(err.Error(), "setup-token") {
		t.Errorf("refusal lacks the documented reason: %v", err)
	}
}

func TestSourceRefusesSymlinkIntoLoginDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(home, ".claude", "tok")
	if err := os.WriteFile(target, []byte("abcdefghijkl"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "innocent")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	err := runtime.SecretSource{Kind: runtime.SourceFile, Ref: link}.Validate()
	var rl *runtime.RefusedRotatingLogin
	if !errors.As(err, &rl) {
		t.Errorf("symlink into login dir accepted: %v", err)
	}
}

func TestResolveSecretFileRules(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	good := filepath.Join(dir, "good")
	loose := filepath.Join(dir, "loose")
	link := filepath.Join(dir, "link")
	big := filepath.Join(dir, "big")
	for p, m := range map[string]os.FileMode{good: 0o600, loose: 0o644, big: 0o600} {
		content := secretVal + "\n"
		if p == big {
			content = strings.Repeat("a", runtime.MaxSecretLen+10)
		}
		if err := os.WriteFile(p, []byte(content), m); err != nil {
			t.Fatal(err)
		}
		_ = os.Chmod(p, m)
	}
	if err := os.Symlink(good, link); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	v, err := runtime.ResolveSecret(ctx, runtime.SecretSource{Kind: runtime.SourceFile, Ref: good})
	if err != nil || string(v) != secretVal {
		t.Fatalf("good: %q %v", v, err)
	}
	for name, p := range map[string]string{"loose": loose, "symlink": link, "big": big, "missing": filepath.Join(dir, "none")} {
		_, err := runtime.ResolveSecret(ctx, runtime.SecretSource{Kind: runtime.SourceFile, Ref: p})
		if err == nil {
			t.Errorf("%s accepted", name)
		} else if strings.Contains(err.Error(), secretVal) {
			t.Errorf("%s: error carries the value", name)
		}
	}
}

// aps: a fake `aps` on PATH writes the value into the output file the
// resolver names; argv must carry no value.
func TestResolveSecretFromAPS(t *testing.T) {
	bin := t.TempDir()
	log := filepath.Join(bin, "argv.log")
	script := `#!/bin/sh
echo "$@" >> "` + log + `"
# aps run <profile> -- sh -c <script> sh <out>
shift 3
PODKEY=` + secretVal + ` "$@"
`
	// the resolver reads $KEY from the child env: provide it
	script = `#!/bin/sh
echo "$@" >> "` + log + `"
shift 3
CLAUDE_CODE_OAUTH_TOKEN=` + secretVal + ` "$@"
`
	if err := os.WriteFile(filepath.Join(bin, "aps"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	v, err := runtime.ResolveSecret(context.Background(), runtime.SecretSource{
		Kind: runtime.SourceAPS, Ref: "ci/CLAUDE_CODE_OAUTH_TOKEN"})
	if err != nil || string(v) != secretVal {
		t.Fatalf("got %q %v", v, err)
	}
	argv, _ := os.ReadFile(log)
	if strings.Contains(string(argv), secretVal) {
		t.Errorf("value in aps argv: %s", argv)
	}
	if !strings.Contains(string(argv), "run ci --") {
		t.Errorf("aps argv = %s", argv)
	}
}

func TestResolveSecretAPSFailureDoesNotEcho(t *testing.T) {
	bin := t.TempDir()
	script := "#!/bin/sh\necho " + secretVal + " >&2\necho " + secretVal + "\nexit 3\n"
	if err := os.WriteFile(filepath.Join(bin, "aps"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	_, err := runtime.ResolveSecret(context.Background(), runtime.SecretSource{
		Kind: runtime.SourceAPS, Ref: "ci/CLAUDE_CODE_OAUTH_TOKEN"})
	if err == nil || strings.Contains(err.Error(), secretVal) {
		t.Errorf("err = %v", err)
	}
}

func TestParseAPSRef(t *testing.T) {
	if p, k, err := runtime.ParseAPSRef("ci-1/OPENAI_API_KEY"); err != nil || p != "ci-1" || k != "OPENAI_API_KEY" {
		t.Errorf("%q %q %v", p, k, err)
	}
	for _, bad := range []string{"", "x", "/K", "p/", "p/k", "-p/KEY", "p/KEY; rm -rf /", "../x/KEY", "a/b/C"} {
		if _, _, err := runtime.ParseAPSRef(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// --- provisioning --------------------------------------------------

func TestProvisionSecretWritesOverStdinAsRoot(t *testing.T) {
	c := secretConn("absent")
	wrote, err := provision(t, c, "claude", "CLAUDE_CODE_OAUTH_TOKEN", false)
	if err != nil || !wrote {
		t.Fatalf("wrote=%v err=%v", wrote, err)
	}
	if len(c.Stdins) != 1 || c.Stdins[0] != secretVal+"\n" {
		t.Fatalf("stdin = %q", c.Stdins)
	}
	// the value is in no command line, only on stdin
	if strings.Contains(c.Joined(), secretVal) || strings.Contains(strings.Join(c.StdinCalls, "\n"), secretVal) {
		t.Errorf("value in a command line:\n%s\n%v", c.Joined(), c.StdinCalls)
	}
	w := c.StdinCalls[0]
	for _, want := range []string{
		"docker exec -i -u 0:0 pod-alpha-hsd",
		"umask 077",
		"/var/lib/hsd/secrets/claude",
		"chown 0:0 /var/lib/hsd/secrets",
		`chown 0:0 "$t"`,
		"chmod 0700",
		`chmod 0600 "$t"`,
		"mv -n",
		"cat >",
	} {
		if !strings.Contains(w, want) {
			t.Errorf("write command lacks %q:\n%s", want, w)
		}
	}
	// the harness uid never gets it
	if strings.Contains(w, "1001") || strings.Contains(w, "chown pod") {
		t.Errorf("secret given to the harness account:\n%s", w)
	}
	// verified after write
	if !strings.Contains(c.Joined(), "stat -c") {
		t.Errorf("no post-write verification:\n%s", c.Joined())
	}
}

func TestProvisionSecretWriteIfAbsent(t *testing.T) {
	c := secretConn("present")
	wrote, err := provision(t, c, "claude", "CLAUDE_CODE_OAUTH_TOKEN", false)
	if err != nil || wrote {
		t.Fatalf("wrote=%v err=%v", wrote, err)
	}
	if len(c.Stdins) != 0 {
		t.Errorf("existing secret overwritten without --rotate")
	}
}

func TestProvisionSecretRotateOverwrites(t *testing.T) {
	c := secretConn("present")
	wrote, err := provision(t, c, "claude", "CLAUDE_CODE_OAUTH_TOKEN", true)
	if err != nil || !wrote {
		t.Fatalf("wrote=%v err=%v", wrote, err)
	}
	if len(c.StdinCalls) != 1 || !strings.Contains(c.StdinCalls[0], "mv -f") {
		t.Errorf("rotate must replace: %v", c.StdinCalls)
	}
}

func TestProvisionSecretRefusesSymlinkUnlessRotate(t *testing.T) {
	c := secretConn("link")
	if _, err := provision(t, c, "claude", "CLAUDE_CODE_OAUTH_TOKEN", false); err == nil {
		t.Error("symlink accepted")
	}
	if len(c.Stdins) != 0 {
		t.Error("wrote through a symlink")
	}
}

func TestProvisionSecretRefusesUnknownEnvBeforeTouchingSandbox(t *testing.T) {
	c := secretConn("absent")
	if _, err := provision(t, c, "claude", "OPENAI_API_KEY", false); err == nil {
		t.Fatal("undeclared env accepted")
	}
	if len(c.Calls) != 0 || len(c.Stdins) != 0 {
		t.Errorf("sandbox touched: %v", c.Calls)
	}
}

func TestProvisionSecretVerifiesPerms(t *testing.T) {
	for name, stat := range map[string]string{
		"loose file":  "700 0:0 directory\n700 0:0 directory\n644 0:0 regular file\n",
		"harness own": "700 0:0 directory\n700 0:0 directory\n600 1001:1001 regular file\n",
		"open dir":    "755 0:0 directory\n700 0:0 directory\n600 0:0 regular file\n",
		"symlink":     "700 0:0 directory\n700 0:0 directory\n600 0:0 symbolic link\n",
	} {
		c := secretConn("absent", runtimetest.Rule{Match: "stat -c", Reply: runtimetest.Reply{Stdout: stat}})
		if _, err := provision(t, c, "claude", "CLAUDE_CODE_OAUTH_TOKEN", false); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestProvisionSecretErrorsNeverCarryValue(t *testing.T) {
	c := secretConn("absent", runtimetest.Rule{Match: "cat >",
		Reply: runtimetest.Reply{Stderr: "boom " + secretVal, Err: errExit}})
	_, err := provision(t, c, "claude", "CLAUDE_CODE_OAUTH_TOKEN", false)
	if err == nil {
		t.Fatal("want error")
	}
	// stderr of the remote command is clipped diagnostic text; it is
	// the sandbox's own, and the value is never echoed by our scripts,
	// but the error must still not be built from stdin
	if strings.Contains(strings.ReplaceAll(err.Error(), "boom "+secretVal, ""), secretVal) {
		t.Errorf("error carries the value: %v", err)
	}
}

func TestProvisionSecretNeedsIsolatedRuntime(t *testing.T) {
	c := secretConn("absent")
	_, err := runtime.ProvisionSecret(context.Background(), mustRT(t, runtime.HostName), c, supSpec(),
		"claude", "CLAUDE_CODE_OAUTH_TOKEN", []byte(secretVal), false)
	if err == nil {
		t.Error("host runtime accepted a secret")
	}
	if len(c.Stdins) != 0 {
		t.Error("wrote on host")
	}
}

func TestRemoveSecret(t *testing.T) {
	c := secretConn("present")
	if err := runtime.RemoveSecret(context.Background(), dcSup(), c, supSpec(),
		"claude", "CLAUDE_CODE_OAUTH_TOKEN"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(c.Joined(), "rm -f /var/lib/hsd/secrets/claude/CLAUDE_CODE_OAUTH_TOKEN") {
		t.Errorf("no rm:\n%s", c.Joined())
	}
}

// --- supervisor start provisions declared secrets ------------------

func TestSupervisorStartProvisionsDeclaredSecrets(t *testing.T) {
	e := newSupEnv(t)
	dir := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	f := filepath.Join(dir, "tok")
	if err := os.WriteFile(f, []byte(secretVal+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	spec := supSpec()
	spec.Secrets = []runtime.DeclaredSecret{{
		Harness: "claude", Env: "CLAUDE_CODE_OAUTH_TOKEN",
		Source: runtime.SecretSource{Kind: runtime.SourceFile, Ref: f},
	}}
	c := newSupConn(
		runtimetest.Rule{Match: "echo link", Reply: runtimetest.Reply{Stdout: "absent\n"}},
		runtimetest.Rule{Match: "stat -c", Reply: runtimetest.Reply{Stdout: goodStat}},
	)
	if _, err := e.svc.Start(context.Background(), dcSup(), c, spec); err != nil {
		t.Fatal(err)
	}
	if len(c.Stdins) != 1 || c.Stdins[0] != secretVal+"\n" {
		t.Fatalf("stdins = %q", c.Stdins)
	}
	all := c.Joined()
	if strings.Contains(all, secretVal) || strings.Contains(e.notes.String(), secretVal) {
		t.Error("value leaked into commands or notes")
	}
	// the secret is in place before the supervisor could start a session
	// is not required, but it must precede the token mint
	if strings.Index(all, "echo link") > strings.Index(all, "token create") {
		t.Errorf("secrets provisioned after token mint:\n%s", all)
	}
}

func TestSupervisorStartRefusesBadDeclaredSecret(t *testing.T) {
	e := newSupEnv(t)
	spec := supSpec()
	spec.Secrets = []runtime.DeclaredSecret{{
		Harness: "claude", Env: "OPENAI_API_KEY",
		Source: runtime.SecretSource{Kind: runtime.SourceAPS, Ref: "p/OPENAI_API_KEY"},
	}}
	c := newSupConn()
	if _, err := e.svc.Start(context.Background(), dcSup(), c, spec); err == nil {
		t.Fatal("undeclared env accepted at start")
	}
	if strings.Contains(c.Joined(), "docker run") {
		t.Errorf("sandbox started before validation:\n%s", c.Joined())
	}
}

// --- harness homes -------------------------------------------------

func TestDevcontainerPreparesHarnessHomesBeforeSupervisorStarts(t *testing.T) {
	e := newSupEnv(t)
	c := newSupConn()
	if _, err := e.svc.Start(context.Background(), dcSup(), c, supSpec()); err != nil {
		t.Fatal(err)
	}
	all := c.Joined()
	iPrep := strings.Index(all, "docker run --rm --name pod-alpha-hsd-prep")
	iRun := strings.Index(all, "docker run -d --init --user 0:0")
	if iPrep < 0 || iRun < 0 || iPrep > iRun {
		t.Fatalf("homes must be prepared before the supervisor container starts (prep=%d run=%d):\n%s",
			iPrep, iRun, all)
	}
	prep := all[iPrep:]
	prep = prep[:strings.Index(prep, "\n")]
	for _, want := range []string{
		"-v pod-harness-claude:/home/pod/.claude",
		"-v pod-harness-codex:/home/pod/.codex",
		"-v pod-harness-opencode:/home/pod/.local/share/opencode",
		"-v pod-harness-pi:/home/pod/.pi",
		"1001:1001",
		"chmod 0700",
		"--cap-drop ALL",
	} {
		if !strings.Contains(prep, want) {
			t.Errorf("prep lacks %q:\n%s", want, prep)
		}
	}
	// never wipes
	for _, bad := range []string{"rm -rf", "rm -r ", "volume rm", "volume prune", "mkfs", "find "} {
		if strings.Contains(all, bad) {
			t.Errorf("destructive %q:\n%s", bad, all)
		}
	}
	if strings.Contains(prep, "rm -") && !strings.Contains(prep, "docker run --rm") {
		t.Errorf("prep deletes:\n%s", prep)
	}
}

func TestDevcontainerHomePrepIsIdempotentOnRunningSupervisor(t *testing.T) {
	e := newSupEnv(t)
	c := newSupConn(runtimetest.Rule{Match: "docker inspect",
		Reply: runtimetest.Reply{Stdout: "true\n"}})
	if _, err := e.svc.Start(context.Background(), dcSup(), c, supSpec()); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(c.Joined(), "-prep") {
		t.Errorf("running supervisor: homes already prepared, must not be touched:\n%s", c.Joined())
	}
}

func TestDevcontainerHomePrepOnRestart(t *testing.T) {
	e := newSupEnv(t)
	c := newSupConn(runtimetest.Rule{Match: "docker inspect",
		Reply: runtimetest.Reply{Stdout: "false\n"}})
	if _, err := e.svc.Start(context.Background(), dcSup(), c, supSpec()); err != nil {
		t.Fatal(err)
	}
	all := c.Joined()
	if !(strings.Index(all, "docker run --rm --name pod-alpha-hsd-prep") >= 0 &&
		strings.Index(all, "docker run --rm --name pod-alpha-hsd-prep") < strings.Index(all, "docker start")) {
		t.Errorf("homes prepared before restart:\n%s", all)
	}
}

func TestDevcontainerHomePrepFailureAbortsStart(t *testing.T) {
	e := newSupEnv(t)
	c := newSupConn(runtimetest.Rule{Match: "pod-alpha-hsd-prep", Reply: runtimetest.Reply{Err: errExit}})
	if _, err := e.svc.Start(context.Background(), dcSup(), c, supSpec()); err == nil {
		t.Fatal("start succeeded with unprepared homes")
	}
	if strings.Contains(c.Joined(), "docker run -d") {
		t.Errorf("supervisor started with unprepared homes:\n%s", c.Joined())
	}
}

func TestDevcontainerVolumePrefixIsConfigurable(t *testing.T) {
	e := newSupEnv(t)
	c := newSupConn()
	rt := runtime.NewDevcontainer(runtime.DevcontainerConfig{
		Image: testImage, VolumePrefix: "pod-sup-test-harness-",
	})
	if _, err := e.svc.Start(context.Background(), rt, c, supSpec()); err != nil {
		t.Fatal(err)
	}
	all := c.Joined()
	if !strings.Contains(all, "-v pod-sup-test-harness-claude:/home/pod/.claude") {
		t.Errorf("custom prefix unused:\n%s", all)
	}
	if strings.Contains(all, "pod-harness-") {
		t.Errorf("default volumes touched:\n%s", all)
	}
}

func mustRT(t *testing.T, name string) runtime.Runtime {
	t.Helper()
	rt, err := runtime.Default().Get(name)
	if err != nil {
		t.Fatal(err)
	}
	return rt
}
