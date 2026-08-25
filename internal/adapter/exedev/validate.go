package exedev

import (
	"fmt"
	"strings"

	poddomain "hop.top/pod/internal/domain"
)

// validateSpec rejects PodSpec fields exe.dev cannot honor.
// Called before any network work so a bad spec never reaches
// the control plane. ComputerUse is deliberately accepted:
// both the terminal and GUI views ride the direct SSH channel,
// no create-time flag is involved.
func validateSpec(spec poddomain.PodSpec) error {
	if spec.Region != "" {
		return fmt.Errorf(
			"exedev: region is account-level; run " +
				"'ssh exe.dev set-region' and leave region " +
				"unset",
		)
	}
	if spec.GPUs.Count > 0 {
		return fmt.Errorf(
			"exedev: GPUs are not supported (exe.dev has no " +
				"GPU surface)",
		)
	}
	if len(spec.Storage) > 0 {
		return fmt.Errorf(
			"exedev: storage mounts are not supported",
		)
	}
	if spec.VLLMBuild != "" {
		return fmt.Errorf(
			"exedev: vllm builds are not supported",
		)
	}
	return validateOverrides(spec.Overrides)
}

// validateOverrides checks PodSpec.Overrides for the exe.dev
// adapter. Returns an error if values have wrong types, exceed
// upstream limits, or unknown exedev.* keys exist.
func validateOverrides(overrides map[string]any) error {
	if overrides == nil {
		return nil
	}

	// Optional: exedev.setup_script (passed as
	// --setup-script on create; 10KiB upstream limit).
	if v, ok := overrides["exedev.setup_script"]; ok {
		s, ok := v.(string)
		if !ok || s == "" {
			return fmt.Errorf(
				"exedev: exedev.setup_script must be a " +
					"non-empty string",
			)
		}
		if len(s) > 10*1024 {
			return fmt.Errorf(
				"exedev: exedev.setup_script exceeds the "+
					"10KiB upstream limit (%d bytes)", len(s),
			)
		}
	}

	// Optional: exedev.comment (passed as --comment on
	// create; 200-byte upstream limit).
	if v, ok := overrides["exedev.comment"]; ok {
		s, ok := v.(string)
		if !ok || s == "" {
			return fmt.Errorf(
				"exedev: exedev.comment must be a " +
					"non-empty string",
			)
		}
		if len(s) > 200 {
			return fmt.Errorf(
				"exedev: exedev.comment exceeds the "+
					"200-byte upstream limit (%d bytes)", len(s),
			)
		}
	}

	// Reject unknown exedev.* keys.
	known := map[string]bool{
		"exedev.setup_script": true,
		"exedev.comment":      true,
	}
	for k := range overrides {
		if strings.HasPrefix(k, "exedev.") && !known[k] {
			return fmt.Errorf(
				"exedev: unknown override key: %s", k,
			)
		}
	}

	return nil
}
