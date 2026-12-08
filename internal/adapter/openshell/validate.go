package openshell

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	poddomain "hop.top/pod/internal/domain"
)

// Validate checks a PodSpec for fields and overrides the OpenShell
// CLI can honor, refusing mismatches before invoking the CLI.
func Validate(spec *poddomain.PodSpec) error {
	if spec == nil {
		return fmt.Errorf("openshell: nil pod spec")
	}
	if spec.GPUs.Type != "" {
		return fmt.Errorf(
			"openshell: GPU type %q cannot be requested: the "+
				"openshell CLI selects GPUs by count only (--gpu N)",
			spec.GPUs.Type,
		)
	}
	if spec.CPU < 0 {
		return fmt.Errorf("openshell: cpu must not be negative: %d", spec.CPU)
	}
	if spec.RAM < 0 {
		return fmt.Errorf("openshell: ram must not be negative: %d", spec.RAM)
	}
	if spec.GPUs.Count < 0 {
		return fmt.Errorf(
			"openshell: gpu count must not be negative: %d",
			spec.GPUs.Count,
		)
	}
	if err := ValidateOverrides(spec.Overrides); err != nil {
		return err
	}
	if strOverride(spec.Overrides, "openshell.template") != "" &&
		hasInlineWorkload(spec) {
		return fmt.Errorf(
			"openshell: openshell.template cannot be combined with " +
				"inline workload fields (image, openshell.from, " +
				"cpu, ram, gpu, env)",
		)
	}
	return nil
}

func hasInlineWorkload(spec *poddomain.PodSpec) bool {
	return spec.Image != "" ||
		strOverride(spec.Overrides, "openshell.from") != "" ||
		spec.CPU > 0 ||
		spec.RAM > 0 ||
		spec.GPUs.Count > 0 ||
		len(spec.EnvVars) > 0
}

// ValidateOverrides validates openshell.* keys in PodSpec.Overrides.
func ValidateOverrides(overrides map[string]any) error {
	if overrides == nil {
		return nil
	}

	keys := make([]string, 0, len(overrides))
	for k := range overrides {
		if strings.HasPrefix(k, "openshell.") {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)

	for _, k := range keys {
		if k == "openshell.workspace" ||
			strings.HasPrefix(k, "openshell.workspace") {
			return fmt.Errorf(
				"openshell: workspace overrides are not supported " +
					"(workspace authority is external to the " +
					"OpenShell adapter)",
			)
		}

		v := overrides[k]
		switch k {
		case "openshell.cedar_policy",
			"openshell.from",
			"openshell.template",
			"openshell.gateway",
			"openshell.gateway_endpoint":
			s, ok := v.(string)
			if !ok || strings.TrimSpace(s) == "" {
				return fmt.Errorf(
					"openshell: %s must be a non-empty string", k,
				)
			}
		case "openshell.providers":
			if _, err := parseProviders(v); err != nil {
				return err
			}
		default:
			return fmt.Errorf("openshell: unknown override key: %s", k)
		}
	}

	return nil
}

// parseProviders normalizes openshell.providers from a string slice,
// []any of strings, or comma-separated string.
func parseProviders(v any) ([]string, error) {
	switch raw := v.(type) {
	case []string:
		if len(raw) == 0 {
			return nil, fmt.Errorf(
				"openshell: openshell.providers must not be empty",
			)
		}
		out := make([]string, 0, len(raw))
		for _, item := range raw {
			trimmed := strings.TrimSpace(item)
			if trimmed == "" {
				return nil, fmt.Errorf(
					"openshell: openshell.providers contains an " +
						"empty entry",
				)
			}
			out = append(out, trimmed)
		}
		return out, nil

	case []any:
		if len(raw) == 0 {
			return nil, fmt.Errorf(
				"openshell: openshell.providers must not be empty",
			)
		}
		out := make([]string, 0, len(raw))
		for _, item := range raw {
			s, ok := item.(string)
			if !ok || strings.TrimSpace(s) == "" {
				return nil, fmt.Errorf(
					"openshell: openshell.providers elements must " +
						"be non-empty strings",
				)
			}
			out = append(out, strings.TrimSpace(s))
		}
		return out, nil

	case string:
		if strings.TrimSpace(raw) == "" {
			return nil, fmt.Errorf(
				"openshell: openshell.providers must not be empty",
			)
		}
		parts := strings.Split(raw, ",")
		out := make([]string, 0, len(parts))
		for _, part := range parts {
			trimmed := strings.TrimSpace(part)
			if trimmed == "" {
				return nil, fmt.Errorf(
					"openshell: openshell.providers contains an " +
						"empty entry",
				)
			}
			out = append(out, trimmed)
		}
		return out, nil

	default:
		return nil, fmt.Errorf(
			"openshell: openshell.providers must be a non-empty " +
				"list of strings or comma-separated string",
		)
	}
}

func strOverride(overrides map[string]any, key string) string {
	s, ok := overrides[key].(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(s)
}

func expandHome(p string) (string, error) {
	if !strings.HasPrefix(p, "~/") {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, p[2:]), nil
}

// prepareCedarPolicy resolves openshell.cedar_policy into a .cedar
// file path suitable for `openshell sandbox create --policy <file>`.
// Existing file paths are validated for the .cedar suffix; inline
// Cedar policy text is materialized into a mode-0600 temporary
// .cedar file removed by the returned cleanup function.
func prepareCedarPolicy(
	overrides map[string]any,
) (string, func(), error) {
	noop := func() {}
	val := strOverride(overrides, "openshell.cedar_policy")
	if val == "" {
		return "", noop, nil
	}

	lowerVal := strings.ToLower(val)
	looksLikePath := !strings.ContainsAny(val, "\n\r;") &&
		(strings.HasSuffix(lowerVal, ".cedar") ||
			strings.HasPrefix(val, "/") ||
			strings.HasPrefix(val, "./") ||
			strings.HasPrefix(val, "../") ||
			strings.HasPrefix(val, "~/"))

	if !strings.ContainsAny(val, "\n\r") {
		expanded, expErr := expandHome(val)
		if expErr != nil && looksLikePath {
			return "", noop, fmt.Errorf(
				"openshell: openshell.cedar_policy file %q: %w",
				val, expErr,
			)
		}
		if expErr == nil {
			fi, statErr := os.Stat(expanded)
			if statErr == nil {
				if fi.IsDir() {
					return "", noop, fmt.Errorf(
						"openshell: openshell.cedar_policy path %q "+
							"is a directory", val,
					)
				}
				if !strings.HasSuffix(
					strings.ToLower(expanded), ".cedar",
				) {
					return "", noop, fmt.Errorf(
						"openshell: openshell.cedar_policy file %q "+
							"must have a .cedar extension", val,
					)
				}
				return expanded, noop, nil
			}
			if looksLikePath {
				if !strings.HasSuffix(
					strings.ToLower(expanded), ".cedar",
				) {
					return "", noop, fmt.Errorf(
						"openshell: openshell.cedar_policy file %q "+
							"must have a .cedar extension", val,
					)
				}
				return "", noop, fmt.Errorf(
					"openshell: openshell.cedar_policy file %q: %w",
					val, statErr,
				)
			}
		}
	}

	f, err := os.CreateTemp("", "pod-openshell-*.cedar")
	if err != nil {
		return "", noop, fmt.Errorf(
			"openshell: create temporary cedar policy file: %w", err,
		)
	}
	name := f.Name()
	if err := os.Chmod(name, 0o600); err != nil {
		_ = f.Close()
		_ = os.Remove(name)
		return "", noop, fmt.Errorf(
			"openshell: chmod temporary cedar policy file: %w", err,
		)
	}
	if _, err := f.WriteString(val); err != nil {
		_ = f.Close()
		_ = os.Remove(name)
		return "", noop, fmt.Errorf(
			"openshell: write temporary cedar policy file: %w", err,
		)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(name)
		return "", noop, fmt.Errorf(
			"openshell: close temporary cedar policy file: %w", err,
		)
	}
	return name, func() { _ = os.Remove(name) }, nil
}
