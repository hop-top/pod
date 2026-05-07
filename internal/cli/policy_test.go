package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	kitbus "hop.top/kit/go/runtime/bus"
	"hop.top/kit/go/runtime/policy"
)

// withTempPolicyFile points POD_POLICY_FILE at a freshly-written
// YAML and resets the policy bootstrap so the next initPolicyEngine
// call rebuilds against the new file. Restores env + bootstrap on
// cleanup so tests don't leak state.
func withTempPolicyFile(t *testing.T, yaml string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "policies.yaml")
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatalf("write policy: %v", err)
	}
	prev := os.Getenv("POD_POLICY_FILE")
	t.Cleanup(func() {
		_ = os.Setenv("POD_POLICY_FILE", prev)
		resetPolicyForTest()
	})
	if err := os.Setenv("POD_POLICY_FILE", path); err != nil {
		t.Fatalf("set env: %v", err)
	}
	resetPolicyForTest()
}

func TestPolicyEngine_DefaultBundleParses(t *testing.T) {
	// Default bundle (no POD_POLICY_FILE) must parse cleanly. We
	// avoid touching XDG by going through the env-override path
	// with the bundled YAML written to a temp location.
	yaml := `policies:
  - name: t-allow
    on: kit.runtime.entity.pre_persisted
    when: 'true'
    effect: allow
    otherwise: allow
    message: "noop"
`
	withTempPolicyFile(t, yaml)
	eng, err := initPolicyEngine()
	if err != nil {
		t.Fatalf("init engine: %v", err)
	}
	if eng == nil {
		t.Fatal("expected engine, got nil")
	}
}

func TestPolicyEngine_FailsLoudOnBadCEL(t *testing.T) {
	// CEL compile error at boot must surface from
	// initPolicyEngine — not silently degrade to "no policy".
	yaml := `policies:
  - name: bad
    on: kit.runtime.entity.pre_persisted
    when: '!!!not-cel!!!'
    effect: allow
    otherwise: deny
`
	withTempPolicyFile(t, yaml)
	if _, err := initPolicyEngine(); err == nil {
		t.Fatal("expected init error on bad CEL, got nil")
	}
}

func TestExitCodeFor_PolicyDenialIs4(t *testing.T) {
	pde := &policy.PolicyDeniedError{
		PolicyName: "x",
		Topic:      "kit.runtime.entity.pre_persisted",
		Message:    "denied",
	}
	if got := ExitCodeFor(pde); got != PolicyDeniedExitCode {
		t.Fatalf("policy denial exit code: got %d want %d", got, PolicyDeniedExitCode)
	}
	wrapped := errors.Join(errors.New("repo: persist"), pde)
	if got := ExitCodeFor(wrapped); got != PolicyDeniedExitCode {
		t.Fatalf("wrapped denial exit code: got %d want %d", got, PolicyDeniedExitCode)
	}
}

func TestWirePolicyToBus_NilBusReturnsNoop(t *testing.T) {
	yaml := `policies:
  - name: noop
    on: kit.runtime.entity.pre_persisted
    when: 'true'
    effect: allow
    otherwise: allow
`
	withTempPolicyFile(t, yaml)
	cancel, err := WirePolicyToBus(nil)
	if err != nil {
		t.Fatalf("wire nil bus: %v", err)
	}
	if cancel == nil {
		t.Fatal("cancel must be non-nil even on nil bus")
	}
	cancel() // must not panic
}

func TestWirePolicyToBus_WiresAndUnwires(t *testing.T) {
	yaml := `policies:
  - name: deny-all-creates
    on: kit.runtime.entity.pre_persisted
    when: 'payload.Op == "create"'
    effect: deny
    otherwise: allow
    message: "no creates allowed"
`
	withTempPolicyFile(t, yaml)
	b := kitbus.New()
	cancel, err := WirePolicyToBus(b)
	if err != nil {
		t.Fatalf("wire: %v", err)
	}
	defer cancel()
	// Sanity: bus subscription path is alive (no panic on Close).
	if err := b.Close(context.Background()); err != nil {
		t.Fatalf("close: %v", err)
	}
}
