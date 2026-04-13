package top

import (
	"fmt"
	"strconv"
	"strings"
)

// ParseNvidiaSMI parses nvidia-smi CSV output (noheader) into
// GPUMetric slices. Expected format per line:
//
//	<util%>, <mem_used MiB>, <mem_total MiB>, <temp C>
//
// Returns nil slice (not error) if input is empty or contains
// "not found" (nvidia-smi absent).
func ParseNvidiaSMI(output string) ([]GPUMetric, error) {
	output = strings.TrimSpace(output)
	if output == "" || strings.Contains(output, "not found") {
		return nil, nil
	}

	var gpus []GPUMetric
	for i, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, ",", 4)
		if len(parts) != 4 {
			return nil, fmt.Errorf(
				"gpu %d: expected 4 fields, got %d", i, len(parts),
			)
		}

		util, err := parsePercent(parts[0])
		if err != nil {
			return nil, fmt.Errorf("gpu %d util: %w", i, err)
		}
		usedMiB, err := parseMiB(parts[1])
		if err != nil {
			return nil, fmt.Errorf("gpu %d mem_used: %w", i, err)
		}
		totalMiB, err := parseMiB(parts[2])
		if err != nil {
			return nil, fmt.Errorf("gpu %d mem_total: %w", i, err)
		}
		temp, err := parseInt(parts[3])
		if err != nil {
			return nil, fmt.Errorf("gpu %d temp: %w", i, err)
		}

		gpus = append(gpus, GPUMetric{
			Index:       i,
			Utilization: util,
			VRAMUsed:    float64(usedMiB) / 1024.0,
			VRAMTotal:   float64(totalMiB) / 1024.0,
			Temperature: temp,
		})
	}
	return gpus, nil
}

func parsePercent(s string) (float64, error) {
	s = strings.TrimSpace(s)
	s = strings.TrimSuffix(s, " %")
	s = strings.TrimSuffix(s, "%")
	return strconv.ParseFloat(strings.TrimSpace(s), 64)
}

func parseMiB(s string) (int, error) {
	s = strings.TrimSpace(s)
	s = strings.TrimSuffix(s, " MiB")
	s = strings.TrimSuffix(s, "MiB")
	return strconv.Atoi(strings.TrimSpace(s))
}

func parseInt(s string) (int, error) {
	return strconv.Atoi(strings.TrimSpace(s))
}
