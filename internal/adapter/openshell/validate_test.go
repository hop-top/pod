package openshell

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	poddomain "hop.top/pod/internal/domain"
)

func TestValidate_GPUAndResourceBounds(t *testing.T) {
	if err := Validate(nil); err == nil {
		t.Fatal("expected error for nil spec")
	}

	err := Validate(&poddomain.PodSpec{
		GPUs: poddomain.GPUSpec{Type: "H100", Count: 1},
	})
	if err == nil {
		t.Fatal("expected error when GPUs.Type is set")
	}
	wantSub := `openshell: GPU type "H100" cannot be requested: the openshell CLI selects GPUs by count only (--gpu N)`
	if !strings.Contains(err.Error(), wantSub) {
		t.Errorf("err = %q, want substring %q", err.Error(), wantSub)
	}

	// Count-only GPU request is valid.
	if err := Validate(&poddomain.PodSpec{
		GPUs: poddomain.GPUSpec{Count: 2},
		CPU:  4,
		RAM:  16,
	}); err != nil {
		t.Fatalf("unexpected error for count-only GPU spec: %v", err)
	}

	negCases := []struct {
		name string
		spec poddomain.PodSpec
	}{
		{"negative cpu", poddomain.PodSpec{CPU: -1}},
		{"negative ram", poddomain.PodSpec{RAM: -4}},
		{"negative gpu count", poddomain.PodSpec{GPUs: poddomain.GPUSpec{Count: -1}}},
	}
	for _, tc := range negCases {
		t.Run(tc.name, func(t *testing.T) {
			if err := Validate(&tc.spec); err == nil {
				t.Errorf("expected error for %s", tc.name)
			}
		})
	}
}

func TestValidate_TemplateConflicts(t *testing.T) {
	conflicts := []struct {
		name string
		spec poddomain.PodSpec
	}{
		{
			name: "with image",
			spec: poddomain.PodSpec{
				Image:     "ubuntu:24.04",
				Overrides: map[string]any{"openshell.template": "py-dev"},
			},
		},
		{
			name: "with openshell.from",
			spec: poddomain.PodSpec{
				Overrides: map[string]any{
					"openshell.template": "py-dev",
					"openshell.from":     "ubuntu:24.04",
				},
			},
		},
		{
			name: "with cpu",
			spec: poddomain.PodSpec{
				CPU:       2,
				Overrides: map[string]any{"openshell.template": "py-dev"},
			},
		},
		{
			name: "with ram",
			spec: poddomain.PodSpec{
				RAM:       4,
				Overrides: map[string]any{"openshell.template": "py-dev"},
			},
		},
		{
			name: "with gpu count",
			spec: poddomain.PodSpec{
				GPUs:      poddomain.GPUSpec{Count: 1},
				Overrides: map[string]any{"openshell.template": "py-dev"},
			},
		},
		{
			name: "with env",
			spec: poddomain.PodSpec{
				EnvVars:   map[string]string{"FOO": "bar"},
				Overrides: map[string]any{"openshell.template": "py-dev"},
			},
		},
	}

	const wantMsg = "openshell: openshell.template cannot be combined with inline workload fields (image, openshell.from, cpu, ram, gpu, env)"
	for _, tc := range conflicts {
		t.Run(tc.name, func(t *testing.T) {
			err := Validate(&tc.spec)
			if err == nil {
				t.Fatalf("expected conflict error for %s", tc.name)
			}
			if err.Error() != wantMsg {
				t.Errorf("err = %q, want %q", err.Error(), wantMsg)
			}
		})
	}

	// Allowed combinations with openshell.template.
	okSpec := &poddomain.PodSpec{
		Name: "sbx-tpl",
		Overrides: map[string]any{
			"openshell.template":         "py-dev",
			"openshell.providers":        []string{"github", "openai"},
			"openshell.cedar_policy":     "permit(principal, action, resource);",
			"openshell.gateway":          "prod-gw",
			"openshell.gateway_endpoint": "https://gw.example.com:8443",
		},
	}
	if err := Validate(okSpec); err != nil {
		t.Fatalf("expected template + policy/providers/gateway to be valid: %v", err)
	}
}

func TestValidateOverrides_WorkspaceAndUnknownKeys(t *testing.T) {
	wsKeys := []string{
		"openshell.workspace",
		"openshell.workspace.path",
		"openshell.workspace_id",
	}
	for _, k := range wsKeys {
		t.Run(k, func(t *testing.T) {
			err := ValidateOverrides(map[string]any{k: "ws-1"})
			if err == nil {
				t.Fatalf("expected workspace override %q to be rejected", k)
			}
			if !strings.Contains(err.Error(), "workspace overrides are not supported") {
				t.Errorf("err = %q, want workspace exclusion message", err.Error())
			}
		})
	}

	err := ValidateOverrides(map[string]any{"openshell.bogus": "val"})
	if err == nil || !strings.Contains(err.Error(), "openshell: unknown override key: openshell.bogus") {
		t.Errorf("err = %v, want unknown override key error", err)
	}

	// Unrelated provider keys are ignored.
	if err := ValidateOverrides(map[string]any{"other.key": 123}); err != nil {
		t.Errorf("unrelated override rejected: %v", err)
	}

	// Empty or non-string scalar overrides are rejected.
	for _, k := range []string{
		"openshell.cedar_policy",
		"openshell.from",
		"openshell.template",
		"openshell.gateway",
		"openshell.gateway_endpoint",
	} {
		if err := ValidateOverrides(map[string]any{k: "   "}); err == nil {
			t.Errorf("%s: expected error for whitespace-only string", k)
		}
		if err := ValidateOverrides(map[string]any{k: 42}); err == nil {
			t.Errorf("%s: expected error for non-string", k)
		}
	}
}

func TestParseProviders(t *testing.T) {
	good := []struct {
		name string
		in   any
		want []string
	}{
		{"string slice", []string{"github", " openai "}, []string{"github", "openai"}},
		{"any slice", []any{"anthropic", " aws "}, []string{"anthropic", "aws"}},
		{"csv", "github, openai , anthropic", []string{"github", "openai", "anthropic"}},
		{"single", "github", []string{"github"}},
	}
	for _, tc := range good {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseProviders(tc.in)
			if err != nil {
				t.Fatalf("parseProviders(%#v): %v", tc.in, err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}

	bad := []struct {
		name string
		in   any
	}{
		{"empty string slice", []string{}},
		{"blank element in string slice", []string{"github", "  "}},
		{"empty any slice", []any{}},
		{"non-string in any slice", []any{"github", 7}},
		{"empty string", "   "},
		{"trailing comma", "github,"},
		{"empty csv segment", "github,,openai"},
		{"wrong type", 123},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseProviders(tc.in); err == nil {
				t.Errorf("parseProviders(%#v): expected error", tc.in)
			}
		})
	}
}

func TestPrepareCedarPolicy(t *testing.T) {
	t.Run("absent", func(t *testing.T) {
		p, cleanup, err := prepareCedarPolicy(nil)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		cleanup()
		if p != "" {
			t.Errorf("path = %q, want empty", p)
		}
	})

	t.Run("existing cedar file", func(t *testing.T) {
		dir := t.TempDir()
		cedar := filepath.Join(dir, "net.cedar")
		if err := os.WriteFile(cedar, []byte("permit(principal, action, resource);"), 0o600); err != nil {
			t.Fatal(err)
		}
		got, cleanup, err := prepareCedarPolicy(map[string]any{
			"openshell.cedar_policy": cedar,
		})
		if err != nil {
			t.Fatalf("prepareCedarPolicy: %v", err)
		}
		if got != cedar {
			t.Errorf("path = %q, want %q", got, cedar)
		}
		cleanup()
		if _, err := os.Stat(cedar); err != nil {
			t.Errorf("cleanup deleted user-owned policy file: %v", err)
		}
	})

	t.Run("home-relative cedar file", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		cedar := filepath.Join(home, "policy.cedar")
		if err := os.WriteFile(cedar, []byte("permit(principal, action, resource);"), 0o600); err != nil {
			t.Fatal(err)
		}
		got, cleanup, err := prepareCedarPolicy(map[string]any{
			"openshell.cedar_policy": "~/policy.cedar",
		})
		if err != nil {
			t.Fatalf("prepareCedarPolicy: %v", err)
		}
		defer cleanup()
		if got != cedar {
			t.Errorf("path = %q, want %q", got, cedar)
		}
	})

	t.Run("existing non-cedar file rejected", func(t *testing.T) {
		dir := t.TempDir()
		yamlFile := filepath.Join(dir, "policy.yaml")
		if err := os.WriteFile(yamlFile, []byte("version: 1\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, _, err := prepareCedarPolicy(map[string]any{
			"openshell.cedar_policy": yamlFile,
		})
		if err == nil || !strings.Contains(err.Error(), "must have a .cedar extension") {
			t.Errorf("err = %v, want .cedar extension error", err)
		}
	})

	t.Run("missing non-cedar path rejected", func(t *testing.T) {
		_, _, err := prepareCedarPolicy(map[string]any{
			"openshell.cedar_policy": "/nonexistent/policy.yaml",
		})
		if err == nil || !strings.Contains(err.Error(), "must have a .cedar extension") {
			t.Errorf("err = %v, want .cedar extension error", err)
		}
	})

	t.Run("missing cedar file rejected", func(t *testing.T) {
		_, _, err := prepareCedarPolicy(map[string]any{
			"openshell.cedar_policy": filepath.Join(t.TempDir(), "missing.cedar"),
		})
		if err == nil {
			t.Fatal("expected error for missing .cedar file")
		}
	})

	t.Run("directory rejected", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "dir.cedar")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		_, _, err := prepareCedarPolicy(map[string]any{
			"openshell.cedar_policy": dir,
		})
		if err == nil || !strings.Contains(err.Error(), "is a directory") {
			t.Errorf("err = %v, want directory error", err)
		}
	})

	t.Run("inline cedar policy temp file and cleanup", func(t *testing.T) {
		inline := "permit(\n  principal,\n  action,\n  resource\n);"
		p, cleanup, err := prepareCedarPolicy(map[string]any{
			"openshell.cedar_policy": inline,
		})
		if err != nil {
			t.Fatalf("prepareCedarPolicy: %v", err)
		}
		if !strings.HasSuffix(p, ".cedar") {
			t.Errorf("temp file %q lacks .cedar suffix", p)
		}
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatalf("stat temp file: %v", err)
		}
		if fi.Mode().Perm() != 0o600 {
			t.Errorf("mode = %o, want 0600", fi.Mode().Perm())
		}
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read temp file: %v", err)
		}
		if string(data) != inline {
			t.Errorf("content = %q, want %q", string(data), inline)
		}
		cleanup()
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("cleanup did not remove temp file: %v", err)
		}
	})
}
