package ssh

import "testing"

func TestDefaultConnectOptions(t *testing.T) {
	opts := DefaultConnectOptions()

	if opts.Port != 22 {
		t.Errorf("port = %d; want 22", opts.Port)
	}
	if !opts.SyncDotfiles {
		t.Error("SyncDotfiles should default to true")
	}
	if opts.TmuxSession != "pod-" {
		t.Errorf(
			"TmuxSession = %q; want %q",
			opts.TmuxSession, "pod-",
		)
	}

	wantPorts := []PortMapping{
		{8741, 8741},
		{8888, 8888},
		{6006, 6006},
	}
	if len(opts.ForwardPorts) != len(wantPorts) {
		t.Fatalf(
			"ForwardPorts len = %d; want %d",
			len(opts.ForwardPorts), len(wantPorts),
		)
	}
	for i, pm := range opts.ForwardPorts {
		if pm != wantPorts[i] {
			t.Errorf(
				"ForwardPorts[%d] = %+v; want %+v",
				i, pm, wantPorts[i],
			)
		}
	}
}

func TestDefaultExecOptions(t *testing.T) {
	opts := DefaultExecOptions()

	if opts.Port != 22 {
		t.Errorf("port = %d; want 22", opts.Port)
	}
	if opts.TTY {
		t.Error("TTY should default to false")
	}
}
