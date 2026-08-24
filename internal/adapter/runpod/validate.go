package runpod

import (
	"fmt"
	"strings"
	"time"
)

// validClouds are the spec's cloud tier enum, accepted here
// case-insensitively and normalized to upper-case on the wire.
var validClouds = map[string]bool{
	"SECURE":    true,
	"COMMUNITY": true,
}

// ValidateOverrides checks PodSpec.Overrides for the Runpod
// adapter. Returns an error if values have wrong types, are out
// of range, or unknown runpod.* keys exist. A nil map is valid:
// every runpod.* key is optional (though a create still needs a
// GPU type or runpod.cpu_flavor, which Create enforces with the
// full picture in hand).
func ValidateOverrides(
	overrides map[string]any,
) error {
	// Optional: runpod.cloud (SECURE or COMMUNITY tier).
	if v, ok := overrides["runpod.cloud"]; ok {
		s, isStr := v.(string)
		if !isStr || !validClouds[strings.ToUpper(s)] {
			return fmt.Errorf(
				"runpod: runpod.cloud must be \"secure\" or "+
					"\"community\"; got %v", v,
			)
		}
	}

	// Optional: runpod.cpu_flavor (CPU flavor ID from
	// GET /v2/catalog/cpus, e.g. \"cpu3c\"; makes this a CPU
	// pod).
	if v, ok := overrides["runpod.cpu_flavor"]; ok {
		s, isStr := v.(string)
		if !isStr || s == "" {
			return fmt.Errorf(
				"runpod: runpod.cpu_flavor must be a " +
					"non-empty string (CPU flavor ID from " +
					"GET /v2/catalog/cpus)",
			)
		}
	}

	// Optional: runpod.template (Runpod template ID).
	if v, ok := overrides["runpod.template"]; ok {
		s, isStr := v.(string)
		if !isStr || s == "" {
			return fmt.Errorf(
				"runpod: runpod.template must be a " +
					"non-empty string",
			)
		}
	}

	// Optional: runpod.data_center (data center ID, e.g.
	// "EU-RO-1"; see GET /v2/catalog/datacenters).
	if v, ok := overrides["runpod.data_center"]; ok {
		s, isStr := v.(string)
		if !isStr || s == "" {
			return fmt.Errorf(
				"runpod: runpod.data_center must be a " +
					"non-empty string",
			)
		}
	}

	// Optional: runpod.volume_gb (persistent volume disk;
	// upstream enforces a 10 GB floor).
	if _, ok := overrides["runpod.volume_gb"]; ok {
		gb, isInt := overrideInt(
			overrides, "runpod.volume_gb",
		)
		if !isInt || gb < 10 {
			return fmt.Errorf(
				"runpod: runpod.volume_gb must be an "+
					"integer >= 10 (Runpod's floor); got %v",
				overrides["runpod.volume_gb"],
			)
		}
	}

	// Optional: runpod.ports (extra exposed ports,
	// comma-separated "port/protocol" entries).
	if v, ok := overrides["runpod.ports"]; ok {
		s, isStr := v.(string)
		if !isStr {
			return fmt.Errorf(
				"runpod: runpod.ports must be a string " +
					"like \"8888/http,8080/tcp\"",
			)
		}
		for _, p := range strings.Split(s, ",") {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			num, proto, found := strings.Cut(p, "/")
			if !found || num == "" ||
				(proto != "http" && proto != "tcp") {
				return fmt.Errorf(
					"runpod: runpod.ports entry %q must be "+
						"\"<port>/http\" or \"<port>/tcp\"", p,
				)
			}
		}
	}

	// Optional: runpod.ssh_key (path to the private key whose
	// .pub sibling is injected into the pod).
	if v, ok := overrides["runpod.ssh_key"]; ok {
		s, isStr := v.(string)
		if !isStr || s == "" {
			return fmt.Errorf(
				"runpod: runpod.ssh_key must be a " +
					"non-empty path to a private key",
			)
		}
	}

	// Optional: runpod.boot_timeout (duration; how long Create
	// waits for RUNNING — image pulls dominate this).
	if v, ok := overrides["runpod.boot_timeout"]; ok {
		s, isStr := v.(string)
		if !isStr {
			return fmt.Errorf(
				"runpod: runpod.boot_timeout must be a " +
					"string (duration format)",
			)
		}
		d, err := time.ParseDuration(s)
		if err != nil {
			return fmt.Errorf(
				"runpod: runpod.boot_timeout is not a "+
					"valid duration: %w", err,
			)
		}
		if d <= 0 {
			return fmt.Errorf(
				"runpod: runpod.boot_timeout must be "+
					"positive, got %s", d,
			)
		}
	}

	// Reject unknown runpod.* keys.
	known := map[string]bool{
		"runpod.cloud":        true,
		"runpod.cpu_flavor":   true,
		"runpod.template":     true,
		"runpod.data_center":  true,
		"runpod.volume_gb":    true,
		"runpod.ports":        true,
		"runpod.ssh_key":      true,
		"runpod.boot_timeout": true,
	}
	for k := range overrides {
		if strings.HasPrefix(k, "runpod.") && !known[k] {
			return fmt.Errorf(
				"runpod: unknown override key: %s", k,
			)
		}
	}

	return nil
}
