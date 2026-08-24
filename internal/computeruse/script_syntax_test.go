package computeruse

import (
	"os/exec"
	"strings"
	"testing"
)

// TestStartScriptsAreValidShell runs every backend's start script
// through `sh -n`.
//
// Substring assertions cannot catch this class of bug: the steps are
// joined with "; " and two of them already end in "&", which produced
// "&;" — a syntax error in dash, and the reason the display stack
// exited 2 on every pod regardless of transport. The only assertion
// that would have caught it is asking a shell to parse the thing.
func TestStartScriptsAreValidShell(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skipf("no sh: %v", err)
	}

	opts := StackOptions{}.resolve()
	stack := Stack{
		Display: opts.Display,
		VNCPort: VNCBasePort + opts.Display,
		WebPort: opts.WebPort,
	}

	for _, b := range backends() {
		t.Run(string(b.name()), func(t *testing.T) {
			script := b.start(opts, stack)
			cmd := exec.Command(sh, "-n")
			cmd.Stdin = strings.NewReader(script)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf(
					"start script is not valid shell: %v\n%s\n\n%s",
					err, out, script)
			}
		})
	}
}

// TestStopScriptIsValidShell covers the teardown side for the same
// reason: a stop script that will not parse leaves the stack running.
func TestStopScriptIsValidShell(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skipf("no sh: %v", err)
	}
	script := stopScript(StackOptions{}.resolve())
	cmd := exec.Command(sh, "-n")
	cmd.Stdin = strings.NewReader(script)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("stop script is not valid shell: %v\n%s\n\n%s",
			err, out, script)
	}
}

// TestHealthScriptIsValidShell covers the probe.
func TestHealthScriptIsValidShell(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skipf("no sh: %v", err)
	}
	cmd := exec.Command(sh, "-n")
	cmd.Stdin = strings.NewReader(healthScript())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("health script is not valid shell: %v\n%s", err, out)
	}
}

// TestScriptsAreSingleLine catches a defect the shell-parse test lets
// through: a raw newline embedded in a script.
//
// Every script here is sent as one `sh -c` argument, and the steps are
// joined with "; " on that assumption. An embedded newline still
// parses — it just silently becomes a line break inside a printf
// format or between two steps, which is how a literal "\n" written as
// an actual newline slipped into the health probe.
func TestScriptsAreSingleLine(t *testing.T) {
	opts := StackOptions{}.resolve()
	stack := Stack{
		Display: opts.Display,
		VNCPort: VNCBasePort + opts.Display,
		WebPort: opts.WebPort,
	}

	scripts := map[string]string{
		"health": healthScript(),
		"stop":   stopScript(opts),
	}
	for _, b := range backends() {
		scripts["start:"+string(b.name())] = b.start(opts, stack)
	}

	for name, script := range scripts {
		if strings.Contains(script, "\n") {
			t.Errorf("%s contains a raw newline:\n%s", name, script)
		}
	}
}
