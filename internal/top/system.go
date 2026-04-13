package top

import (
	"fmt"
	"strconv"
	"strings"
)

// ParseCPU parses the first line of /proc/stat into CPU%.
// Format: "cpu  user nice system idle iowait irq softirq ..."
// Returns 0 on first call (needs two samples for delta).
func ParseCPU(line string) (CPUMetric, error) {
	fields := strings.Fields(line)
	if len(fields) < 5 || fields[0] != "cpu" {
		return CPUMetric{}, fmt.Errorf(
			"invalid /proc/stat line: %q", line,
		)
	}

	var total, idle float64
	for i := 1; i < len(fields); i++ {
		v, err := strconv.ParseFloat(fields[i], 64)
		if err != nil {
			return CPUMetric{}, fmt.Errorf(
				"parse field %d: %w", i, err,
			)
		}
		total += v
		if i == 4 { // idle is 4th field (1-indexed: user=1,nice=2,sys=3,idle=4)
			idle = v
		}
	}

	if total == 0 {
		return CPUMetric{}, nil
	}
	return CPUMetric{
		Percent: (1.0 - idle/total) * 100.0,
	}, nil
}

// ParseMemory parses MemTotal and MemAvailable from
// /proc/meminfo grep output. Two lines expected:
//
//	MemTotal:       65536000 kB
//	MemAvailable:   52428800 kB
func ParseMemory(output string) (MemoryMetric, error) {
	var totalKB, availKB float64
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "MemTotal:") {
			v, err := parseKB(line)
			if err != nil {
				return MemoryMetric{}, err
			}
			totalKB = v
		}
		if strings.HasPrefix(line, "MemAvailable:") {
			v, err := parseKB(line)
			if err != nil {
				return MemoryMetric{}, err
			}
			availKB = v
		}
	}
	totalGB := totalKB / 1024.0 / 1024.0
	usedGB := (totalKB - availKB) / 1024.0 / 1024.0
	return MemoryMetric{UsedGB: usedGB, TotalGB: totalGB}, nil
}

func parseKB(line string) (float64, error) {
	// "MemTotal:       65536000 kB"
	parts := strings.Fields(line)
	if len(parts) < 2 {
		return 0, fmt.Errorf("invalid meminfo line: %q", line)
	}
	return strconv.ParseFloat(parts[1], 64)
}

// ParseDisk parses df -B1 output (single line, no header).
// Format: "Filesystem 1B-blocks Used Available Use% Mounted"
func ParseDisk(line string) (DiskMetric, error) {
	fields := strings.Fields(line)
	if len(fields) < 4 {
		return DiskMetric{}, fmt.Errorf(
			"invalid df line: %q", line,
		)
	}
	total, err := strconv.ParseFloat(fields[1], 64)
	if err != nil {
		return DiskMetric{}, fmt.Errorf("total: %w", err)
	}
	used, err := strconv.ParseFloat(fields[2], 64)
	if err != nil {
		return DiskMetric{}, fmt.Errorf("used: %w", err)
	}
	return DiskMetric{
		UsedGB:  used / 1e9,
		TotalGB: total / 1e9,
	}, nil
}

// ParseNetwork parses /proc/net/dev output. Sums rx/tx bytes
// across all non-lo interfaces. Returns raw byte counts (not
// rates). Caller computes rates via delta between samples.
func ParseNetwork(output string) (rxBytes, txBytes int64, err error) {
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if !strings.Contains(line, ":") {
			continue
		}
		parts := strings.SplitN(line, ":", 2)
		iface := strings.TrimSpace(parts[0])
		if iface == "lo" {
			continue
		}
		fields := strings.Fields(parts[1])
		if len(fields) < 10 {
			continue
		}
		rx, _ := strconv.ParseInt(fields[0], 10, 64)
		tx, _ := strconv.ParseInt(fields[8], 10, 64)
		rxBytes += rx
		txBytes += tx
	}
	return rxBytes, txBytes, nil
}
