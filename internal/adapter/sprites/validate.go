package sprites

import (
	"fmt"
	"strings"
)

// ValidateOverrides checks PodSpec.Overrides for the Sprites
// adapter. Returns an error if values have wrong types or
// unknown sprites.* keys exist.
func ValidateOverrides(
	overrides map[string]any,
) error {
	if overrides == nil {
		return nil
	}

	// Optional: sprites.region (placement region).
	if v, ok := overrides["sprites.region"]; ok {
		s, ok := v.(string)
		if !ok || s == "" {
			return fmt.Errorf(
				"sprites: sprites.region must be a " +
					"non-empty string",
			)
		}
	}

	// Reject unknown sprites.* keys.
	known := map[string]bool{
		"sprites.region": true,
	}
	for k := range overrides {
		if strings.HasPrefix(k, "sprites.") && !known[k] {
			return fmt.Errorf(
				"sprites: unknown override key: %s", k,
			)
		}
	}

	return nil
}
