package modal

import (
	"strings"
	"testing"
)

func TestValidateOverrides(t *testing.T) {
	cases := []struct {
		name      string
		overrides map[string]any
		wantErr   string // empty = valid
	}{
		{"nil map", nil, ""},
		{"empty map", map[string]any{}, ""},
		{"non-modal keys ignored",
			map[string]any{"docker.gpus": "all"}, ""},
		{"all valid", map[string]any{
			"modal.app":               "x",
			"modal.timeout":           "1h",
			"modal.idle_timeout":      "5m",
			"modal.unencrypted_ports": "6080, 8888",
		}, ""},
		{"empty app",
			map[string]any{"modal.app": ""},
			"modal.app"},
		{"non-string app",
			map[string]any{"modal.app": 7},
			"modal.app"},
		{"non-string timeout",
			map[string]any{"modal.timeout": 30},
			"duration format"},
		{"bad timeout",
			map[string]any{"modal.timeout": "later"},
			"not a valid duration"},
		{"zero timeout",
			map[string]any{"modal.timeout": "0s"},
			"must be positive"},
		{"negative idle",
			map[string]any{"modal.idle_timeout": "-5m"},
			"must be positive"},
		{"non-string ports",
			map[string]any{
				"modal.unencrypted_ports": 6080,
			},
			"comma-separated"},
		{"empty ports",
			map[string]any{
				"modal.unencrypted_ports": " ",
			},
			"must not be empty"},
		{"bad port",
			map[string]any{
				"modal.unencrypted_ports": "80,zero",
			},
			"invalid port"},
		{"port out of range",
			map[string]any{
				"modal.unencrypted_ports": "70000",
			},
			"invalid port"},
		{"unknown modal key",
			map[string]any{"modal.gpu": "T4"},
			"unknown override key"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateOverrides(tc.overrides)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("expected error")
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf(
					"error %q does not contain %q",
					err, tc.wantErr,
				)
			}
		})
	}
}

func TestParsePorts(t *testing.T) {
	got, err := parsePorts(" 6080 ,8888,1")
	if err != nil {
		t.Fatalf("parsePorts: %v", err)
	}
	want := []int{6080, 8888, 1}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("got %v, want %v", got, want)
		}
	}
}
