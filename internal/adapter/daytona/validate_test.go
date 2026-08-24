package daytona

import "testing"

func TestValidateOverrides(t *testing.T) {
	tests := []struct {
		name      string
		overrides map[string]any
		wantErr   bool
	}{
		{
			name: "valid with snapshot",
			overrides: map[string]any{
				"daytona.snapshot": "ubuntu",
			},
		},
		{
			name: "valid with target",
			overrides: map[string]any{
				"daytona.snapshot": "ubuntu",
				"daytona.target":   "us",
			},
		},
		{
			name: "valid with non-daytona keys",
			overrides: map[string]any{
				"daytona.snapshot": "ubuntu",
				"other.key":        "ignored",
			},
		},
		{
			// Every daytona.* key is optional now: the sandbox
			// CLI falls back to the account default snapshot
			// and target.
			name:      "nil overrides",
			overrides: nil,
		},
		{
			name:      "empty overrides",
			overrides: map[string]any{},
		},
		{
			name: "empty snapshot",
			overrides: map[string]any{
				"daytona.snapshot": "",
			},
			wantErr: true,
		},
		{
			name: "wrong type snapshot",
			overrides: map[string]any{
				"daytona.snapshot": 123,
			},
			wantErr: true,
		},
		{
			name: "wrong type target",
			overrides: map[string]any{
				"daytona.snapshot": "ubuntu",
				"daytona.target":   123,
			},
			wantErr: true,
		},
		{
			name: "unknown daytona key",
			overrides: map[string]any{
				"daytona.snapshot": "ubuntu",
				"daytona.unknown":  "val",
			},
			wantErr: true,
		},
		{
			// daytona.template died with the workspace CLI; a
			// stale config should fail loudly, not silently
			// lose its image selection.
			name: "retired template key",
			overrides: map[string]any{
				"daytona.template": "ubuntu",
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateOverrides(tt.overrides)
			if (err != nil) != tt.wantErr {
				t.Errorf(
					"err=%v, wantErr=%v",
					err, tt.wantErr,
				)
			}
		})
	}
}
