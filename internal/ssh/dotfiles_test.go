package ssh

import (
	"context"
	"crypto/md5"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hop.top/pod/internal/domain"
)

func TestDotfileSyncer_Sync_UploadsFiles(t *testing.T) {
	home, _ := os.UserHomeDir()

	// only test files that actually exist locally
	var existing []string
	for _, f := range DefaultDotfiles {
		if _, err := os.Stat(
			filepath.Join(home, f),
		); err == nil {
			existing = append(existing, f)
		}
	}
	if len(existing) == 0 {
		t.Skip("no default dotfiles exist locally")
	}

	runner := NewFakeRunner()
	// make remote md5 mismatch to force sync
	runner.RunOutput["ssh"] = []byte("0000000000000000")

	syncer := &DotfileSyncer{
		Runner: runner,
		Files:  existing,
	}

	cfg := &domain.SSHConfig{
		Host: "10.0.0.1", User: "ubuntu",
		KeyPath: "/tmp/key",
	}
	pod := &domain.Pod{Name: "test-pod"}

	synced, err := syncer.Sync(
		context.Background(), pod, cfg,
	)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}

	if len(synced) != len(existing) {
		t.Errorf(
			"synced %d files; want %d",
			len(synced), len(existing),
		)
	}

	// verify scp calls
	scpCalls := 0
	for _, c := range runner.Calls {
		if c.Name == "scp" {
			scpCalls++
		}
	}
	if scpCalls != len(existing) {
		t.Errorf(
			"scp calls = %d; want %d",
			scpCalls, len(existing),
		)
	}
}

func TestDotfileSyncer_Sync_SkipsMissing(t *testing.T) {
	runner := NewFakeRunner()
	syncer := &DotfileSyncer{
		Runner: runner,
		Files:  []string{".nonexistent-dotfile-xyz"},
	}

	cfg := &domain.SSHConfig{
		Host: "10.0.0.1", User: "ubuntu",
	}
	pod := &domain.Pod{Name: "test-pod"}

	synced, err := syncer.Sync(
		context.Background(), pod, cfg,
	)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if len(synced) != 0 {
		t.Errorf("synced %d; want 0", len(synced))
	}
}

func TestDotfileSyncer_Sync_SkipsUnchanged(t *testing.T) {
	// create a temp dotfile
	dir := t.TempDir()
	dotfile := filepath.Join(dir, ".testrc")
	content := []byte("# test content\n")
	os.WriteFile(dotfile, content, 0600)

	hash := fmt.Sprintf("%x", md5.Sum(content))

	runner := NewFakeRunner()
	// remote returns matching hash
	runner.RunOutput["ssh"] = []byte(
		hash + "  /home/ubuntu/.testrc\n",
	)

	syncer := &DotfileSyncer{
		Runner: runner,
		Files:  []string{".testrc"},
	}

	// override home for this test
	origHome := os.Getenv("HOME")
	os.Setenv("HOME", dir)
	defer os.Setenv("HOME", origHome)

	cfg := &domain.SSHConfig{
		Host: "10.0.0.1", User: "ubuntu",
	}
	pod := &domain.Pod{Name: "test-pod"}

	synced, err := syncer.Sync(
		context.Background(), pod, cfg,
	)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if len(synced) != 0 {
		t.Errorf("synced %d; want 0 (unchanged)", len(synced))
	}
}

func TestDotfileSyncer_CustomPort(t *testing.T) {
	dir := t.TempDir()
	dotfile := filepath.Join(dir, ".testrc")
	os.WriteFile(dotfile, []byte("x"), 0600)

	runner := NewFakeRunner()
	runner.RunOutput["ssh"] = []byte("mismatch")

	syncer := &DotfileSyncer{
		Runner: runner,
		Files:  []string{".testrc"},
	}

	origHome := os.Getenv("HOME")
	os.Setenv("HOME", dir)
	defer os.Setenv("HOME", origHome)

	cfg := &domain.SSHConfig{
		Host: "10.0.0.1", User: "ubuntu", Port: 2222,
	}
	pod := &domain.Pod{Name: "test-pod"}

	_, err := syncer.Sync(context.Background(), pod, cfg)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}

	// check that scp uses -P for custom port
	for _, c := range runner.Calls {
		if c.Name == "scp" {
			joined := strings.Join(c.Args, " ")
			if !strings.Contains(joined, "-P 2222") {
				t.Errorf(
					"scp missing -P 2222; args: %v",
					c.Args,
				)
			}
		}
	}
}
