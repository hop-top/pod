package model

import (
	"fmt"
	"log/slog"
	"strings"

	"hop.top/pod/internal/domain"
)

// HardwareError is returned when a pod lacks sufficient GPU
// resources to serve a model.
type HardwareError struct {
	PodGPUs     domain.GPUSpec
	Required    GPURequirement
	Allocated   int // memory pct already in use
	Suggestions []string
}

// GPURequirement describes what a model needs.
type GPURequirement struct {
	MinGPUs int
	MinVRAM int
}

func (e *HardwareError) Error() string {
	var b strings.Builder
	b.WriteString("insufficient GPU resources\n")
	fmt.Fprintf(&b, "  pod has:  %d x %s\n",
		e.PodGPUs.Count, e.PodGPUs.Type)
	fmt.Fprintf(&b, "  required: %d GPU(s), %d GB VRAM each\n",
		e.Required.MinGPUs, e.Required.MinVRAM)
	if e.Allocated > 0 {
		fmt.Fprintf(&b, "  allocated: %d%% memory in use\n",
			e.Allocated)
	}
	for _, s := range e.Suggestions {
		fmt.Fprintf(&b, "  hint: %s\n", s)
	}
	return b.String()
}

// ValidateHardware checks whether a pod can serve a model
// given its template requirements and existing allocations.
func ValidateHardware(
	podGPUs domain.GPUSpec,
	tmpl ModelTemplate,
	existingPct int,
	requestedPct int,
) error {
	if podGPUs.Count < tmpl.MinGPUs {
		return &HardwareError{
			PodGPUs: podGPUs,
			Required: GPURequirement{
				MinGPUs: tmpl.MinGPUs,
				MinVRAM: tmpl.MinVRAM,
			},
			Suggestions: []string{
				fmt.Sprintf(
					"create a pod with at least %d GPUs",
					tmpl.MinGPUs,
				),
			},
		}
	}

	totalPct := existingPct + requestedPct
	if totalPct > 100 {
		return &HardwareError{
			PodGPUs: podGPUs,
			Required: GPURequirement{
				MinGPUs: tmpl.MinGPUs,
				MinVRAM: tmpl.MinVRAM,
			},
			Allocated: existingPct,
			Suggestions: []string{
				fmt.Sprintf(
					"reduce --memory to %d%% or stop a running model",
					100-existingPct,
				),
			},
		}
	}

	// TODO: GPUSpec doesn't carry per-GPU VRAM yet.
	// Once it does, compare tmpl.MinVRAM against actual.
	if tmpl.MinVRAM > 0 {
		slog.Warn(
			"cannot verify VRAM requirement; "+
				"pod VRAM unknown",
			"model_min_vram_gb", tmpl.MinVRAM,
			"gpu_type", podGPUs.Type,
		)
	}

	return nil
}

// AllocatedMemory sums memory percentage across running
// model instances.
func AllocatedMemory(instances []ModelInstance) int {
	total := 0
	for _, inst := range instances {
		if inst.Status == StatusReady || inst.Status == StatusStarting {
			total += inst.MemoryPct
		}
	}
	return total
}
