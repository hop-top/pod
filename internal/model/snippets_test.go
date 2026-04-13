package model

import (
	"strings"
	"testing"
)

func TestConnectionSnippets(t *testing.T) {
	inst := ModelInstance{
		ModelID: "test-model",
		Port:    8741,
		APIKey:  "sk-pod-abc123",
	}

	snippets := ConnectionSnippets(inst)
	if len(snippets) != 3 {
		t.Fatalf("len = %d, want 3", len(snippets))
	}

	labels := map[string]bool{
		"curl": false, "python": false,
		"openai-compatible": false,
	}
	for _, s := range snippets {
		if _, ok := labels[s.Label]; !ok {
			t.Errorf("unexpected label: %q", s.Label)
		}
		labels[s.Label] = true
		if !strings.Contains(s.Code, "sk-pod-abc123") {
			t.Errorf("%s snippet missing API key", s.Label)
		}
		if !strings.Contains(s.Code, "8741") {
			t.Errorf("%s snippet missing port", s.Label)
		}
		if !strings.Contains(s.Code, "test-model") {
			t.Errorf("%s snippet missing model ID",
				s.Label)
		}
	}
}
