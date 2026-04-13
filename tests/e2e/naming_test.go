//go:build e2e

package e2e

import (
	"math/rand/v2"
	"strings"
	"testing"

	"hop.top/pod/internal/naming"
)

func TestE2E_NamingWithDict(t *testing.T) {
	reg := naming.NewDictRegistry(t.TempDir())
	rng := rand.New(rand.NewPCG(42, 0))
	namer := naming.NewNamer(reg, rng)

	// Use a builtin dictionary.
	name, err := namer.Generate(
		"docker", "%name%",
		naming.NameContext{Provider: "mock"},
	)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if name == "" {
		t.Error("expected non-empty name")
	}
	if strings.Contains(name, "%") {
		t.Errorf("unresolved token in name: %q", name)
	}
}

func TestE2E_NamingFormatTokens(t *testing.T) {
	reg := naming.NewDictRegistry(t.TempDir())
	rng := rand.New(rand.NewPCG(99, 0))
	namer := naming.NewNamer(reg, rng)

	tests := []struct {
		name   string
		dict   string
		format string
		ctx    naming.NameContext
		check  func(t *testing.T, result string)
	}{
		{
			name:   "provider-name",
			dict:   "docker",
			format: "%provider%-%name%",
			ctx:    naming.NameContext{Provider: "mock"},
			check: func(t *testing.T, r string) {
				if !strings.HasPrefix(r, "mock-") {
					t.Errorf(
						"expected mock- prefix, got %q",
						r,
					)
				}
			},
		},
		{
			name:   "gpu-tokens",
			dict:   "docker",
			format: "%name%-%gpu%-%ngpu%",
			ctx: naming.NameContext{
				GPU: "A100", NGPUs: 4,
			},
			check: func(t *testing.T, r string) {
				if !strings.Contains(r, "-A100-") {
					t.Errorf("expected -A100-, got %q", r)
				}
				if !strings.HasSuffix(r, "-4") {
					t.Errorf("expected -4 suffix, got %q", r)
				}
			},
		},
		{
			name:   "name-only-default",
			dict:   "docker",
			format: "",
			ctx:    naming.NameContext{},
			check: func(t *testing.T, r string) {
				if r == "" {
					t.Error("expected non-empty name")
				}
			},
		},
		{
			name:   "seq-token",
			dict:   "docker",
			format: "%name%-%seq%",
			ctx:    naming.NameContext{},
			check: func(t *testing.T, r string) {
				parts := strings.Split(r, "-")
				if len(parts) < 2 {
					t.Errorf(
						"expected name-N, got %q", r,
					)
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result, err := namer.Generate(
				tc.dict, tc.format, tc.ctx,
			)
			if err != nil {
				t.Fatalf("Generate: %v", err)
			}
			tc.check(t, result)
		})
	}
}

func TestE2E_NamingDeterministic(t *testing.T) {
	// Same seed produces same name.
	reg := naming.NewDictRegistry(t.TempDir())

	gen := func() string {
		rng := rand.New(rand.NewPCG(123, 0))
		namer := naming.NewNamer(reg, rng)
		name, err := namer.Generate(
			"docker", "%name%",
			naming.NameContext{},
		)
		if err != nil {
			t.Fatalf("Generate: %v", err)
		}
		return name
	}

	a := gen()
	b := gen()
	if a != b {
		t.Errorf("non-deterministic: %q != %q", a, b)
	}
}
