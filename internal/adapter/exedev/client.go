// Package exedev implements the pod adapter for exe.dev
// (https://exe.dev) persistent Linux VMs as a pure-Go client
// against the HTTPS control plane — no vendor SDK.
//
// Contract provenance: the command surface and response shapes
// were probed live 2026-08-24 against a real account
// (Individual plan) and are recorded verbatim in
// docs/plans/2026-08-24-exedev-adapter/design.md ("Verified
// surface"). The control plane is a single endpoint — POST
// https://exe.dev/exec with a Bearer token and the command
// string as the body — answering the same JSON as the SSH
// surface.
//
// The body is parsed server-side as a command line, so the
// builders here reject values containing whitespace or shell
// metacharacters with a clear error instead of quoting or
// escaping them; an unsafe value is never sent.
package exedev

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"

	poddomain "hop.top/pod/internal/domain"
)

// Client abstracts the exe.dev control surface for
// testability: one command line in, raw JSON out. Production
// code provides an HTTP-backed implementation (POST
// https://exe.dev/exec, Bearer auth); tests supply a fake.
type Client interface {
	// Exec runs one control-plane command (e.g. "ls --json")
	// and returns the raw response body.
	Exec(ctx context.Context, cmd string) ([]byte, error)
}

// vmInfo is the subset of exe.dev's VM payload the adapter
// consumes, shared by the `new --json` create response and the
// rows of `ls --json`. Field names verbatim from the live
// probe; `ls` rows carry status but no ssh_port, `new`
// responses carry ssh_port but no status.
type vmInfo struct {
	// VMName is the VM's name — exe.dev's identity primitive
	// (there is no separate VM ID).
	VMName string `json:"vm_name"`

	// Status is the upstream lifecycle string. "running" was
	// the only value observed in the probe; absent from `new`
	// responses.
	Status string `json:"status"`

	// SSHHost is the direct SSH endpoint (<name>.exe.xyz).
	SSHHost string `json:"ssh_host"`

	// SSHPort is the direct SSH port (observed 22). Zero when
	// the payload omits it (`ls` rows).
	SSHPort int `json:"ssh_port"`
}

// newVM provisions a VM from spec via `new ... --json` and
// decodes the create response. Create is synchronous upstream;
// the VM is SSH-reachable shortly after return. Build errors
// (unsafe values) surface before any network call.
func newVM(
	ctx context.Context, c Client, spec poddomain.PodSpec,
) (*vmInfo, error) {
	cmd, err := buildNewCmd(spec)
	if err != nil {
		return nil, err
	}
	out, err := c.Exec(ctx, cmd)
	if err != nil {
		return nil, err
	}
	var info vmInfo
	if err := json.Unmarshal(out, &info); err != nil {
		return nil, fmt.Errorf(
			"exedev: decoding new response: %w", err,
		)
	}
	if info.VMName == "" {
		return nil, fmt.Errorf(
			"exedev: new response missing vm_name: %s", out,
		)
	}
	return &info, nil
}

// listVMs fetches all VMs on the account via `ls --json`.
func listVMs(ctx context.Context, c Client) ([]vmInfo, error) {
	out, err := c.Exec(ctx, "ls --json")
	if err != nil {
		return nil, err
	}
	var payload struct {
		VMs []vmInfo `json:"vms"`
	}
	if err := json.Unmarshal(out, &payload); err != nil {
		return nil, fmt.Errorf(
			"exedev: decoding ls response: %w", err,
		)
	}
	return payload.VMs, nil
}

// removeVM destroys the named VM via `rm <name> --json`. The
// response reports per-name outcomes; anything in failed, or
// name absent from deleted, is an error.
func removeVM(ctx context.Context, c Client, name string) error {
	if err := validateArg("name", name); err != nil {
		return err
	}
	out, err := c.Exec(ctx, "rm "+name+" --json")
	if err != nil {
		return err
	}
	var payload struct {
		Deleted []string `json:"deleted"`
		Failed  []string `json:"failed"`
	}
	if err := json.Unmarshal(out, &payload); err != nil {
		return fmt.Errorf(
			"exedev: decoding rm response: %w", err,
		)
	}
	if len(payload.Failed) > 0 {
		return fmt.Errorf(
			"exedev: rm failed for %s",
			strings.Join(payload.Failed, ", "),
		)
	}
	for _, d := range payload.Deleted {
		if d == name {
			return nil
		}
	}
	return fmt.Errorf(
		"exedev: vm %q not in deleted set %v",
		name, payload.Deleted,
	)
}

// buildNewCmd renders spec as an exe.dev `new` command line.
// Unset fields are omitted so server-side defaults apply
// (cpu 2, memory 8GB, disk 25GB, image boldsoftware/exeuntu,
// auto-generated name). EnvVars are emitted in sorted key
// order for a deterministic command line. Every value passes
// validateArg first — unsafe values error here and are never
// sent.
func buildNewCmd(spec poddomain.PodSpec) (string, error) {
	args := []string{"new"}

	if spec.Name != "" {
		if err := validateArg("name", spec.Name); err != nil {
			return "", err
		}
		args = append(args, "--name", spec.Name)
	}

	switch {
	case spec.CPU < 0:
		return "", fmt.Errorf(
			"exedev: cpu must not be negative, got %d",
			spec.CPU,
		)
	case spec.CPU > 0:
		args = append(args, "--cpu", strconv.Itoa(spec.CPU))
	}

	switch {
	case spec.RAM < 0:
		return "", fmt.Errorf(
			"exedev: ram must not be negative, got %d",
			spec.RAM,
		)
	case spec.RAM > 0:
		args = append(
			args, "--memory", strconv.Itoa(spec.RAM)+"GB",
		)
	}

	switch {
	case spec.Disk < 0:
		return "", fmt.Errorf(
			"exedev: disk must not be negative, got %d",
			spec.Disk,
		)
	case spec.Disk > 0:
		args = append(
			args, "--disk", strconv.Itoa(spec.Disk)+"GB",
		)
	}

	if spec.Image != "" {
		if err := validateArg("image", spec.Image); err != nil {
			return "", err
		}
		args = append(args, "--image", spec.Image)
	}

	keys := make([]string, 0, len(spec.EnvVars))
	for k := range spec.EnvVars {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if err := validateArg("env key", k); err != nil {
			return "", err
		}
		if strings.Contains(k, "=") {
			return "", fmt.Errorf(
				"exedev: env key %q must not contain '='", k,
			)
		}
		v := spec.EnvVars[k]
		if v != "" {
			err := validateArg("env value for "+k, v)
			if err != nil {
				return "", err
			}
		}
		args = append(args, "--env", k+"="+v)
	}

	for _, tag := range spec.Tags {
		if err := validateArg("tag", tag); err != nil {
			return "", err
		}
		args = append(args, "--tag", tag)
	}

	if v, ok := spec.Overrides["exedev.setup_script"]; ok {
		s, sok := v.(string)
		if !sok {
			return "", fmt.Errorf(
				"exedev: exedev.setup_script must be a string",
			)
		}
		err := validateArg("exedev.setup_script", s)
		if err != nil {
			return "", err
		}
		args = append(args, "--setup-script", s)
	}

	if v, ok := spec.Overrides["exedev.comment"]; ok {
		s, sok := v.(string)
		if !sok {
			return "", fmt.Errorf(
				"exedev: exedev.comment must be a string",
			)
		}
		err := validateArg("exedev.comment", s)
		if err != nil {
			return "", err
		}
		args = append(args, "--comment", s)
	}

	args = append(args, "--json")
	return strings.Join(args, " "), nil
}

// validateArg rejects values the exe.dev command line cannot
// carry safely. The HTTPS body is parsed server-side as a
// command line and no quoting convention is documented, so
// anything that could split tokens or reach a shell —
// whitespace, control characters, shell metacharacters — is
// rejected rather than escaped. Empty values are rejected too:
// an empty token would corrupt flag parsing (optional fields
// omit the flag instead).
func validateArg(field, value string) error {
	if value == "" {
		return fmt.Errorf(
			"exedev: %s must not be empty", field,
		)
	}
	const metachars = "`|&;()<>$\\\"'*?[]{}!#~^"
	for _, r := range value {
		if unicode.IsSpace(r) || unicode.IsControl(r) ||
			strings.ContainsRune(metachars, r) {
			return fmt.Errorf(
				"exedev: %s value %q contains %q; whitespace "+
					"and shell metacharacters are not allowed "+
					"(values are sent unquoted on the exe.dev "+
					"command line)",
				field, value, r,
			)
		}
	}
	return nil
}
