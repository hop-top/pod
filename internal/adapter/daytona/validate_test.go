package daytona

import "testing"

func TestValidateOverrides(t *testing.T) {
	tests := []struct {
		name      string
		overrides map[string]any
		wantErr   bool
	}{
		{
			name: "valid minimal",
			overrides: map[string]any{
				"daytona.template": "ubuntu",
			},
		},
		{
			name: "valid with target",
			overrides: map[string]any{
				"daytona.template": "ubuntu",
				"daytona.target":   "us-east",
			},
		},
		{
			name: "valid with non-daytona keys",
			overrides: map[string]any{
				"daytona.template": "ubuntu",
				"other.key":        "ignored",
			},
		},
		{
			name:      "nil overrides",
			overrides: nil,
			wantErr:   true,
		},
		{
			name:      "missing template",
			overrides: map[string]any{},
			wantErr:   true,
		},
		{
			name: "empty template",
			overrides: map[string]any{
				"daytona.template": "",
			},
			wantErr: true,
		},
		{
			name: "wrong type template",
			overrides: map[string]any{
				"daytona.template": 123,
			},
			wantErr: true,
		},
		{
			name: "wrong type target",
			overrides: map[string]any{
				"daytona.template": "ubuntu",
				"daytona.target":   123,
			},
			wantErr: true,
		},
		{
			name: "unknown daytona key",
			overrides: map[string]any{
				"daytona.template": "ubuntu",
				"daytona.unknown":  "val",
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
