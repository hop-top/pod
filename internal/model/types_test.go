package model

import "testing"

func TestModelStatus_String(t *testing.T) {
	tests := []struct {
		status ModelStatus
		want   string
	}{
		{StatusStarting, "starting"},
		{StatusReady, "ready"},
		{StatusError, "error"},
		{StatusStopped, "stopped"},
	}
	for _, tt := range tests {
		if got := tt.status.String(); got != tt.want {
			t.Errorf("String() = %q, want %q", got, tt.want)
		}
	}
}

func TestParseModelStatus(t *testing.T) {
	for _, name := range []string{
		"starting", "ready", "error", "stopped",
	} {
		s, err := ParseModelStatus(name)
		if err != nil {
			t.Errorf("ParseModelStatus(%q): %v", name, err)
		}
		if s.String() != name {
			t.Errorf("roundtrip %q -> %q", name, s.String())
		}
	}
	_, err := ParseModelStatus("bogus")
	if err == nil {
		t.Error("expected error for unknown status")
	}
}

func TestModelTemplate_GPURequirement(t *testing.T) {
	tmpl := ModelTemplate{MinGPUs: 2, MinVRAM: 80}
	got := tmpl.GPURequirement()
	want := "2 GPU(s) with 80 GB VRAM each"
	if got != want {
		t.Errorf("GPURequirement() = %q, want %q", got, want)
	}
}

func TestDefaultServeOpts(t *testing.T) {
	opts := DefaultServeOpts()
	if opts.MemoryPct != 100 {
		t.Errorf("MemoryPct = %d, want 100", opts.MemoryPct)
	}
	if !opts.Wait {
		t.Error("Wait should default to true")
	}
}
