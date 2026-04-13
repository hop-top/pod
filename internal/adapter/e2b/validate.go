package e2b

import (
	"fmt"
	"strings"
	"time"
)

// ValidateOverrides checks PodSpec.Overrides for the E2B
// adapter. Returns an error if required keys are missing,
// values have wrong types, or unknown e2b.* keys exist.
func ValidateOverrides(
	overrides map[string]any,
) error {
	if overrides == nil {
		return fmt.Errorf(
			"e2b: overrides map is required",
		)
	}

	// Required: e2b.template.
	tpl, ok := overrides["e2b.template"]
	if !ok {
		return fmt.Errorf(
			"e2b: e2b.template is required",
		)
	}
	s, ok := tpl.(string)
	if !ok || s == "" {
		return fmt.Errorf(
			"e2b: e2b.template must be a " +
				"non-empty string",
		)
	}

	// Optional: e2b.timeout.
	if v, ok := overrides["e2b.timeout"]; ok {
		sv, ok := v.(string)
		if !ok {
			return fmt.Errorf(
				"e2b: e2b.timeout must be a string " +
					"(duration format)",
			)
		}
		if _, err := time.ParseDuration(sv); err != nil {
			return fmt.Errorf(
				"e2b: e2b.timeout is not a valid "+
					"duration: %w", err,
			)
		}
	}

	// Reject unknown e2b.* keys.
	known := map[string]bool{
		"e2b.template": true,
		"e2b.timeout":  true,
	}
	for k := range overrides {
		if strings.HasPrefix(k, "e2b.") && !known[k] {
			return fmt.Errorf(
				"e2b: unknown override key: %s", k,
			)
		}
	}

	return nil
}
