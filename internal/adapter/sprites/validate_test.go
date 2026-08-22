package sprites

import (
	"strings"
	"testing"
)

func TestValidateOverrides_NilIsFine(t *testing.T) {
	// Sprites has no required overrides; a spec without any is
	// a valid default-sized sprite.
	if err := ValidateOverrides(nil); err != nil {
		t.Fatalf("ValidateOverrides(nil) = %v", err)
	}
}

func TestValidateOverrides_Region(t *testing.T) {
	ok := map[string]any{"sprites.region": "ord"}
	if err := ValidateOverrides(ok); err != nil {
		t.Fatalf("valid region rejected: %v", err)
	}

	for name, v := range map[string]any{
		"empty":      "",
		"wrong type": 7,
	} {
		t.Run(name, func(t *testing.T) {
			err := ValidateOverrides(
				map[string]any{"sprites.region": v},
			)
			if err == nil {
				t.Fatal("expected error")
			}
			if !strings.Contains(
				err.Error(), "sprites.region",
			) {
				t.Errorf("error %q does not name the key",
					err)
			}
		})
	}
}

func TestValidateOverrides_UnknownKey(t *testing.T) {
	err := ValidateOverrides(
		map[string]any{"sprites.gpu": "A100"},
	)
	if err == nil {
		t.Fatal("expected error for unknown sprites.* key")
	}
	if !strings.Contains(err.Error(), "sprites.gpu") {
		t.Errorf("error %q does not name the key", err)
	}
}

func TestValidateOverrides_ForeignKeysIgnored(t *testing.T) {
	// Other adapters' namespaces pass through untouched.
	err := ValidateOverrides(
		map[string]any{"e2b.template": "base"},
	)
	if err != nil {
		t.Fatalf("foreign key rejected: %v", err)
	}
}
