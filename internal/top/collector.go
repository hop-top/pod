package top

import (
	"context"
	"strings"
	"time"
)

// Executor runs a command on a remote pod. Matches the
// Connector.Exec signature from domain package.
type Executor interface {
	Exec(ctx context.Context, cmd string) (stdout, stderr string, err error)
}

// collectionCmd is the combined command sent via single SSH
// exec. Sections separated by SECTION_SEP markers.
const sectionSep = "---SECTION---"

func collectionCmd() string {
	return strings.Join([]string{
		"nvidia-smi --query-gpu=utilization.gpu," +
			"memory.used,memory.total,temperature.gpu " +
			"--format=csv,noheader 2>/dev/null || " +
			"echo 'nvidia-smi not found'",
		"echo '" + sectionSep + "'",
		"head -1 /proc/stat",
		"echo '" + sectionSep + "'",
		"grep -E 'MemTotal|MemAvailable' /proc/meminfo",
		"echo '" + sectionSep + "'",
		"df -B1 / | tail -1",
		"echo '" + sectionSep + "'",
		"cat /proc/net/dev",
	}, "; ")
}

// Collector gathers metrics from a remote pod via SSH exec.
type Collector struct {
	exec      Executor
	lastRx    int64
	lastTx    int64
	lastNet   time.Time
	prevIdle  float64
	prevTotal float64
	hasPrev   bool
}

// NewCollector creates a metric collector using the given
// executor (typically a Connector from an adapter).
func NewCollector(exec Executor) *Collector {
	return &Collector{exec: exec}
}

// Collect runs the combined metrics command and parses output
// into a MetricSnapshot.
func (c *Collector) Collect(ctx context.Context) (MetricSnapshot, error) {
	stdout, _, err := c.exec.Exec(ctx, collectionCmd())
	if err != nil {
		return MetricSnapshot{}, err
	}

	sections := strings.Split(stdout, sectionSep)
	snap := MetricSnapshot{Timestamp: time.Now()}

	// GPU (section 0)
	if len(sections) > 0 {
		gpus, err := ParseNvidiaSMI(sections[0])
		if err != nil {
			return snap, err
		}
		snap.GPUs = gpus
	}

	// CPU (section 1) — delta between samples
	if len(sections) > 1 {
		idle, total, err := ParseCPU(
			strings.TrimSpace(sections[1]),
		)
		if err != nil {
			return snap, err
		}
		if c.hasPrev {
			dIdle := idle - c.prevIdle
			dTotal := total - c.prevTotal
			if dTotal > 0 {
				snap.CPU = CPUMetric{
					Percent: (1.0 - dIdle/dTotal) * 100.0,
				}
			}
		}
		c.prevIdle = idle
		c.prevTotal = total
		c.hasPrev = true
	}

	// Memory (section 2)
	if len(sections) > 2 {
		mem, err := ParseMemory(sections[2])
		if err != nil {
			return snap, err
		}
		snap.Memory = mem
	}

	// Disk (section 3)
	if len(sections) > 3 {
		disk, err := ParseDisk(strings.TrimSpace(sections[3]))
		if err != nil {
			return snap, err
		}
		snap.Disk = disk
	}

	// Network (section 4)
	if len(sections) > 4 {
		rx, tx, err := ParseNetwork(sections[4])
		if err != nil {
			return snap, err
		}
		now := time.Now()
		if c.lastNet.IsZero() {
			snap.Network = NetworkMetric{Available: false}
		} else {
			dt := now.Sub(c.lastNet).Seconds()
			if dt > 0 {
				snap.Network = NetworkMetric{
					RxBytesPerSec: float64(rx-c.lastRx) / dt,
					TxBytesPerSec: float64(tx-c.lastTx) / dt,
					Available:     true,
				}
			}
		}
		c.lastRx = rx
		c.lastTx = tx
		c.lastNet = now
	}

	return snap, nil
}
