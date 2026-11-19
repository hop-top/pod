package hetzner

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"hop.top/kit/go/console/output"

	"hop.top/pod/internal/adapter/sshconn"
)

const (
	defaultLocation     = "fsn1"
	defaultImage        = "ubuntu-24.04" // current Ubuntu LTS
	defaultType         = "cx23"         // 2 vCPU / 4 GB, room for a dev VM
	defaultReadyTimeout = 5 * time.Minute
	defaultPollInterval = 3 * time.Second
	probeTimeout        = 20 * time.Second
	cleanupTimeout      = 2 * time.Minute

	// maxDeniedProbes bounds consecutive "Permission denied" ssh
	// answers: cloud-init may still be installing keys for the first
	// attempts, but a persistent denial is a key mismatch.
	maxDeniedProbes = 3
)

// serverTypes are the current cost-optimized shared-vCPU types
// (x86, EU locations), in ascending order. A request picks the
// smallest entry that covers it.
var serverTypes = []struct {
	name     string
	cpu, ram int
}{
	{"cx23", 2, 4},
	{"cx33", 4, 8},
	{"cx43", 8, 16},
	{"cx53", 16, 32},
}

// typeFor maps a cpu/ram request to a server type. No request
// gives defaultType; a request beyond the table is a usage error
// naming the override.
func typeFor(cpu, ram int) (string, error) {
	if cpu <= 0 && ram <= 0 {
		return defaultType, nil
	}
	for _, s := range serverTypes {
		if s.cpu >= cpu && s.ram >= ram {
			return s.name, nil
		}
	}
	return "", &output.Error{
		Code: output.CodeUsage,
		Message: fmt.Sprintf(
			"no shared server type covers %d vCPU / %d GB RAM", cpu, ram),
		SuggestedFix: "set the `hetzner.type` override to a type from " +
			"`hcloud server-type list`",
		ExitCode: 2,
	}
}

// sshKeys reads hetzner.ssh_keys: []string, []any (decoded YAML/JSON)
// or a comma-separated string. Blank entries are dropped.
func sshKeys(v any) []string {
	var raw []string
	switch t := v.(type) {
	case []string:
		raw = t
	case []any:
		for _, e := range t {
			if s, ok := e.(string); ok {
				raw = append(raw, s)
			}
		}
	case string:
		raw = strings.Split(t, ",")
	}
	var out []string
	for _, k := range raw {
		if k = strings.TrimSpace(k); k != "" {
			out = append(out, k)
		}
	}
	return out
}

func errNoSSHKeys() error {
	return &output.Error{
		Code: output.CodeUsage,
		Message: "no ssh key configured for the server; without one " +
			"Hetzner emails a root password and pod cannot reach it",
		SuggestedFix: "upload a key (`hcloud ssh-key create --name <n> " +
			"--public-key-from-file <path>`), list names with " +
			"`hcloud ssh-key list`, then set the `hetzner.ssh_keys` " +
			"override to them",
		ExitCode: 2,
	}
}

// readyTimeout resolves the readiness budget.
func readyTimeout(ov map[string]any, def time.Duration) (time.Duration, error) {
	raw := sshconn.Str(ov, "hetzner.ready_timeout")
	if raw == "" {
		return def, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0, &output.Error{
			Code:         output.CodeUsage,
			Message:      fmt.Sprintf("invalid hetzner.ready_timeout %q", raw),
			SuggestedFix: "use a positive Go duration such as `5m` or `90s`",
			ExitCode:     2,
		}
	}
	return d, nil
}

var errNoAddress = errors.New("no address yet")

// waitReady polls until the server answers ssh, then returns the
// connector. Each probe is a bounded `ssh true` through the pinned
// connector, so the first successful probe also records the host
// key. Returns early on cancellation, a host-key refusal, a
// persistent key denial or a non-transient hcloud failure.
func (a *Adapter) waitReady(
	ctx context.Context, id string, ov map[string]any, budget time.Duration,
) (*sshconn.Connector, error) {
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()

	var last string
	denied := 0
	for {
		conn, err := a.connect(ctx, id, ov)
		switch {
		case err == nil:
			pctx, pcancel := context.WithTimeout(ctx, probeTimeout)
			_, stderr, perr := conn.Exec(pctx, "true")
			pcancel()
			if perr == nil {
				return conn, nil
			}
			perr = sshconn.WrapHostKeyError(*conn.SSHConfig(), stderr, perr)
			var hk *sshconn.HostKeyError
			if errors.As(perr, &hk) {
				return nil, perr
			}
			last = strings.TrimSpace(stderr)
			if last == "" {
				last = perr.Error()
			}
			if strings.Contains(stderr, "Permission denied") {
				if denied++; denied >= maxDeniedProbes {
					return nil, &output.Error{
						Code: output.CodeUnauthorized,
						Message: fmt.Sprintf(
							"server %s is up but refuses the ssh key: %s", id, last),
						SuggestedFix: "point `hetzner.ssh_key` at the private key " +
							"matching a key in `hetzner.ssh_keys`; the server was destroyed",
						ExitCode: 5,
					}
				}
			} else {
				denied = 0
			}
		case errors.Is(err, errNoAddress):
			last = err.Error()
		default:
			return nil, err
		}

		select {
		case <-ctx.Done():
			if cerr := context.Cause(ctx); errors.Is(cerr, context.Canceled) {
				return nil, fmt.Errorf("server %s: wait for ssh cancelled: %w", id, cerr)
			}
			return nil, &output.Error{
				Code: output.CodeGeneric,
				Message: fmt.Sprintf(
					"server %s not reachable over ssh within %s: %s", id, budget, last),
				SuggestedFix: "raise `hetzner.ready_timeout`, or check the server's " +
					"firewall and console; the server was destroyed",
				ExitCode: 1,
			}
		case <-time.After(a.pollInterval):
		}
	}
}

// isGone reports an hcloud "no such server" answer.
func isGone(stderr string) bool {
	l := strings.ToLower(stderr)
	return strings.Contains(l, "not found") ||
		strings.Contains(l, "not_found") ||
		strings.Contains(l, "404")
}

// cliError turns an hcloud failure into an output.Error carrying
// the provider's message and a suggested fix. op reads like
// "create server".
func cliError(op, stderr string, err error) error {
	msg := strings.TrimSpace(stderr)
	if msg == "" {
		msg = err.Error()
	}
	msg = strings.TrimPrefix(msg, "Error: ")
	e := &output.Error{
		Code:     output.CodeGeneric,
		Message:  fmt.Sprintf("hcloud %s: %s", op, msg),
		Cause:    err.Error(),
		ExitCode: 1,
	}
	l := strings.ToLower(stderr)
	switch {
	case errors.Is(err, exec.ErrNotFound):
		e.Message = "hcloud is not installed or not on PATH"
		e.SuggestedFix = "install hcloud (https://github.com/hetznercloud/cli) " +
			"and run `hcloud context create <name>`"
	case strings.Contains(l, "unauthorized"), strings.Contains(l, "401"),
		strings.Contains(l, "no active context"), strings.Contains(l, "invalid token"):
		e.Code, e.ExitCode = output.CodeUnauthorized, 5
		e.SuggestedFix = "run `hcloud context create <name>` or set HCLOUD_TOKEN " +
			"to a read/write project token"
	case strings.Contains(l, "rate_limit"), strings.Contains(l, "rate limit"),
		strings.Contains(l, "429"):
		e.Code, e.ExitCode = output.CodeRateLimited, 64
		e.SuggestedFix = "wait a minute and retry"
	case strings.Contains(l, "ssh key"), strings.Contains(l, "ssh_key"):
		e.Code, e.ExitCode = output.CodeUsage, 2
		e.SuggestedFix = "check `hetzner.ssh_keys` against `hcloud ssh-key list`"
	case strings.Contains(l, "server type"), strings.Contains(l, "server_type"):
		e.Code, e.ExitCode = output.CodeUsage, 2
		e.SuggestedFix = "pick a type from `hcloud server-type list` (deprecated " +
			"or location-unavailable types are refused) and set `hetzner.type`"
	case strings.Contains(l, "image"):
		e.Code, e.ExitCode = output.CodeUsage, 2
		e.SuggestedFix = "pick a name from `hcloud image list --type system` " +
			"and set `hetzner.image`"
	case strings.Contains(l, "location"):
		e.Code, e.ExitCode = output.CodeUsage, 2
		e.SuggestedFix = "pick a name from `hcloud location list` " +
			"and set `hetzner.location`"
	case strings.Contains(l, "limit"), strings.Contains(l, "uniqueness_error"):
		e.Code, e.ExitCode = output.CodeConflict, 4
		e.SuggestedFix = "delete unused servers, pick another name, or ask " +
			"Hetzner to raise the project limit (resource limit or name already taken)"
	case isGone(stderr):
		e.Code, e.ExitCode = output.CodeNotFound, 3
		e.SuggestedFix = "list servers with `hcloud server list`"
	default:
		e.SuggestedFix = "re-run with `hcloud --debug` for the API exchange"
	}
	return e
}
