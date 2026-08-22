package daytona

import (
	"fmt"
	"strings"
)

// ValidateOverrides checks PodSpec.Overrides for the Daytona
// adapter. All daytona.* keys are optional — the sandbox CLI
// falls back to the account's default snapshot and target — but
// present keys must be non-empty strings, and unknown daytona.*
// keys (including the retired daytona.template) are rejected.
func ValidateOverrides(
	overrides map[string]any,
) error {
	// Optional: daytona.snapshot.
	if v, ok := overrides["daytona.snapshot"]; ok {
		s, ok := v.(string)
		if !ok || s == "" {
			return fmt.Errorf(
				"daytona: daytona.snapshot must be a " +
					"non-empty string",
			)
		}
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
		"daytona.snapshot": true,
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
