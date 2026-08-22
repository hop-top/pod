package runloop

import (
	"fmt"
	"strings"
	"time"
)

// validResourceSizes are the preset sizes from the spec's
// ResourceSize enum. CUSTOM_SIZE is deliberately absent: it
// requires the custom_cpu_cores/custom_gb_memory fields the
// adapter does not thread.
var validResourceSizes = map[string]bool{
	"X_SMALL":  true,
	"SMALL":    true,
	"MEDIUM":   true,
	"LARGE":    true,
	"X_LARGE":  true,
	"XX_LARGE": true,
}

// ValidateOverrides checks PodSpec.Overrides for the Runloop
// adapter. Returns an error if values have wrong types, are out
// of range, or unknown runloop.* keys exist.
func ValidateOverrides(
	overrides map[string]any,
) error {
	if overrides == nil {
		return fmt.Errorf(
			"runloop: overrides map is required",
		)
	}

	// Optional: runloop.blueprint (Blueprint name).
	if v, ok := overrides["runloop.blueprint"]; ok {
		s, ok := v.(string)
		if !ok || s == "" {
			return fmt.Errorf(
				"runloop: runloop.blueprint must be a " +
					"non-empty string",
			)
		}
	}

	// Optional: runloop.keep_alive (duration; devbox lifetime,
	// server default 1h, max 48h).
	if v, ok := overrides["runloop.keep_alive"]; ok {
		sv, ok := v.(string)
		if !ok {
			return fmt.Errorf(
				"runloop: runloop.keep_alive must be a " +
					"string (duration format)",
			)
		}
		d, err := time.ParseDuration(sv)
		if err != nil {
			return fmt.Errorf(
				"runloop: runloop.keep_alive is not a "+
					"valid duration: %w", err,
			)
		}
		if d <= 0 || d > maxKeepAlive {
			return fmt.Errorf(
				"runloop: runloop.keep_alive %s out of "+
					"range (0 < d <= 48h)", d,
			)
		}
	}

	// Optional: runloop.resource_size (preset).
	if v, ok := overrides["runloop.resource_size"]; ok {
		s, ok := v.(string)
		if !ok || !validResourceSizes[s] {
			return fmt.Errorf(
				"runloop: runloop.resource_size must be "+
					"one of X_SMALL, SMALL, MEDIUM, LARGE, "+
					"X_LARGE, XX_LARGE; got %v", v,
			)
		}
	}

	// Reject unknown runloop.* keys.
	known := map[string]bool{
		"runloop.blueprint":     true,
		"runloop.keep_alive":    true,
		"runloop.resource_size": true,
	}
	for k := range overrides {
		if strings.HasPrefix(k, "runloop.") && !known[k] {
			return fmt.Errorf(
				"runloop: unknown override key: %s", k,
			)
		}
	}

	return nil
}
