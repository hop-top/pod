package top

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestRender_WithGPUs(t *testing.T) {
	snap := MetricSnapshot{
		GPUs: []GPUMetric{
			{Index: 0, Utilization: 82, VRAMUsed: 38.2,
				VRAMTotal: 80.0, Temperature: 72},
		},
		CPU:    CPUMetric{Percent: 34},
		Memory: MemoryMetric{UsedGB: 12.4, TotalGB: 64.0},
		Disk:   DiskMetric{UsedGB: 412, TotalGB: 2000},
		Network: NetworkMetric{
			RxBytesPerSec: 2.1e6,
			TxBytesPerSec: 0.4e6,
			Available:     true,
		},
	}

	os.Setenv("NO_COLOR", "1")
	defer os.Unsetenv("NO_COLOR")

	var buf bytes.Buffer
	Render(&buf, snap, "test-pod (1x H100, Mock)", false)
	out := buf.String()

	if !strings.Contains(out, "GPU0") {
		t.Error("missing GPU0 line")
	}
	if !strings.Contains(out, "82%") {
		t.Error("missing GPU utilization")
	}
	if !strings.Contains(out, "CPU") {
		t.Error("missing CPU line")
	}
	if !strings.Contains(out, "DISK") {
		t.Error("missing DISK line")
	}
	if !strings.Contains(out, "NET") {
		t.Error("missing NET line")
	}
	if !strings.Contains(out, "2.1 MB/s") {
		t.Errorf("missing rx rate in: %s", out)
	}
}

func TestRender_NoGPUs(t *testing.T) {
	snap := MetricSnapshot{}

	os.Setenv("NO_COLOR", "1")
	defer os.Unsetenv("NO_COLOR")

	var buf bytes.Buffer
	Render(&buf, snap, "test-pod", false)
	out := buf.String()

	if !strings.Contains(out, "no GPUs detected") {
		t.Error("missing no-GPU fallback message")
	}
}

func TestRender_GPUsOnly(t *testing.T) {
	snap := MetricSnapshot{
		GPUs: []GPUMetric{
			{Index: 0, Utilization: 50, VRAMUsed: 20,
				VRAMTotal: 80, Temperature: 65},
		},
		CPU: CPUMetric{Percent: 90},
	}

	os.Setenv("NO_COLOR", "1")
	defer os.Unsetenv("NO_COLOR")

	var buf bytes.Buffer
	Render(&buf, snap, "test-pod", true)
	out := buf.String()

	if !strings.Contains(out, "GPU0") {
		t.Error("missing GPU0")
	}
	if strings.Contains(out, "CPU") {
		t.Error("CPU should be hidden in gpus-only mode")
	}
}

func TestRender_NetworkNA(t *testing.T) {
	snap := MetricSnapshot{
		Network: NetworkMetric{Available: false},
	}

	os.Setenv("NO_COLOR", "1")
	defer os.Unsetenv("NO_COLOR")

	var buf bytes.Buffer
	Render(&buf, snap, "test", false)
	if !strings.Contains(buf.String(), "N/A") {
		t.Error("expected N/A for unavailable network")
	}
}

func TestRenderBar_Thresholds(t *testing.T) {
	tests := []struct {
		pct  float64
		fill int
	}{
		{0, 0},
		{50, 5},
		{100, 10},
	}
	for _, tt := range tests {
		bar := renderBar(tt.pct, true)
		hashes := strings.Count(bar, "#")
		if hashes != tt.fill {
			t.Errorf("pct=%.0f: %d hashes, want %d",
				tt.pct, hashes, tt.fill)
		}
	}
}
