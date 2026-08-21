package cli_test

import (
	"encoding/json"
	"strings"
	"testing"

	"hop.top/pod/internal/cli"
)

// These are the black-box half of the lifecycle coverage: no seam is
// installed, so every verb runs against the real display wiring and
// the mock adapter — the pod the whole CLI suite and the conformance
// cassettes are built on. Nothing here may panic, and nothing here may
// turn a working pod verb into a failure.

// createCUPod creates a computer-use pod through the CLI.
func createCUPod(t *testing.T, app *cli.App, name string) {
	t.Helper()
	if _, err := run(t, app,
		"create", name, "--provider", "mock", "--computer-use",
	); err != nil {
		t.Fatalf("create %q: %v", name, err)
	}
}

// The mock connector's SSHConfig() is nil. A computer-use pod on it has
// no transport to forward a view through, so the stack is skipped with
// a note — never a panic, never a failed verb.
func TestComputerUseOnMockDegradesCleanly(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"start", []string{"start", "rig"}, "started"},
		{"stop", []string{"stop", "rig"}, "stopped"},
		{"destroy", []string{"destroy", "rig", "--force"}, "destroyed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := testApp(t)
			createCUPod(t, app, "rig")

			out, err := run(t, app, tt.args...)
			if err != nil {
				t.Fatalf("%s on a mock computer-use pod: %v",
					tt.name, err)
			}
			if !strings.Contains(out, tt.want) {
				t.Errorf("%s lost its own result: %q",
					tt.name, out)
			}
			if !strings.Contains(out, "skipped") {
				t.Errorf("%s did not say why the display was "+
					"skipped: %q", tt.name, out)
			}
		})
	}
}

// The whole lifecycle in sequence, on one pod, without a seam. This is
// the shape the conformance cassettes exercise.
func TestComputerUseLifecycleOnMock(t *testing.T) {
	app := testApp(t)
	createCUPod(t, app, "rig")

	for _, args := range [][]string{
		{"start", "rig"},
		{"start", "rig"},
		{"stop", "rig"},
		{"start", "rig"},
		{"destroy", "rig", "--force"},
	} {
		if _, err := run(t, app, args...); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
}

// --- dry-run plans list the display effect and write nothing --------

// planEffects decodes the effects of a --dry-run plan.
func planEffects(t *testing.T, out string) []struct {
	Kind   string `json:"kind"`
	Target string `json:"target"`
} {
	t.Helper()
	var plan struct {
		Effects []struct {
			Kind   string `json:"kind"`
			Target string `json:"target"`
		} `json:"effects"`
	}
	if err := json.Unmarshal([]byte(out), &plan); err != nil {
		t.Fatalf("preview not JSON: %v\n%s", err, out)
	}
	return plan.Effects
}

func TestDryRunPlansListDisplayEffect(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{"start", []string{"start", "rig", "--dry-run"}},
		{"stop", []string{"stop", "rig", "--dry-run"}},
		{"destroy", []string{"destroy", "rig", "--dry-run"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := testApp(t)
			createCUPod(t, app, "rig")

			args := append(append([]string{}, tt.args...),
				"--format", "json")
			out, err := run(t, app, args...)
			if err != nil {
				t.Fatalf("%s --dry-run: %v", tt.name, err)
			}
			effects := planEffects(t, out)
			if len(effects) != 2 {
				t.Fatalf("effects = %+v, want pod + display",
					effects)
			}
			if effects[1].Target != "display:rig" {
				t.Errorf("display effect target = %q, want display:rig",
					effects[1].Target)
			}

			// A preview writes nothing: the pod is still there,
			// and still the pod it was.
			if _, err := run(t, app, "show", "rig"); err != nil {
				t.Fatalf("dry run mutated the pod: %v", err)
			}
		})
	}
}

// A pod without the capability keeps the single-effect plan the
// existing conformance gates assert on.
func TestDryRunPlansOmitDisplayEffectWithoutCapability(t *testing.T) {
	tests := []struct {
		name string
		args []string
	}{
		{"start", []string{"start", "plain", "--dry-run"}},
		{"stop", []string{"stop", "plain", "--dry-run"}},
		{"destroy", []string{"destroy", "plain", "--dry-run"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := testApp(t)
			if _, err := run(t, app,
				"create", "plain", "--provider", "mock",
			); err != nil {
				t.Fatalf("create: %v", err)
			}

			args := append(append([]string{}, tt.args...),
				"--format", "json")
			out, err := run(t, app, args...)
			if err != nil {
				t.Fatalf("%s --dry-run: %v", tt.name, err)
			}
			effects := planEffects(t, out)
			if len(effects) != 1 {
				t.Fatalf("effects = %+v, want pod only", effects)
			}
			if strings.HasPrefix(effects[0].Target, "display:") {
				t.Errorf("plain pod got a display effect: %+v",
					effects[0])
			}
		})
	}
}
