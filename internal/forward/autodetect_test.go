package forward

import (
	"testing"
)

func TestParseListeners(t *testing.T) {
	output := []byte(
		"State  Recv-Q Send-Q  Local Address:Port\n" +
			"LISTEN 0      128     *:8888  *:*\n" +
			"LISTEN 0      128     *:8741  *:*\n" +
			"LISTEN 0      128     *:6006  *:*\n" +
			"LISTEN 0      128     *:7860  *:*\n" +
			"LISTEN 0      128     *:22    *:*\n",
	)
	detected := parseListeners(output)
	if len(detected) != 4 {
		t.Fatalf("detected = %d; want 4", len(detected))
	}

	services := map[string]bool{}
	for _, d := range detected {
		services[d.Service] = true
	}
	for _, want := range []string{
		"vLLM", "Jupyter", "TensorBoard", "Gradio",
	} {
		if !services[want] {
			t.Errorf("missing service %q", want)
		}
	}
}

func TestParseListeners_Empty(t *testing.T) {
	detected := parseListeners(nil)
	if len(detected) != 0 {
		t.Errorf("expected 0; got %d", len(detected))
	}
}

func TestDetectedToMappings(t *testing.T) {
	detected := []DetectedPort{
		{Port: 8888, Service: "Jupyter"},
		{Port: 8741, Service: "vLLM"},
	}
	mappings := detectedToMappings(detected)
	if len(mappings) != 2 {
		t.Fatalf("len = %d; want 2", len(mappings))
	}
	for _, m := range mappings {
		if m.Local != m.Remote {
			t.Errorf("local %d != remote %d", m.Local, m.Remote)
		}
	}
}

func TestFormatDetected(t *testing.T) {
	detected := []DetectedPort{
		{Port: 8888, Service: "Jupyter"},
	}
	got := formatDetected(detected)
	if got != "Jupyter (:8888)" {
		t.Errorf("got %q", got)
	}
}

func TestFormatDetected_None(t *testing.T) {
	got := formatDetected(nil)
	if got != "no known services detected" {
		t.Errorf("got %q", got)
	}
}
