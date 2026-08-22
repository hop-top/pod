package runpod

import (
	"strings"
	"testing"
)

func TestValidateOverrides(t *testing.T) {
	cases := []struct {
		name      string
		overrides map[string]any
		wantErr   string // empty means valid
	}{
		{"nil map is valid", nil, ""},
		{"empty map is valid", map[string]any{}, ""},
		{"non-runpod keys ignored",
			map[string]any{"e2b.template": "x"}, ""},
		{"full valid set", map[string]any{
			"runpod.cloud":        "community",
			"runpod.cpu_flavor":   "cpu3c",
			"runpod.template":     "tpl123",
			"runpod.data_center":  "EU-RO-1",
			"runpod.volume_gb":    20,
			"runpod.ports":        "8888/http, 8080/tcp",
			"runpod.ssh_key":      "/keys/k",
			"runpod.boot_timeout": "15m",
		}, ""},
		{"cloud case-insensitive",
			map[string]any{"runpod.cloud": "SECURE"}, ""},
		{"cloud invalid",
			map[string]any{"runpod.cloud": "hybrid"},
			"runpod.cloud"},
		{"cloud wrong type",
			map[string]any{"runpod.cloud": 7},
			"runpod.cloud"},
		{"cpu_flavor empty",
			map[string]any{"runpod.cpu_flavor": ""},
			"runpod.cpu_flavor"},
		{"template empty",
			map[string]any{"runpod.template": ""},
			"runpod.template"},
		{"data_center wrong type",
			map[string]any{"runpod.data_center": 1},
			"runpod.data_center"},
		{"volume_gb float from yaml",
			map[string]any{"runpod.volume_gb": 20.0}, ""},
		{"volume_gb below floor",
			map[string]any{"runpod.volume_gb": 5},
			">= 10"},
		{"volume_gb wrong type",
			map[string]any{"runpod.volume_gb": "20"},
			"runpod.volume_gb"},
		{"ports bad proto",
			map[string]any{"runpod.ports": "53/udp"},
			"runpod.ports"},
		{"ports missing proto",
			map[string]any{"runpod.ports": "8888"},
			"runpod.ports"},
		{"ports wrong type",
			map[string]any{"runpod.ports": 8888},
			"runpod.ports"},
		{"ssh_key empty",
			map[string]any{"runpod.ssh_key": ""},
			"runpod.ssh_key"},
		{"boot_timeout invalid",
			map[string]any{"runpod.boot_timeout": "soon"},
			"runpod.boot_timeout"},
		{"boot_timeout negative",
			map[string]any{"runpod.boot_timeout": "-5m"},
			"positive"},
		{"boot_timeout wrong type",
			map[string]any{"runpod.boot_timeout": 300},
			"runpod.boot_timeout"},
		{"unknown runpod key",
			map[string]any{"runpod.gpu_type": "A40"},
			"unknown override key"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateOverrides(tc.overrides)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("ValidateOverrides: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(
				err.Error(), tc.wantErr,
			) {
				t.Fatalf("err = %v, want %q", err, tc.wantErr)
			}
		})
	}
}
