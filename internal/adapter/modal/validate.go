package modal

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ValidateOverrides checks PodSpec.Overrides for the Modal
// adapter. All modal.* keys are optional; unknown modal.* keys
// and wrong types are rejected. A nil map is valid — a spec
// with no overrides is the common case.
func ValidateOverrides(overrides map[string]any) error {
	if v, ok := overrides["modal.app"]; ok {
		s, ok := v.(string)
		if !ok || s == "" {
			return fmt.Errorf(
				"modal: modal.app must be a " +
					"non-empty string",
			)
		}
	}

	for _, key := range []string{
		"modal.timeout", "modal.idle_timeout",
	} {
		v, ok := overrides[key]
		if !ok {
			continue
		}
		sv, ok := v.(string)
		if !ok {
			return fmt.Errorf(
				"modal: %s must be a string "+
					"(duration format)", key,
			)
		}
		d, err := time.ParseDuration(sv)
		if err != nil {
			return fmt.Errorf(
				"modal: %s is not a valid "+
					"duration: %w", key, err,
			)
		}
		if d <= 0 {
			return fmt.Errorf(
				"modal: %s must be positive; the "+
					"timeout is what makes an orphaned "+
					"sandbox self-terminate", key,
			)
		}
	}

	if v, ok := overrides["modal.unencrypted_ports"]; ok {
		s, ok := v.(string)
		if !ok {
			return fmt.Errorf(
				"modal: modal.unencrypted_ports must " +
					"be a comma-separated string of " +
					"ports, e.g. \"6080,8888\"",
			)
		}
		if _, err := parsePorts(s); err != nil {
			return err
		}
	}

	known := map[string]bool{
		"modal.app":               true,
		"modal.timeout":           true,
		"modal.idle_timeout":      true,
		"modal.unencrypted_ports": true,
	}
	for k := range overrides {
		if strings.HasPrefix(k, "modal.") && !known[k] {
			return fmt.Errorf(
				"modal: unknown override key: %s", k,
			)
		}
	}

	return nil
}

// parsePorts parses the modal.unencrypted_ports override: a
// comma-separated list of container ports, e.g. "6080,8888".
//
// SECURITY: each parsed port is declared to Modal at create
// time and becomes a PUBLIC, UNAUTHENTICATED internet endpoint
// — see CreateParams.UnencryptedPorts. This parser is the only
// path from user input to that list, which is what keeps the
// exposure strictly opt-in.
func parsePorts(s string) ([]int, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, fmt.Errorf(
			"modal: modal.unencrypted_ports must not " +
				"be empty; list container ports like " +
				"\"6080,8888\"",
		)
	}
	parts := strings.Split(s, ",")
	ports := make([]int, 0, len(parts))
	for _, part := range parts {
		p, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || p < 1 || p > 65535 {
			return nil, fmt.Errorf(
				"modal: invalid port %q in "+
					"modal.unencrypted_ports", part,
			)
		}
		ports = append(ports, p)
	}
	return ports, nil
}
