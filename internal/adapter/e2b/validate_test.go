package e2b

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
				"e2b.template": "python-3.11",
			},
		},
		{
			name: "valid with timeout",
			overrides: map[string]any{
				"e2b.template": "python-3.11",
				"e2b.timeout":  "5m",
			},
		},
		{
			name: "valid with non-e2b keys",
			overrides: map[string]any{
				"e2b.template": "python-3.11",
				"other.key":    "ignored",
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
				"e2b.template": "",
			},
			wantErr: true,
		},
		{
			name: "wrong type template",
			overrides: map[string]any{
				"e2b.template": 123,
			},
			wantErr: true,
		},
		{
			name: "wrong type timeout",
			overrides: map[string]any{
				"e2b.template": "test",
				"e2b.timeout":  123,
			},
			wantErr: true,
		},
		{
			name: "invalid duration",
			overrides: map[string]any{
				"e2b.template": "test",
				"e2b.timeout":  "not-a-duration",
			},
			wantErr: true,
		},
		{
			name: "unknown e2b key",
			overrides: map[string]any{
				"e2b.template": "test",
				"e2b.unknown":  "val",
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
