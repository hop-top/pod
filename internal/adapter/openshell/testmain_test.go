package openshell

import (
	"os"
	"testing"
)

// TestMain keeps pinned known_hosts files out of the real state
// directory; tests asserting exact paths set their own
// XDG_STATE_HOME.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "pod-openshell-state-")
	if err != nil {
		panic(err)
	}
	if err := os.Setenv("XDG_STATE_HOME", dir); err != nil {
		panic(err)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}
