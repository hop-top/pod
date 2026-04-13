package launch

import (
	"testing"
)

func TestRegistry_Get_builtin(t *testing.T) {
	r := NewRegistry()

	tc, err := r.Get("claude")
	if err != nil {
		t.Fatalf("Get claude: %v", err)
	}
	if tc.Type != LocalAgent {
		t.Errorf("want LocalAgent, got %s", tc.Type)
	}
	if tc.Binary != "claude" {
		t.Errorf("want binary claude, got %s", tc.Binary)
	}
}

func TestRegistry_Get_unknown(t *testing.T) {
	r := NewRegistry()

	_, err := r.Get("nonexistent")
	if err == nil {
		t.Fatal("expected error for unknown tool")
	}
}

func TestRegistry_List(t *testing.T) {
	r := NewRegistry()
	tools := r.List()

	if len(tools) < 8 {
		t.Errorf("want >= 8 built-in tools, got %d",
			len(tools),
		)
	}

	// Verify sorted order.
	for i := 1; i < len(tools); i++ {
		if tools[i].Name < tools[i-1].Name {
			t.Errorf("tools not sorted: %s before %s",
				tools[i-1].Name, tools[i].Name,
			)
		}
	}
}

func TestRegistry_Register_override(t *testing.T) {
	r := NewRegistry()
	r.Register(ToolConfig{
		Name:   "claude",
		Type:   LocalAgent,
		Binary: "/custom/claude",
	})

	tc, err := r.Get("claude")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if tc.Binary != "/custom/claude" {
		t.Errorf("want /custom/claude, got %s", tc.Binary)
	}
}

func TestToolType_String(t *testing.T) {
	tests := []struct {
		tt   ToolType
		want string
	}{
		{RemoteIDE, "remote-ide"},
		{LocalAgent, "local-agent"},
		{ToolType(99), "unknown"},
	}
	for _, tt := range tests {
		if got := tt.tt.String(); got != tt.want {
			t.Errorf("ToolType(%d).String() = %q, want %q",
				tt.tt, got, tt.want,
			)
		}
	}
}
