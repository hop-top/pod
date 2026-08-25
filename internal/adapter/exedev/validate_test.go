package exedev

import (
	"strings"
	"testing"

	poddomain "hop.top/pod/internal/domain"
)

func TestValidateSpec(t *testing.T) {
	cases := []struct {
		name string
		spec poddomain.PodSpec
		// wantIn empty = spec accepted; otherwise the error
		// must contain it.
		wantIn string
	}{
		{"zero spec", poddomain.PodSpec{}, ""},
		{"computer use accepted", poddomain.PodSpec{
			ComputerUse: true,
		}, ""},
		{"valid overrides", poddomain.PodSpec{
			Overrides: map[string]any{
				"exedev.comment": "ci",
			},
		}, ""},
		{"region rejected", poddomain.PodSpec{
			Region: "us-east",
		}, "ssh exe.dev set-region"},
		{"gpus rejected", poddomain.PodSpec{
			GPUs: poddomain.GPUSpec{Type: "A100", Count: 1},
		}, "GPUs are not supported"},
		{"storage rejected", poddomain.PodSpec{
			Storage: []poddomain.MountSpec{
				{Source: "vol", Target: "/data"},
			},
		}, "storage mounts are not supported"},
		{"vllm build rejected", poddomain.PodSpec{
			VLLMBuild: "llama-3",
		}, "vllm builds are not supported"},
		{"bad overrides rejected", poddomain.PodSpec{
			Overrides: map[string]any{
				"exedev.gpu": "A100",
			},
		}, "unknown override key"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateSpec(tc.spec)
			if tc.wantIn == "" {
				if err != nil {
					t.Fatalf("validateSpec() error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("expected error")
			}
			if !strings.Contains(err.Error(), tc.wantIn) {
				t.Errorf(
					"error %q does not contain %q",
					err, tc.wantIn,
				)
			}
		})
	}
}

func TestValidateSpec_RegionErrorTellsTheFix(t *testing.T) {
	// The rejection must explain that region is account-level
	// and how to set it, not just refuse.
	err := validateSpec(poddomain.PodSpec{Region: "fra"})
	if err == nil {
		t.Fatal("expected error")
	}
	for _, want := range []string{
		"region is account-level",
		"ssh exe.dev set-region",
		"leave region unset",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf(
				"error %q does not contain %q", err, want,
			)
		}
	}
}

func TestValidateOverrides(t *testing.T) {
	cases := []struct {
		name      string
		overrides map[string]any
		wantErr   bool
	}{
		{"nil map", nil, false},
		{"empty map", map[string]any{}, false},
		{"valid setup script", map[string]any{
			"exedev.setup_script": "https://x/s.sh",
		}, false},
		{"setup script at 10KiB", map[string]any{
			"exedev.setup_script": strings.Repeat(
				"a", 10*1024,
			),
		}, false},
		{"setup script beyond 10KiB", map[string]any{
			"exedev.setup_script": strings.Repeat(
				"a", 10*1024+1,
			),
		}, true},
		{"empty setup script", map[string]any{
			"exedev.setup_script": "",
		}, true},
		{"non-string setup script", map[string]any{
			"exedev.setup_script": 7,
		}, true},
		{"valid comment", map[string]any{
			"exedev.comment": "ci-runner",
		}, false},
		{"comment at 200 bytes", map[string]any{
			"exedev.comment": strings.Repeat("c", 200),
		}, false},
		{"comment beyond 200 bytes", map[string]any{
			"exedev.comment": strings.Repeat("c", 201),
		}, true},
		{"empty comment", map[string]any{
			"exedev.comment": "",
		}, true},
		{"non-string comment", map[string]any{
			"exedev.comment": true,
		}, true},
		{"unknown exedev key", map[string]any{
			"exedev.gpu": "A100",
		}, true},
		{"foreign keys ignored", map[string]any{
			"e2b.template": "base",
		}, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateOverrides(tc.overrides)
			if (err != nil) != tc.wantErr {
				t.Errorf(
					"validateOverrides() err = %v, "+
						"wantErr = %t",
					err, tc.wantErr,
				)
			}
		})
	}
}

func TestValidateOverrides_UnknownKeyNamed(t *testing.T) {
	err := validateOverrides(
		map[string]any{"exedev.gpu": "A100"},
	)
	if err == nil {
		t.Fatal("expected error for unknown exedev.* key")
	}
	if !strings.Contains(err.Error(), "exedev.gpu") {
		t.Errorf("error %q does not name the key", err)
	}
}
