package forward

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// KnownServices maps default ports to service labels.
var KnownServices = map[int]string{
	8741: "vLLM",
	8888: "Jupyter",
	6006: "TensorBoard",
	7860: "Gradio",
}

// reSS matches `ss -tlnp` output lines with a port number.
// Example: LISTEN  0  128  *:8888  *:*
var reSS = regexp.MustCompile(
	`LISTEN\s+\d+\s+\d+\s+\S+:(\d+)\s`,
)

// parseListeners extracts listening ports from `ss -tlnp`
// output and matches them against KnownServices.
func parseListeners(output []byte) []DetectedPort {
	var detected []DetectedPort
	seen := make(map[int]bool)
	lines := strings.Split(string(output), "\n")

	for _, line := range lines {
		m := reSS.FindStringSubmatch(line)
		if len(m) < 2 {
			continue
		}
		port, err := strconv.Atoi(m[1])
		if err != nil {
			continue
		}
		if seen[port] {
			continue
		}
		svc, ok := KnownServices[port]
		if !ok {
			continue
		}
		seen[port] = true
		detected = append(detected, DetectedPort{
			Port:    port,
			Service: svc,
		})
	}
	return detected
}

// detectedToMappings converts detected ports to 1:1 local
// port mappings (local == remote).
func detectedToMappings(
	detected []DetectedPort,
) []PortMapping {
	mappings := make([]PortMapping, len(detected))
	for i, d := range detected {
		mappings[i] = PortMapping{
			Local:  d.Port,
			Remote: d.Port,
		}
	}
	return mappings
}

// formatDetected returns a human-readable summary.
func formatDetected(detected []DetectedPort) string {
	if len(detected) == 0 {
		return "no known services detected"
	}
	parts := make([]string, len(detected))
	for i, d := range detected {
		parts[i] = fmt.Sprintf(
			"%s (:%d)", d.Service, d.Port,
		)
	}
	return strings.Join(parts, ", ")
}
