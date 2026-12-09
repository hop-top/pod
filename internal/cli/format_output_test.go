package cli_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hop.top/pod/internal/cli"
)

// stdoutDoc runs args and asserts stdout is exactly one JSON object
// or array, returning it decoded.
func stdoutDoc(t *testing.T, app *cli.App, args ...string) any {
	t.Helper()
	out, errOut, err := runSplit(t, app, args...)
	if err != nil {
		t.Fatalf("%v: %v\nstderr: %s", args, err, errOut)
	}
	dec := json.NewDecoder(strings.NewReader(out))
	var doc any
	if err := dec.Decode(&doc); err != nil {
		t.Fatalf("%v: stdout is not JSON: %v\n%q", args, err, out)
	}
	if dec.More() {
		t.Fatalf("%v: stdout holds more than one document: %q", args, out)
	}
	return doc
}

func TestAdapterInstallFormatJSON(t *testing.T) {
	doc := stdoutDoc(t, testApp(t), "adapter", "install", "mock", "--format", "json")
	m, ok := doc.(map[string]any)
	if !ok || m["adapter"] != "mock" {
		t.Fatalf("unexpected document: %v", doc)
	}
	if _, ok := m["commands"].([]any); !ok {
		t.Fatalf("commands missing or not a list: %v", m)
	}
}

func TestAdapterInstallHumanStaysProse(t *testing.T) {
	out, _, err := runSplit(t, testApp(t), "adapter", "install", "mock")
	if err != nil {
		t.Fatal(err)
	}
	if json.Valid([]byte(out)) || strings.TrimSpace(out) == "" {
		t.Fatalf("human output should be prose, got %q", out)
	}
}

func TestUploadFormatJSON(t *testing.T) {
	app := testApp(t)
	if _, err := run(t, app, "create", "up-fmt", "--provider", "mock"); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(t.TempDir(), "f.txt")
	if err := os.WriteFile(local, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	doc := stdoutDoc(t, app, "upload", "up-fmt", local, "/tmp/f.txt", "--format", "json")
	m, ok := doc.(map[string]any)
	if !ok || m["pod"] != "up-fmt" || m["uploaded"] != true || m["remote"] != "/tmp/f.txt" {
		t.Fatalf("unexpected document: %v", doc)
	}
}

func TestLaunchListToolsFormatJSON(t *testing.T) {
	doc := stdoutDoc(t, testApp(t), "launch", "--format", "json")
	rows, ok := doc.([]any)
	if !ok || len(rows) == 0 {
		t.Fatalf("expected a non-empty tool list, got %v", doc)
	}
	first, _ := rows[0].(map[string]any)
	if first["name"] == nil || first["type"] == nil {
		t.Fatalf("tool row lacks name/type: %v", first)
	}
}

func TestLaunchViewerDryRunFormatJSON(t *testing.T) {
	app := testApp(t)
	if _, err := run(t, app, "create", "view-fmt", "--provider", "mock"); err != nil {
		t.Fatal(err)
	}
	doc := stdoutDoc(t, app, "launch", "viewer", "--pod", "view-fmt", "--dry-run", "--format", "json")
	m, ok := doc.(map[string]any)
	if !ok || m["pod"] != "view-fmt" || m["tool"] != "viewer" || m["dry_run"] != true {
		t.Fatalf("unexpected document: %v", doc)
	}
	if steps, _ := m["steps"].([]any); len(steps) == 0 {
		t.Fatalf("plan has no steps: %v", m)
	}
}

func TestLaunchViewerDryRunHumanStaysProse(t *testing.T) {
	app := testApp(t)
	if _, err := run(t, app, "create", "view-human", "--provider", "mock"); err != nil {
		t.Fatal(err)
	}
	out, errOut, err := runSplit(t, app, "launch", "viewer", "--pod", "view-human", "--dry-run")
	if err != nil {
		t.Fatal(err)
	}
	if all := out + errOut; !strings.Contains(all, "Steps:") || !strings.Contains(all, "view-human") {
		t.Fatalf("human plan lost its prose: %q", all)
	}
}

func TestImplicitSSHFormatJSON(t *testing.T) {
	app := testApp(t)
	if _, err := run(t, app, "create", "ssh-fmt", "--provider", "mock"); err != nil {
		t.Fatal(err)
	}
	doc := stdoutDoc(t, app, "ssh-fmt", "--format", "json")
	m, ok := doc.(map[string]any)
	if !ok || m["name"] != "ssh-fmt" || m["next"] != "pod show ssh-fmt" {
		t.Fatalf("unexpected document: %v", doc)
	}
}
