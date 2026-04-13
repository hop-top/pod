package sync_test

import (
	"context"
	"strings"
	"testing"

	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/ssh/sshtest"
	psync "hop.top/pod/internal/sync"
)

func testPod() *domain.Pod {
	return &domain.Pod{
		ID:   "pod-1",
		Name: "quiet-raven",
	}
}

func testConn() *domain.SSHConfig {
	return &domain.SSHConfig{
		Host:    "10.0.0.1",
		Port:    22,
		User:    "root",
		KeyPath: "/tmp/key",
	}
}

const rsyncStatsOutput = `Number of files: 150
Number of regular files transferred: 142
Total transferred file size: 2,300,000,000 bytes
`

func TestPush(t *testing.T) {
	runner := sshtest.NewFakeRunner()
	// mkdir succeeds
	runner.RunOutput["ssh"] = nil
	// rsync returns stats
	runner.RunOutput["rsync"] = []byte(rsyncStatsOutput)

	svc := psync.NewRsyncService(runner)

	st, err := svc.Push(
		context.Background(),
		testPod(), testConn(),
		"./data", "/workspace/data",
		psync.Options{},
	)
	if err != nil {
		t.Fatalf("Push: %v", err)
	}

	if st.Files != 142 {
		t.Errorf("files = %d; want 142", st.Files)
	}
	if st.Bytes != 2_300_000_000 {
		t.Errorf("bytes = %d; want 2300000000", st.Bytes)
	}

	// Verify mkdir was called.
	mkdirCall, err := runner.FindCall("ssh")
	if err != nil {
		t.Fatalf("no ssh call: %v", err)
	}
	if !strings.Contains(mkdirCall.String(), "mkdir -p") {
		t.Errorf(
			"expected mkdir -p in %q", mkdirCall,
		)
	}

	// Verify rsync was called with correct args.
	rsyncCall, err := runner.FindCall("rsync")
	if err != nil {
		t.Fatalf("no rsync call: %v", err)
	}
	rsyncStr := rsyncCall.String()
	if !strings.Contains(rsyncStr, "-avz") {
		t.Errorf("missing -avz in %q", rsyncStr)
	}
	if !strings.Contains(rsyncStr, "--stats") {
		t.Errorf("missing --stats in %q", rsyncStr)
	}
	if !strings.Contains(rsyncStr, "root@10.0.0.1") {
		t.Errorf("missing dest in %q", rsyncStr)
	}
}

func TestPush_DryRun(t *testing.T) {
	runner := sshtest.NewFakeRunner()
	runner.RunOutput["rsync"] = []byte(rsyncStatsOutput)

	svc := psync.NewRsyncService(runner)

	_, err := svc.Push(
		context.Background(),
		testPod(), testConn(),
		"./data", "/workspace/data",
		psync.Options{DryRun: true},
	)
	if err != nil {
		t.Fatalf("Push: %v", err)
	}

	rsyncCall, err := runner.FindCall("rsync")
	if err != nil {
		t.Fatalf("no rsync call: %v", err)
	}
	if !strings.Contains(
		rsyncCall.String(), "--dry-run",
	) {
		t.Errorf("missing --dry-run in %q", rsyncCall)
	}
}

func TestPush_Delete(t *testing.T) {
	runner := sshtest.NewFakeRunner()
	runner.RunOutput["rsync"] = []byte(rsyncStatsOutput)

	svc := psync.NewRsyncService(runner)

	_, err := svc.Push(
		context.Background(),
		testPod(), testConn(),
		"./data", "/workspace/data",
		psync.Options{Delete: true},
	)
	if err != nil {
		t.Fatalf("Push: %v", err)
	}

	rsyncCall, err := runner.FindCall("rsync")
	if err != nil {
		t.Fatalf("no rsync call: %v", err)
	}
	if !strings.Contains(
		rsyncCall.String(), "--delete",
	) {
		t.Errorf("missing --delete in %q", rsyncCall)
	}
}

func TestPush_CustomExcludes(t *testing.T) {
	runner := sshtest.NewFakeRunner()
	runner.RunOutput["rsync"] = []byte(rsyncStatsOutput)

	svc := psync.NewRsyncService(runner)

	_, err := svc.Push(
		context.Background(),
		testPod(), testConn(),
		"./data", "/workspace/data",
		psync.Options{
			Excludes: []string{"*.log", "tmp/"},
		},
	)
	if err != nil {
		t.Fatalf("Push: %v", err)
	}

	rsyncCall, err := runner.FindCall("rsync")
	if err != nil {
		t.Fatalf("no rsync call: %v", err)
	}
	s := rsyncCall.String()
	// Default excludes should be present.
	if !strings.Contains(s, ".git") {
		t.Errorf("missing default exclude .git")
	}
	// Custom excludes should be present.
	if !strings.Contains(s, "*.log") {
		t.Errorf("missing custom exclude *.log")
	}
}

func TestPush_NonStandardPort(t *testing.T) {
	runner := sshtest.NewFakeRunner()
	runner.RunOutput["rsync"] = []byte(rsyncStatsOutput)

	svc := psync.NewRsyncService(runner)
	conn := testConn()
	conn.Port = 2222

	_, err := svc.Push(
		context.Background(),
		testPod(), conn,
		"./data", "/workspace/data",
		psync.Options{},
	)
	if err != nil {
		t.Fatalf("Push: %v", err)
	}

	rsyncCall, err := runner.FindCall("rsync")
	if err != nil {
		t.Fatalf("no rsync call: %v", err)
	}
	if !strings.Contains(rsyncCall.String(), "-p 2222") {
		t.Errorf("missing -p 2222 in rsync ssh cmd")
	}
}
