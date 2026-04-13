package top

import "time"

// MetricSnapshot holds all metrics for a single collection.
type MetricSnapshot struct {
	Timestamp time.Time
	GPUs      []GPUMetric
	CPU       CPUMetric
	Memory    MemoryMetric
	Disk      DiskMetric
	Network   NetworkMetric
}

// GPUMetric holds per-GPU utilization data from nvidia-smi.
type GPUMetric struct {
	Index       int
	Utilization float64 // 0-100 percent
	VRAMUsed    float64 // GB
	VRAMTotal   float64 // GB
	Temperature int     // celsius
}

// CPUMetric holds aggregate CPU utilization.
type CPUMetric struct {
	Percent float64 // 0-100
}

// MemoryMetric holds system memory usage.
type MemoryMetric struct {
	UsedGB  float64
	TotalGB float64
}

// DiskMetric holds root filesystem usage.
type DiskMetric struct {
	UsedGB  float64
	TotalGB float64
}

// NetworkMetric holds network throughput rates.
type NetworkMetric struct {
	RxBytesPerSec float64
	TxBytesPerSec float64
	Available     bool // false on first sample (no delta)
}
