package cli_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"hop.top/kit/go/console/output"

	"hop.top/pod/internal/cli"
)

// runWrapped executes args through kit's policy-wrapped RunE chain —
// the same middleware Root.Execute installs before dispatch — with a
// non-TTY stdin. This is the production path where the confirm gate
// evaluates; executing cobra directly (runS/run) bypasses it and
// cannot observe confirmation behavior.
func runWrapped(
	t *testing.T, app *cli.App, args ...string,
) (stdout, stderr string, err error) {
	t.Helper()
	app.Root.WrapRunE()
	var out, errb bytes.Buffer
	app.Root.Cmd.SetOut(&out)
	app.Root.Cmd.SetErr(&errb)
	// Non-*os.File stdin: kit resolves the confirm mode as non-TTY
	// (default "no"), so no prompt can rescue the invocation.
	app.Root.Cmd.SetIn(strings.NewReader(""))
	app.Root.Cmd.SetArgs(args)
	execErr := app.Root.Cmd.ExecuteContext(context.Background())
	return out.String(), errb.String(), execErr
}

// --force promises "without confirmation"; on a non-TTY (scripts,
// agents) the wrapped destroy must succeed without any --confirm
// global. Pins the production behavior of `pod destroy <name> --force`.
func TestDestroyForceBypassesConfirmGateNonTTY(t *testing.T) {
	app := testApp(t)
	if _, _, err := runWrapped(t, app,
		"create", "force-pod", "--provider", "mock"); err != nil {
		t.Fatalf("create: %v", err)
	}
	stdout, stderr, err := runWrapped(t, app, "destroy", "force-pod", "--force")
	if err != nil {
		t.Fatalf("destroy --force refused on non-TTY: %v (stderr=%q)",
			err, stderr)
	}
	if !strings.Contains(stdout, "destroyed") {
		t.Fatalf("stdout %q lacks destroyed ack", stdout)
	}
	// Teardown must actually have run: destroy soft-marks the row, so
	// show reports the destroyed status.
	out, _, err := runWrapped(t, app, "show", "force-pod")
	if err != nil {
		t.Fatalf("show after destroy: %v", err)
	}
	if !strings.Contains(out, "destroyed") {
		t.Fatalf("show output %q lacks destroyed status", out)
	}
}

// The bridge must not weaken the default gate: without --force (and
// without --confirm) a non-TTY destroy stays refused UNAUTHORIZED and
// the pod survives.
func TestDestroyWithoutForceStillRefusedNonTTY(t *testing.T) {
	app := testApp(t)
	if _, _, err := runWrapped(t, app,
		"create", "kept-pod", "--provider", "mock"); err != nil {
		t.Fatalf("create: %v", err)
	}
	_, _, err := runWrapped(t, app, "destroy", "kept-pod")
	env := envelope(t, err)
	if env.Code != output.CodeUnauthorized || env.ExitCode != 5 {
		t.Fatalf("envelope = %+v, want UNAUTHORIZED/5", env)
	}
	out, _, showErr := runWrapped(t, app, "show", "kept-pod")
	if showErr != nil {
		t.Fatalf("show after refusal: %v", showErr)
	}
	if strings.Contains(out, "destroyed") {
		t.Fatalf("pod torn down despite refusal: %q", out)
	}
}
