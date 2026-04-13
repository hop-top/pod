package daytona

import (
	"fmt"
	"strings"
)

// ValidateOverrides checks PodSpec.Overrides for the Daytona
// adapter. Returns an error if required keys are missing,
// values have wrong types, or unknown daytona.* keys exist.
func ValidateOverrides(
	overrides map[string]any,
) error {
	if overrides == nil {
		return fmt.Errorf(
			"daytona: overrides map is required",
		)
	}

	// Required: daytona.template.
	tpl, ok := overrides["daytona.template"]
	if !ok {
		return fmt.Errorf(
			"daytona: daytona.template is required",
		)
	}
	s, ok := tpl.(string)
	if !ok || s == "" {
		return fmt.Errorf(
			"daytona: daytona.template must be a " +
				"non-empty string",
		)
	}

	// Optional: daytona.target.
	if v, ok := overrides["daytona.target"]; ok {
		if _, ok := v.(string); !ok {
			return fmt.Errorf(
				"daytona: daytona.target must be a string",
			)
		}
	}

	// Reject unknown daytona.* keys.
	known := map[string]bool{
		"daytona.template": true,
		"daytona.target":   true,
	}
	for k := range overrides {
		if strings.HasPrefix(k, "daytona.") &&
			!known[k] {
			return fmt.Errorf(
				"daytona: unknown override key: %s", k,
			)
		}
	}

	return nil
}
