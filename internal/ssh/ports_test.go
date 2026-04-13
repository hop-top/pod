package ssh

import (
	"errors"
	"net"
	"testing"
)

func TestForwardArgs(t *testing.T) {
	ports := []PortMapping{
		{Local: 8888, Remote: 8888},
		{Local: 9000, Remote: 6006},
	}

	args := ForwardArgs(ports)
	want := []string{
		"-L", "8888:localhost:8888",
		"-L", "9000:localhost:6006",
	}

	if len(args) != len(want) {
		t.Fatalf("len = %d; want %d", len(args), len(want))
	}
	for i, a := range args {
		if a != want[i] {
			t.Errorf("args[%d] = %q; want %q", i, a, want[i])
		}
	}
}

func TestForwardDescriptions(t *testing.T) {
	ports := []PortMapping{
		{Local: 8741, Remote: 8741},
		{Local: 8888, Remote: 8888},
	}

	descs := ForwardDescriptions(ports)
	if len(descs) != 2 {
		t.Fatalf("len = %d; want 2", len(descs))
	}
	if descs[0] != "8741->8741" {
		t.Errorf("descs[0] = %q", descs[0])
	}
}

func TestFormatForwards(t *testing.T) {
	ports := []PortMapping{
		{Local: 8741, Remote: 8741},
		{Local: 6006, Remote: 6006},
	}
	got := FormatForwards(ports)
	want := "8741->8741, 6006->6006"
	if got != want {
		t.Errorf("FormatForwards = %q; want %q", got, want)
	}
}

func TestPortChecker_CheckConflicts_AllFree(t *testing.T) {
	pc := &PortChecker{
		CheckFunc: func(port int) error { return nil },
	}
	ports := []PortMapping{{Local: 8888, Remote: 8888}}
	if err := pc.CheckConflicts(ports); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestPortChecker_CheckConflicts_Conflict(t *testing.T) {
	conflictPort := 9999
	pc := &PortChecker{
		CheckFunc: func(port int) error {
			if port == conflictPort {
				return errors.New("in use")
			}
			return nil
		},
	}

	ports := []PortMapping{
		{Local: 8888, Remote: 8888},
		{Local: conflictPort, Remote: conflictPort},
	}

	err := pc.CheckConflicts(ports)
	if err == nil {
		t.Fatal("expected conflict error")
	}

	var pce *PortConflictError
	if !errors.As(err, &pce) {
		t.Fatalf("expected PortConflictError; got %T", err)
	}
	if pce.Port != conflictPort {
		t.Errorf("port = %d; want %d", pce.Port, conflictPort)
	}
}

func TestPortChecker_RealCheck(t *testing.T) {
	// bind a port, then verify conflict detection
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	port := ln.Addr().(*net.TCPAddr).Port
	pc := NewPortChecker()

	err = pc.CheckConflicts(
		[]PortMapping{{Local: port, Remote: port}},
	)
	if err == nil {
		t.Error("expected conflict on bound port")
	}

	var pce *PortConflictError
	if !errors.As(err, &pce) {
		t.Fatalf("expected PortConflictError; got %T", err)
	}
}
