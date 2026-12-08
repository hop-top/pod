//go:build drift

// Package drift asserts that the subcommands the shelling adapters
// depend on still exist in the installed provider CLIs.
//
// # WHY THIS EXISTS, AND WHY IT IS NOT CASSETTES
//
// The daytona adapter broke completely when upstream rebuilt its CLI
// around `sandbox` and deleted the `workspace` noun every adapter call
// site used. The unit suite stayed green throughout, because it drives
// a fake runner that records argv as strings and never executes it.
//
// Recorded cassettes do not fix that. Measured directly against xrr
// v0.1.0-alpha.4: a cassette recorded when `workspace create` existed
// replays exit=0 with the recorded stdout even after the live CLI
// rejects that exact command. Replay fidelity to a recording is not
// fidelity to reality, so a cassette suite would have gone green
// through the same breakage.
//
// What actually catches it is asking the installed binary whether the
// subcommand still exists. That needs no cassette, no credentials, and
// no provisioning -- only the CLI on PATH. Tagged `drift` and skipped
// when the binary is absent, so it never runs in a normal build.
//
// Run with: go test -tags=drift ./tests/drift/
package drift

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// probe reports whether a subcommand exists in a CLI.
//
// The shape is deliberately per-CLI rather than a shared helper: the
// two installed CLIs disagree about how to answer. Measured against
// daytona v0.205.1: `daytona <live-verb> --help` exits 0 and prints
// the verb's usage, while `daytona <bogus> --help` exits 1 with
// `unknown command "<bogus>" for "daytona"`. But `docker bogusverb
// --help` exits 0 -- docker prints top-level usage and succeeds, so
// --help cannot distinguish anything there. Docker needs the bare
// verb, which exits 1. A generic helper picking one convention would
// silently pass for the other CLI.
type probe struct {
	// bin is the CLI binary name.
	bin string
	// args builds the argv that asks "does this subcommand exist".
	args func(sub string) []string
	// subs are the subcommands the adapter calls.
	subs []string
}

// helpProbe asks with `<sub> --help`. Correct for daytona.
func helpProbe(bin string, subs ...string) probe {
	return probe{
		bin:  bin,
		args: func(sub string) []string { return []string{sub, "--help"} },
		subs: subs,
	}
}

// bareProbe asks with the bare `<sub>`. Correct for docker, whose
// --help exits 0 for unknown verbs.
func bareProbe(bin string, subs ...string) probe {
	return probe{
		bin:  bin,
		args: func(sub string) []string { return []string{sub} },
		subs: subs,
	}
}

// unknownCommand reports whether output looks like a CLI rejecting a
// subcommand it does not have, as opposed to failing for an unrelated
// reason (not logged in, no daemon, bad credentials). Exit status
// alone is not enough: `docker rm` with no argument also exits 1.
func unknownCommand(out string) bool {
	l := strings.ToLower(out)
	return strings.Contains(l, "unknown command") ||
		strings.Contains(l, "unknown shorthand") ||
		strings.Contains(l, "is not a docker command") ||
		strings.Contains(l, "no such command")
}

// TestSkyLaunchFlagsStillExist covers flag-level drift, which the
// verb probe above cannot see: sky 0.13.0 still HAS `launch`, but it
// dropped `--disk` (now --disk-size) and deprecated --cloud (now
// --infra) — both found live, both invisible to argv-recording unit
// tests. --dryrun makes argparse run without provisioning anything,
// and with no cloud configured the command still fails PAST option
// parsing, so "No such option" cleanly identifies a dead flag.
// Deprecation warnings fail too: they are the early signal the
// --cloud drift gave and the adapter ignored.
func TestSkyLaunchFlagsStillExist(t *testing.T) {
	if _, err := exec.LookPath("sky"); err != nil {
		t.Skip("sky not in PATH")
	}
	// Every flag buildLaunchArgs can emit, with representative values.
	flags := [][]string{
		{"--yes"},
		{"--cluster", "drift-probe"},
		{"--infra", "aws"},
		{"--gpus", "T4:1"},
		{"--image-id", "ami-x"},
		{"--cpus", "1"},
		{"--memory", "1"},
		{"--disk-size", "10"},
		{"--env", "A=b"},
	}
	for _, f := range flags {
		ctx, cancel := context.WithTimeout(
			context.Background(), 60*time.Second,
		)
		argv := append([]string{"launch", "--dryrun"}, f...)
		argv = append(argv, "/dev/null")
		out, _ := exec.CommandContext(ctx, "sky", argv...).CombinedOutput()
		cancel()
		l := strings.ToLower(string(out))
		if strings.Contains(l, "no such option") {
			t.Errorf("sky launch no longer accepts %v:\n%s", f, firstLine(string(out)))
		}
		if strings.Contains(l, "deprecated") {
			t.Errorf("sky launch deprecates %v — migrate before removal:\n%s", f, firstLine(string(out)))
		}
	}
}

// TestGcloudArgvStillParses runs every argv shape the gcloud adapter
// emits and fails on parse-level rejection. gcloud parses before it
// authenticates (measured: a bogus flag errors "unrecognized
// arguments" while the full create argv reaches the auth error), so
// this needs no credentials: an auth failure means the argv parsed.
//
// gcloud's rejections have their own shapes -- "Invalid choice:" for
// a dead verb, "unrecognized arguments" for a dead flag -- so this
// probe has its own matcher rather than reusing unknownCommand.
func TestGcloudArgvStillParses(t *testing.T) {
	if _, err := exec.LookPath("gcloud"); err != nil {
		t.Skip("gcloud not in PATH")
	}
	// Every argv shape the adapter emits, representative values.
	argvs := [][]string{
		{"compute", "instances", "create", "drift-probe",
			"--zone", "us-central1-a", "--machine-type", "e2-small",
			"--image", "projects/x/global/images/img-1", "--quiet",
			"--boot-disk-size", "50GB", "--project", "proj-x"},
		{"compute", "instances", "delete", "drift-probe", "--quiet"},
		{"compute", "instances", "start", "drift-probe", "--quiet"},
		{"compute", "instances", "stop", "drift-probe", "--quiet"},
	}
	for _, argv := range argvs {
		ctx, cancel := context.WithTimeout(
			context.Background(), 60*time.Second,
		)
		out, _ := exec.CommandContext(ctx, "gcloud", argv...).CombinedOutput()
		cancel()
		l := strings.ToLower(string(out))
		if strings.Contains(l, "invalid choice") ||
			strings.Contains(l, "unrecognized arguments") {
			t.Errorf("gcloud no longer parses %v:\n%s",
				argv, firstLine(string(out)))
		}
	}
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func TestAdapterSubcommandsStillExist(t *testing.T) {
	probes := []probe{
		// Verbs from internal/adapter/daytona/{adapter,connector}.go.
		// The adapter targets the sandbox-centric CLI: create,
		// delete, start, stop (adapter.go) and exec (connector.go).
		// The former `workspace cp` and `workspace forward` call
		// sites have no successors in that CLI, so the connector
		// refuses them and nothing probes for them here.
		helpProbe("daytona", "create", "delete", "start", "stop", "exec"),

		// Verbs from internal/adapter/docker/{adapter,connector}.go.
		bareProbe("docker", "run", "rm", "start", "stop", "exec", "cp", "info"),

		// Verbs from internal/adapter/skypilot/adapter.go.
		helpProbe("sky", "launch", "down", "start", "stop"),
	}

	for _, p := range probes {
		t.Run(p.bin, func(t *testing.T) {
			if _, err := exec.LookPath(p.bin); err != nil {
				t.Skipf("%s not in PATH", p.bin)
			}
			for _, sub := range p.subs {
				ctx, cancel := context.WithTimeout(
					context.Background(), 15*time.Second,
				)
				out, _ := exec.CommandContext(
					ctx, p.bin, p.args(sub)...,
				).CombinedOutput()
				cancel()

				if unknownCommand(string(out)) {
					t.Errorf(
						"%s: adapter calls %q but the installed CLI "+
							"does not have it:\n%s",
						p.bin, sub, strings.TrimSpace(string(out)),
					)
				}
			}
		})
	}
}

// TestOpenShellSubcommandsStillExist probes every two-word
// subcommand internal/adapter/openshell invokes against an
// installed openshell binary.
func TestOpenShellSubcommandsStillExist(t *testing.T) {
	if _, err := exec.LookPath("openshell"); err != nil {
		t.Skip("openshell not in PATH")
	}
	subcommands := [][]string{
		{"sandbox", "create", "--help"},
		{"sandbox", "delete", "--help"},
		{"sandbox", "start", "--help"},
		{"sandbox", "stop", "--help"},
		{"sandbox", "exec", "--help"},
		{"sandbox", "upload", "--help"},
		{"sandbox", "download", "--help"},
		{"sandbox", "ssh-config", "--help"},
		{"forward", "service", "--help"},
	}
	for _, argv := range subcommands {
		ctx, cancel := context.WithTimeout(
			context.Background(), 15*time.Second,
		)
		out, err := exec.CommandContext(
			ctx, "openshell", argv...,
		).CombinedOutput()
		cancel()
		l := strings.ToLower(string(out))
		if err != nil || unknownCommand(string(out)) ||
			strings.Contains(l, "unrecognized subcommand") {
			t.Errorf(
				"openshell %v failed (%v):\n%s",
				argv, err, strings.TrimSpace(string(out)),
			)
		}
	}
}
