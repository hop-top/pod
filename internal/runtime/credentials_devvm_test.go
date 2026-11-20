package runtime

import (
	"strings"
	"testing"
)

// A devvm VM's user has passwordless sudo, so pod never writes a
// declared secret into one; the refusal points at devvm's own
// host-side credential commands instead.
func TestSecretSandboxRefusesDevvmWithDevvmCommands(t *testing.T) {
	_, err := secretSandboxOf(devvm{})
	if err == nil {
		t.Fatal("devvm accepted as a secret sandbox")
	}
	msg := err.Error()
	for _, want := range []string{
		"devvm secret set", "devvm agent login", "pod host", "--runtime devcontainer",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("devvm refusal %q lacks %q", msg, want)
		}
	}
}

func TestSecretSandboxRefusesOtherRuntimesGenerically(t *testing.T) {
	rt, err := Default().Get("host")
	if err != nil {
		t.Skipf("host runtime not registered: %v", err)
	}
	_, err = secretSandboxOf(rt)
	if err == nil {
		t.Fatal("host accepted as a secret sandbox")
	}
	msg := err.Error()
	if strings.Contains(msg, "devvm") {
		t.Errorf("host refusal mentions devvm: %q", msg)
	}
	if !strings.Contains(msg, "--runtime devcontainer") {
		t.Errorf("host refusal lacks the devcontainer fix: %q", msg)
	}
}
