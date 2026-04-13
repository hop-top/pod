package top

import (
	"testing"

	"hop.top/pod/tests/testutil"
)

func TestParseNvidiaSMI_TwoGPUs(t *testing.T) {
	input := testutil.LoadFixture(t, "nvidia/2gpu.csv")

	gpus, err := ParseNvidiaSMI(input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(gpus) != 2 {
		t.Fatalf("expected 2 GPUs, got %d", len(gpus))
	}

	if gpus[0].Utilization != 82 {
		t.Errorf(
			"gpu0 util = %v, want 82",
			gpus[0].Utilization,
		)
	}
	if gpus[0].Temperature != 72 {
		t.Errorf(
			"gpu0 temp = %d, want 72",
			gpus[0].Temperature,
		)
	}
	// 39117 MiB ~ 38.2 GB
	if gpus[0].VRAMUsed < 38.0 ||
		gpus[0].VRAMUsed > 39.0 {
		t.Errorf(
			"gpu0 vram_used = %.1f, want ~38.2",
			gpus[0].VRAMUsed,
		)
	}
	if gpus[1].Index != 1 {
		t.Errorf(
			"gpu1 index = %d, want 1",
			gpus[1].Index,
		)
	}
}

func TestParseNvidiaSMI_SingleGPU(t *testing.T) {
	input := testutil.LoadFixture(t, "nvidia/1gpu.csv")
	gpus, err := ParseNvidiaSMI(input)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if len(gpus) != 1 {
		t.Fatalf("expected 1 GPU, got %d", len(gpus))
	}
}

func TestParseNvidiaSMI_NotFound(t *testing.T) {
	input := testutil.LoadFixture(
		t, "nvidia/not-found.txt",
	)
	gpus, err := ParseNvidiaSMI(input)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if gpus != nil {
		t.Errorf("expected nil for missing nvidia-smi")
	}
}

func TestParseNvidiaSMI_Empty(t *testing.T) {
	gpus, err := ParseNvidiaSMI("")
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if gpus != nil {
		t.Errorf("expected nil for empty input")
	}
}

func TestParseNvidiaSMI_BadFormat(t *testing.T) {
	input := testutil.LoadFixture(
		t, "nvidia/bad-format.txt",
	)
	_, err := ParseNvidiaSMI(input)
	if err == nil {
		t.Error("expected error for bad format")
	}
}
