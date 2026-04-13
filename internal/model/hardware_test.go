package model

import (
	"testing"

	"hop.top/pod/internal/domain"
)

func TestValidateHardware_Sufficient(t *testing.T) {
	gpus := domain.GPUSpec{Type: "H100", Count: 2}
	tmpl := ModelTemplate{MinGPUs: 2, MinVRAM: 80}
	if err := ValidateHardware(gpus, tmpl, 0, 100); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestValidateHardware_InsufficientGPUs(t *testing.T) {
	gpus := domain.GPUSpec{Type: "A100", Count: 1}
	tmpl := ModelTemplate{MinGPUs: 2, MinVRAM: 80}
	err := ValidateHardware(gpus, tmpl, 0, 100)
	if err == nil {
		t.Fatal("expected error for insufficient GPUs")
	}
	hwErr, ok := err.(*HardwareError)
	if !ok {
		t.Fatalf("expected *HardwareError, got %T", err)
	}
	if hwErr.Required.MinGPUs != 2 {
		t.Errorf("MinGPUs = %d, want 2",
			hwErr.Required.MinGPUs)
	}
}

func TestValidateHardware_MemoryOvercommit(t *testing.T) {
	gpus := domain.GPUSpec{Type: "H100", Count: 2}
	tmpl := ModelTemplate{MinGPUs: 1, MinVRAM: 24}
	err := ValidateHardware(gpus, tmpl, 60, 50)
	if err == nil {
		t.Fatal("expected error for memory overcommit")
	}
	hwErr, ok := err.(*HardwareError)
	if !ok {
		t.Fatalf("expected *HardwareError, got %T", err)
	}
	if hwErr.Allocated != 60 {
		t.Errorf("Allocated = %d, want 60",
			hwErr.Allocated)
	}
}

func TestValidateHardware_MemoryExact100(t *testing.T) {
	gpus := domain.GPUSpec{Type: "H100", Count: 2}
	tmpl := ModelTemplate{MinGPUs: 1, MinVRAM: 24}
	if err := ValidateHardware(gpus, tmpl, 50, 50); err != nil {
		t.Errorf("exact 100%% should pass: %v", err)
	}
}

func TestAllocatedMemory(t *testing.T) {
	instances := []ModelInstance{
		{Status: StatusReady, MemoryPct: 40},
		{Status: StatusStarting, MemoryPct: 30},
		{Status: StatusStopped, MemoryPct: 20},
	}
	got := AllocatedMemory(instances)
	want := 70 // ready + starting, not stopped
	if got != want {
		t.Errorf("AllocatedMemory = %d, want %d", got, want)
	}
}

func TestHardwareError_Error(t *testing.T) {
	err := &HardwareError{
		PodGPUs:   domain.GPUSpec{Type: "A100", Count: 1},
		Required:  GPURequirement{MinGPUs: 2, MinVRAM: 80},
		Allocated: 50,
		Suggestions: []string{
			"create a pod with at least 2 GPUs",
		},
	}
	msg := err.Error()
	if msg == "" {
		t.Error("error message should not be empty")
	}
}
