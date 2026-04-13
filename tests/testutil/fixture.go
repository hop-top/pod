// Package testutil provides helpers for loading test fixtures.
package testutil

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// repoRoot returns the repository root by walking up from
// the directory containing this source file until go.mod
// is found.
func repoRoot() string {
	_, file, _, _ := runtime.Caller(0)
	dir := filepath.Dir(file)
	for {
		if _, err := os.Stat(
			filepath.Join(dir, "go.mod"),
		); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			panic("testutil: go.mod not found")
		}
		dir = parent
	}
}

// root is resolved once at init time.
var root = repoRoot()

// LoadFixture reads a fixture file relative to the repo
// root's tests/fixtures/ directory and returns its content
// as a string. It calls t.Fatal on error.
func LoadFixture(t *testing.T, path string) string {
	t.Helper()
	data := LoadFixtureBytes(t, path)
	return string(data)
}

// LoadFixtureBytes reads a fixture file relative to the
// repo root's tests/fixtures/ directory and returns raw
// bytes. It calls t.Fatal on error.
func LoadFixtureBytes(t *testing.T, path string) []byte {
	t.Helper()
	if filepath.IsAbs(path) || strings.Contains(path, "..") {
		t.Fatalf(
			"LoadFixtureBytes(%q): "+
				"absolute or '..' paths not allowed",
			path,
		)
	}
	full := filepath.Join(root, "tests", "fixtures", path)
	data, err := os.ReadFile(full)
	if err != nil {
		t.Fatalf("LoadFixtureBytes(%q): %v", path, err)
	}
	return data
}
