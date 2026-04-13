package sync_test

import (
	"context"
	"strings"
	"testing"

	"hop.top/pod/internal/ssh/sshtest"
	psync "hop.top/pod/internal/sync"
)

func TestPull(t *testing.T) {
	runner := sshtest.NewFakeRunner()
	runner.RunOutput["rsync"] = []byte(rsyncStatsOutput)

	svc := psync.NewRsyncService(runner)

	st, err := svc.Pull(
		context.Background(),
		testPod(), testConn(),
		"/workspace/data", "./local",
		psync.Options{},
	)
	if err != nil {
		t.Fatalf("Pull: %v", err)
	}

	if st.Files != 142 {
		t.Errorf("files = %d; want 142", st.Files)
	}

	rsyncCall, err := runner.FindCall("rsync")
	if err != nil {
		t.Fatalf("no rsync call: %v", err)
	}
	s := rsyncCall.String()
	// Source should be remote.
	if !strings.Contains(s, "root@10.0.0.1:") {
		t.Errorf("missing remote src in %q", s)
	}
	// Dest should be local.
	if !strings.Contains(s, "./local/") {
		t.Errorf("missing local dest in %q", s)
	}
}
