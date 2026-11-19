package runtime_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hop.top/pod/internal/runtime"
)

func TestSecretStoreRoundTripHasNoValuesAndPrivateModes(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := &runtime.SecretStore{Dir: filepath.Join(t.TempDir(), "secrets")}
	d := runtime.DeclaredSecret{Harness: "claude", Env: "CLAUDE_CODE_OAUTH_TOKEN",
		Source: runtime.SecretSource{Kind: runtime.SourceAPS, Ref: "ci/CLAUDE_CODE_OAUTH_TOKEN"}}
	if err := s.Put("alpha", d); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load("alpha")
	if err != nil || len(got) != 1 || got[0] != d {
		t.Fatalf("load = %+v %v", got, err)
	}
	fi, _ := os.Stat(filepath.Join(s.Dir, "alpha.json"))
	di, _ := os.Stat(s.Dir)
	if fi.Mode().Perm() != 0o600 || di.Mode().Perm() != 0o700 {
		t.Errorf("modes file=%o dir=%o", fi.Mode().Perm(), di.Mode().Perm())
	}
	// replace, not duplicate
	if err := s.Put("alpha", d); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Load("alpha"); len(got) != 1 {
		t.Errorf("duplicate: %+v", got)
	}
	if ok, err := s.Remove("alpha", "claude", "CLAUDE_CODE_OAUTH_TOKEN"); !ok || err != nil {
		t.Errorf("remove = %v %v", ok, err)
	}
	if ok, _ := s.Remove("alpha", "claude", "CLAUDE_CODE_OAUTH_TOKEN"); ok {
		t.Error("second remove reported found")
	}
}

func TestSecretStoreRefusesBadDeclarations(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := &runtime.SecretStore{Dir: t.TempDir()}
	if err := s.Put("alpha", runtime.DeclaredSecret{Harness: "claude", Env: "OPENAI_API_KEY",
		Source: runtime.SecretSource{Kind: runtime.SourceAPS, Ref: "p/OPENAI_API_KEY"}}); err == nil {
		t.Error("undeclared env stored")
	}
	if err := s.Put("../x", runtime.DeclaredSecret{}); err == nil {
		t.Error("path-like pod name accepted")
	}
	// a hand-edited file that asks for a rotating-login import is refused on load
	bad := `{"pod":"beta","secrets":[{"harness":"codex","env":"OPENAI_API_KEY","source":{"kind":"keychain","ref":"codex"}}]}`
	if err := os.WriteFile(filepath.Join(s.Dir, "beta.json"), []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := s.Load("beta")
	if err == nil || !strings.Contains(err.Error(), "rotating") && !strings.Contains(err.Error(), "refresh") {
		t.Errorf("rotating-login source loaded: %v", err)
	}
}

func TestSessionCredentialsCarryPathsOnly(t *testing.T) {
	ds := []runtime.DeclaredSecret{
		{Harness: "claude", Env: "CLAUDE_CODE_OAUTH_TOKEN"},
		{Harness: "codex", Env: "OPENAI_API_KEY"},
	}
	got := runtime.SessionCredentials(ds, "claude")
	if len(got) != 1 || got[0].Env != "CLAUDE_CODE_OAUTH_TOKEN" ||
		got[0].File != "/var/lib/hsd/secrets/claude/CLAUDE_CODE_OAUTH_TOKEN" {
		t.Errorf("got %+v", got)
	}
	if len(runtime.SessionCredentials(ds, "pi")) != 0 {
		t.Error("pi got credentials")
	}
}
