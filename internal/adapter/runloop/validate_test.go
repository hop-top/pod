package runloop

import "testing"

func TestValidateOverrides(t *testing.T) {
	cases := []struct {
		name      string
		overrides map[string]any
		wantErr   bool
	}{
		{"nil map", nil, true},
		{"empty map", map[string]any{}, false},
		{"valid blueprint", map[string]any{
			"runloop.blueprint": "bp",
		}, false},
		{"empty blueprint", map[string]any{
			"runloop.blueprint": "",
		}, true},
		{"non-string blueprint", map[string]any{
			"runloop.blueprint": 7,
		}, true},
		{"valid keep_alive", map[string]any{
			"runloop.keep_alive": "30m",
		}, false},
		{"keep_alive at max", map[string]any{
			"runloop.keep_alive": "48h",
		}, false},
		{"keep_alive beyond max", map[string]any{
			"runloop.keep_alive": "48h1s",
		}, true},
		{"zero keep_alive", map[string]any{
			"runloop.keep_alive": "0s",
		}, true},
		{"negative keep_alive", map[string]any{
			"runloop.keep_alive": "-1m",
		}, true},
		{"non-string keep_alive", map[string]any{
			"runloop.keep_alive": 900,
		}, true},
		{"bad duration", map[string]any{
			"runloop.keep_alive": "soon",
		}, true},
		{"valid size", map[string]any{
			"runloop.resource_size": "X_LARGE",
		}, false},
		{"custom size rejected", map[string]any{
			"runloop.resource_size": "CUSTOM_SIZE",
		}, true},
		{"unknown size", map[string]any{
			"runloop.resource_size": "HUGE",
		}, true},
		{"unknown runloop key", map[string]any{
			"runloop.gpu": "A100",
		}, true},
		{"foreign keys ignored", map[string]any{
			"e2b.template": "base",
		}, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateOverrides(tc.overrides)
			if (err != nil) != tc.wantErr {
				t.Errorf(
					"ValidateOverrides(%v) err = %v, "+
						"wantErr = %t",
					tc.overrides, err, tc.wantErr,
				)
			}
		})
	}
}
