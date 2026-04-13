package domain

import (
	"context"
	"testing"
)

// stubAdapter is a minimal Adapter for registry tests.
type stubAdapter struct {
	provider PodProvider
}

func (s *stubAdapter) Create(_ context.Context, _ PodSpec) (*Pod, Connector, error) {
	return nil, nil, nil
}
func (s *stubAdapter) Destroy(_ context.Context, _ string, _ DestroyOpts) error {
	return nil
}
func (s *stubAdapter) Start(_ context.Context, _ string) (Connector, error) {
	return nil, nil
}
func (s *stubAdapter) Stop(_ context.Context, _ string) error { return nil }
func (s *stubAdapter) Connect(_ context.Context, _ string) (Connector, error) {
	return nil, nil
}
func (s *stubAdapter) Provider() PodProvider { return s.provider }

func TestRegistry_RegisterAndGet(t *testing.T) {
	r := NewRegistry()
	a := &stubAdapter{provider: ProviderMock}
	r.Register(a)

	got, err := r.Get(ProviderMock)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got != a {
		t.Error("Get returned different adapter")
	}
}

func TestRegistry_GetUnregistered(t *testing.T) {
	r := NewRegistry()
	r.Register(&stubAdapter{provider: ProviderMock})

	_, err := r.Get(ProviderSkyPilot)
	if err == nil {
		t.Fatal("expected error for unregistered provider")
	}
	// Error should mention available providers.
	if got := err.Error(); !contains(got, "mock") {
		t.Errorf("error should list available, got: %s", got)
	}
}

func TestRegistry_DefaultSingle(t *testing.T) {
	r := NewRegistry()
	a := &stubAdapter{provider: ProviderSSH}
	r.Register(a)

	got, err := r.Default()
	if err != nil {
		t.Fatalf("Default: %v", err)
	}
	if got != a {
		t.Error("Default returned wrong adapter")
	}
}

func TestRegistry_DefaultMultiple(t *testing.T) {
	r := NewRegistry()
	r.Register(&stubAdapter{provider: ProviderMock})
	r.Register(&stubAdapter{provider: ProviderSSH})

	_, err := r.Default()
	if err == nil {
		t.Fatal("expected error with multiple adapters")
	}
}

func TestRegistry_DefaultEmpty(t *testing.T) {
	r := NewRegistry()
	_, err := r.Default()
	if err == nil {
		t.Fatal("expected error with no adapters")
	}
}

func TestRegistry_MustGetPanics(t *testing.T) {
	r := NewRegistry()
	defer func() {
		if r := recover(); r == nil {
			t.Error("MustGet should panic for missing provider")
		}
	}()
	r.MustGet(ProviderSkyPilot)
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub ||
		len(s) > 0 && containsStr(s, sub))
}

func containsStr(s, sub string) bool {
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
