package runtime

import (
	"os/exec"
	"strings"
	"testing"
)

// The command string must survive two shells: the remote one that
// parses Exec's string, then tmux's bash -lc.
func TestNewSessionCmdRoundTrip(t *testing.T) {
	spec := Spec{Binary: "printf", Session: "s",
		Args: []string{"%s|", "it's a \"test\"", "$HOME", "a b"},
		Env:  map[string]string{"K": "v 1"}, Workdir: "/tmp"}
	cmd := strings.Replace(HostNewSessionCmd(spec),
		"tmux new-session -d -s s -c '/tmp'", "printf '%s\\n' ", 1)
	// printf receives the shell-command as one arg; run it with bash -c.
	out, err := exec.Command("sh", "-c", cmd).Output()
	if err != nil {
		t.Fatal(err)
	}
	inner := strings.TrimSpace(string(out))
	got, err := exec.Command("sh", "-c", inner).Output()
	if err != nil {
		t.Fatal(err, inner)
	}
	if string(got) != "it's a \"test\"|$HOME|a b|" {
		t.Fatalf("got %q inner %q", got, inner)
	}
}
