package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"

	"hop.top/kit/go/runtime/bus"
	"hop.top/kit/go/runtime/policy"
	"hop.top/kit/go/runtime/policy/withcel"

	"hop.top/pod/internal/config"
)

// policyEng is the process-wide policy.Engine, initialised on first
// invocation of initPolicyEngine. Nil until kit/runtime/policy has
// been wired (or wiring failed — tests bypass the bootstrap by
// passing a nil bus to BootstrapPolicy).
//
// pod attaches a single in-memory kit/runtime/bus to the
// domain.Service in main, so the engine subscribes once per process.
// Engine compiled CEL is stateless w.r.t. events — safe to reuse.
var (
	policyEng  *policy.Engine
	policyOnce sync.Once
	policyErr  error
)

// initPolicyEngine loads the policy YAML, builds a CEL-backed engine,
// and returns it. Idempotent: subsequent calls return the previously-
// constructed engine (or the captured boot error). Misconfig fails
// loud — main surfaces the error before any CLI command runs.
//
// Resolution order for the YAML source:
//
//  1. $POD_POLICY_FILE if set (lets tests / CI override).
//  2. $XDG_CONFIG_HOME/pod/policies.yaml (config.PoliciesPath()),
//     seeded from the bundled default on first boot when missing.
//
// The user file is only auto-seeded when absent or empty so adopter-
// authored rules are never clobbered.
func initPolicyEngine() (*policy.Engine, error) {
	policyOnce.Do(func() {
		cfg, err := loadPolicyConfig()
		if err != nil {
			policyErr = err
			return
		}
		eng, err := withcel.New(cfg, policy.WithPrincipalResolver(podPrincipalResolver))
		if err != nil {
			policyErr = fmt.Errorf("policy: build engine: %w", err)
			return
		}
		policyEng = eng
	})
	return policyEng, policyErr
}

// WirePolicyToBus subscribes the policy engine to b's veto-able
// topics and returns a cancel func. Safe to call once per bus
// instance — pod runs a single bus per process so a typical
// process unsubscribes only at shutdown.
//
// Returns a no-op cancel and nil error when b is nil (test-only
// bypass) or the engine never built.
func WirePolicyToBus(b bus.Bus) (func(), error) {
	eng, err := initPolicyEngine()
	if err != nil {
		return nil, err
	}
	if eng == nil || b == nil {
		return func() {}, nil
	}
	return policy.Wire(b, eng), nil
}

// loadPolicyConfig resolves the policy YAML source and returns the
// parsed Config. An empty bundled fallback (no policies) is never
// produced — when the user file is missing or empty we seed it with
// the bundled default and load that.
func loadPolicyConfig() (*policy.Config, error) {
	if path := os.Getenv("POD_POLICY_FILE"); path != "" {
		cfg, err := policy.LoadConfig(path)
		if err != nil {
			return nil, fmt.Errorf("policy: load %s: %w", path, err)
		}
		return cfg, nil
	}

	path, err := config.EnsureDefaultPoliciesFile()
	if err != nil {
		// Couldn't write the user file (permissions, FS error). Fall
		// back to parsing the embedded default so policy enforcement
		// still applies — adopters notice when they try to edit and
		// the file isn't there.
		cfg, perr := policy.ParseConfig(config.DefaultPoliciesYAML())
		if perr != nil {
			return nil, fmt.Errorf("policy: parse bundled default after seed failure %v: %w", err, perr)
		}
		return cfg, nil
	}
	cfg, err := policy.LoadConfig(path)
	if err != nil {
		return nil, fmt.Errorf("policy: load %s: %w", path, err)
	}
	return cfg, nil
}

// podPrincipalResolver wraps kit's DefaultPrincipalResolver. The
// default resolver checks ContextPrincipalKey on ctx, then
// KIT_POLICY_ROLE env var, then $USER. CI workflows set
// KIT_POLICY_ROLE=cibot to opt into the cibot role; aps profile
// integration is a deliberate follow-up since kit cannot import aps
// (layering). podPrincipalResolver exists as the seam where aps
// resolution lands when the wsm/aps integration is wired through.
func podPrincipalResolver(ctx context.Context) policy.Principal {
	return policy.DefaultPrincipalResolver(ctx)
}

// resetPolicyForTest clears the bootstrap state so tests in the
// internal-package can re-run initPolicyEngine in a single process.
func resetPolicyForTest() {
	policyEng = nil
	policyErr = nil
	policyOnce = sync.Once{}
}

// ResetPolicyForTest is the cross-package equivalent for cli_test
// helpers. Test-only — production callers must not depend on
// per-process engine reset.
func ResetPolicyForTest() { resetPolicyForTest() }

// PolicyDeniedExitCode is the conventional exit code emitted when a
// policy denies an operation. Mirrors kit conventions: 4 = conflict /
// policy-conflict (HTTP 409 equivalent). main consults exitCodeFor.
const PolicyDeniedExitCode = 4

// ExitCodeFor maps an error to a CLI exit code. Policy denials get a
// distinct code (4) so CI workflows can distinguish them from
// validation errors (1/64), missing entities (3), or auth failures (5).
//
// The kit cli machinery still renders the error message; this
// function only chooses the numeric exit code. main consumes the
// returned int to feed os.Exit so a deny-vetoed pod create exits 4
// without leaking adapter detail.
func ExitCodeFor(err error) int {
	if err == nil {
		return 0
	}
	var pde *policy.PolicyDeniedError
	if errors.As(err, &pde) {
		return PolicyDeniedExitCode
	}
	return 1
}
