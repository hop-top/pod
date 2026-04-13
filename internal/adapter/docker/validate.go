package docker

import (
	"fmt"
	"strings"
)

// knownKeys lists all recognised docker.* override keys.
var knownKeys = map[string]bool{
	"docker.image":   true,
	"docker.gpus":    true,
	"docker.runtime": true,
	"docker.name":    true,
	"docker.volumes": true,
	"docker.ports":   true,
	"docker.env":     true,
}

// ValidateOverrides checks PodSpec.Overrides for the Docker
// adapter. Returns an error if values have wrong types or
// unknown docker.* keys exist.
func ValidateOverrides(
	overrides map[string]any,
) error {
	if overrides == nil {
		return nil
	}

	// Type checks for string keys.
	stringKeys := []string{
		"docker.image",
		"docker.gpus",
		"docker.runtime",
		"docker.name",
	}
	for _, k := range stringKeys {
		if v, ok := overrides[k]; ok {
			if _, ok := v.(string); !ok {
				return fmt.Errorf(
					"docker: %s must be a string", k,
				)
			}
		}
	}

	// Type checks for slice keys.
	sliceKeys := []string{
		"docker.volumes",
		"docker.ports",
		"docker.env",
	}
	for _, k := range sliceKeys {
		v, ok := overrides[k]
		if !ok {
			continue
		}
		if toStringSlice(v) == nil {
			return fmt.Errorf(
				"docker: %s must be a string slice",
				k,
			)
		}
	}

	// Reject unknown docker.* keys.
	for k := range overrides {
		if strings.HasPrefix(k, "docker.") &&
			!knownKeys[k] {
			return fmt.Errorf(
				"docker: unknown override key: %s", k,
			)
		}
	}

	return nil
}
