package digitalocean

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
	defaultRegion       = "nyc1"
	defaultImage        = "ubuntu-24-04-x64" // current Ubuntu LTS slug
	defaultSize         = "s-2vcpu-4gb"      // room for a dev VM
	defaultReadyTimeout = 5 * time.Minute
	defaultPollInterval = 3 * time.Second
	probeTimeout        = 20 * time.Second
	cleanupTimeout      = 2 * time.Minute

	// maxDeniedProbes bounds consecutive "Permission denied" ssh
	// answers: cloud-init may still be installing keys for the first
	// attempts, but a persistent denial is a key mismatch.
	maxDeniedProbes = 3
)

// basicSizes are the current Basic (shared CPU) droplet slugs, in
// ascending order. Not every cpu/ram pair exists as a slug, so a
// request picks the smallest entry that covers it.
var basicSizes = []struct {
	slug     string
	cpu, ram int
}{
	{"s-1vcpu-1gb", 1, 1},
	{"s-1vcpu-2gb", 1, 2},
	{"s-2vcpu-2gb", 2, 2},
	{"s-2vcpu-4gb", 2, 4},
	{"s-4vcpu-8gb", 4, 8},
	{"s-8vcpu-16gb", 8, 16},
}

// sizeFor maps a cpu/ram request to a Basic slug. No request gives
// defaultSize; a request beyond the table is a usage error naming
// the override.
func sizeFor(cpu, ram int) (string, error) {
	if cpu <= 0 && ram <= 0 {
		return defaultSize, nil
	}
	for _, s := range basicSizes {
		if s.cpu >= cpu && s.ram >= ram {
			return s.slug, nil
		}
	}
	return "", &output.Error{
		Code: output.CodeUsage,
		Message: fmt.Sprintf(
			"no basic droplet size covers %d vCPU / %d GB RAM", cpu, ram),
		SuggestedFix: "set the `do.size` override to a slug from " +
			"`doctl compute size list`",
		ExitCode: 2,
	}
}

// sshKeys reads do.ssh_keys: []string, []any (decoded YAML/JSON)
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
		Message: "no ssh key configured for the droplet; without one " +
			"DigitalOcean emails a root password and pod cannot reach it",
		SuggestedFix: "register a key (`doctl compute ssh-key import`), " +
			"list ids and fingerprints with `doctl compute ssh-key list`, " +
			"then set the `do.ssh_keys` override to them",
		ExitCode: 2,
	}
}

// readyTimeout resolves the readiness budget.
func readyTimeout(ov map[string]any, def time.Duration) (time.Duration, error) {
	raw := sshconn.Str(ov, "do.ready_timeout")
	if raw == "" {
		return def, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		return 0, &output.Error{
			Code:         output.CodeUsage,
			Message:      fmt.Sprintf("invalid do.ready_timeout %q", raw),
			SuggestedFix: "use a positive Go duration such as `5m` or `90s`",
			ExitCode:     2,
		}
	}
	return d, nil
}

var errNoAddress = errors.New("no address yet")

// waitReady polls until the droplet answers ssh, then returns the
// connector. Each probe is a bounded `ssh true` through the pinned
// connector, so the first successful probe also records the host
// key. Returns early on cancellation, a host-key refusal, a
// persistent key denial or a non-transient doctl failure.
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
							"droplet %s is up but refuses the ssh key: %s", id, last),
						SuggestedFix: "point `do.ssh_key` at the private key " +
							"matching a key in `do.ssh_keys`; the droplet was destroyed",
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
				return nil, fmt.Errorf("droplet %s: wait for ssh cancelled: %w", id, cerr)
			}
			return nil, &output.Error{
				Code: output.CodeGeneric,
				Message: fmt.Sprintf(
					"droplet %s not reachable over ssh within %s: %s", id, budget, last),
				SuggestedFix: "raise `do.ready_timeout`, or check the droplet's " +
					"firewall and console; the droplet was destroyed",
				ExitCode: 1,
			}
		case <-time.After(a.pollInterval):
		}
	}
}

// isGone reports a doctl "no such droplet" answer.
func isGone(stderr string) bool {
	l := strings.ToLower(stderr)
	return strings.Contains(l, "404") ||
		strings.Contains(l, "could not be found") ||
		strings.Contains(l, "not found")
}

// cliError turns a doctl failure into an output.Error carrying the
// provider's message and a suggested fix. op reads like "create
// droplet".
func cliError(op, stderr string, err error) error {
	msg := strings.TrimSpace(stderr)
	if msg == "" {
		msg = err.Error()
	}
	msg = strings.TrimPrefix(msg, "Error: ")
	e := &output.Error{
		Code:     output.CodeGeneric,
		Message:  fmt.Sprintf("doctl %s: %s", op, msg),
		Cause:    err.Error(),
		ExitCode: 1,
	}
	l := strings.ToLower(stderr)
	switch {
	case errors.Is(err, exec.ErrNotFound):
		e.Message = "doctl is not installed or not on PATH"
		e.SuggestedFix = "install doctl " +
			"(https://docs.digitalocean.com/reference/doctl/how-to/install/) " +
			"and run `doctl auth init`"
	case strings.Contains(l, "unable to authenticate"),
		strings.Contains(l, "401"), strings.Contains(l, "unauthorized"):
		e.Code, e.ExitCode = output.CodeUnauthorized, 5
		e.SuggestedFix = "run `doctl auth init` or set DIGITALOCEAN_ACCESS_TOKEN " +
			"to a token with write scope"
	case strings.Contains(l, "429"), strings.Contains(l, "rate limit"),
		strings.Contains(l, "too many requests"):
		e.Code, e.ExitCode = output.CodeRateLimited, 64
		e.SuggestedFix = "wait a minute and retry"
	case strings.Contains(l, "invalid size"), strings.Contains(l, "size is not available"):
		e.Code, e.ExitCode = output.CodeUsage, 2
		e.SuggestedFix = "pick a slug from `doctl compute size list` " +
			"and set the `do.size` override"
	case strings.Contains(l, "invalid image"):
		e.Code, e.ExitCode = output.CodeUsage, 2
		e.SuggestedFix = "pick a slug from `doctl compute image list --public` " +
			"and set the `do.image` override"
	case strings.Contains(l, "invalid region"), strings.Contains(l, "not a valid region"):
		e.Code, e.ExitCode = output.CodeUsage, 2
		e.SuggestedFix = "pick a slug from `doctl compute region list` " +
			"and set the `do.region` override"
	case strings.Contains(l, "ssh key"), strings.Contains(l, "ssh_key"):
		e.Code, e.ExitCode = output.CodeUsage, 2
		e.SuggestedFix = "check `do.ssh_keys` against `doctl compute ssh-key list`"
	case strings.Contains(l, "droplet limit"), strings.Contains(l, "exceed your"):
		e.Code, e.ExitCode = output.CodeConflict, 4
		e.SuggestedFix = "destroy unused droplets or ask DigitalOcean to raise " +
			"the account droplet limit"
	case strings.Contains(l, "404"), strings.Contains(l, "not found"):
		e.Code, e.ExitCode = output.CodeNotFound, 3
		e.SuggestedFix = "list droplets with `doctl compute droplet list`"
	default:
		e.SuggestedFix = "re-run with `doctl -v` for the API exchange"
	}
	return e
}
