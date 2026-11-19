package sshonly

import (
	"os"
	"testing"
)

// TestMain keeps pinned known_hosts files out of the real state
// dir; tests that assert paths set their own XDG_STATE_HOME.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "pod-sshonly-state-")
	if err != nil {
		panic(err)
	}
	os.Setenv("XDG_STATE_HOME", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
