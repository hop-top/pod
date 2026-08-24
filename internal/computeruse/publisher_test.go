package computeruse

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestKitPublisherAdaptsTheNarrowerShape pins the adapter: kit's
// EventPublisher takes (topic, source, payload); this package's takes
// (topic, payload). Without the adapter the events had nowhere to go,
// which is why they were implemented and inert.
func TestKitPublisherAdaptsTheNarrowerShape(t *testing.T) {
	var gotTopic, gotSource string
	pub := KitPublisher{
		Publisher: publisherFunc(func(
			_ context.Context, topic, source string, _ any,
		) error {
			gotTopic, gotSource = topic, source
			return nil
		}),
	}

	if err := pub.Publish(
		context.Background(), TopicStarted, "payload",
	); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if gotTopic != TopicStarted {
		t.Errorf("topic = %q; want %q", gotTopic, TopicStarted)
	}
	if gotSource != EventSource {
		t.Errorf("source = %q; want %q", gotSource, EventSource)
	}
}

// TestKitPublisherWithNoInnerIsInert keeps the nil case working: a
// pod with no bus configured must still start.
func TestKitPublisherWithNoInnerIsInert(t *testing.T) {
	pub := KitPublisher{}
	if err := pub.Publish(
		context.Background(), TopicStarted, "payload",
	); err != nil {
		t.Errorf("Publish with no inner publisher: %v", err)
	}
}

// TestFilePublisherAppendsOneJSONLinePerEvent pins the local sink.
// Without a concrete publisher the seam would be untestable and
// unusable: kit ships the interface, not a transport.
func TestFilePublisherAppendsOneJSONLinePerEvent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	pub := &FilePublisher{Path: path}

	for _, topic := range []string{TopicStarted, TopicStopped} {
		if err := pub.Publish(
			context.Background(), topic, EventSource,
			map[string]string{"pod": "rig"},
		); err != nil {
			t.Fatalf("Publish %s: %v", topic, err)
		}
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 2 {
		t.Fatalf("lines = %d; want 2:\n%s", len(lines), raw)
	}
	for i, want := range []string{TopicStarted, TopicStopped} {
		var ev struct {
			Topic   string `json:"topic"`
			Source  string `json:"source"`
			Payload any    `json:"payload"`
		}
		if err := json.Unmarshal([]byte(lines[i]), &ev); err != nil {
			t.Fatalf("line %d is not JSON: %v", i, err)
		}
		if ev.Topic != want {
			t.Errorf("topic = %q; want %q", ev.Topic, want)
		}
		if ev.Source != EventSource {
			t.Errorf("source = %q; want %q", ev.Source, EventSource)
		}
	}
}

// TestFilePublisherIsAppendOnly keeps an existing log intact: a
// second process must not truncate the first one's events.
func TestFilePublisherIsAppendOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	first := &FilePublisher{Path: path}
	second := &FilePublisher{Path: path}

	_ = first.Publish(context.Background(), TopicStarted, EventSource, nil)
	_ = second.Publish(context.Background(), TopicStopped, EventSource, nil)

	raw, _ := os.ReadFile(path)
	if n := len(strings.Split(strings.TrimSpace(string(raw)), "\n")); n != 2 {
		t.Errorf("lines = %d; want 2 — the log was truncated:\n%s",
			n, raw)
	}
}

type publisherFunc func(context.Context, string, string, any) error

func (f publisherFunc) Publish(
	ctx context.Context, topic, source string, payload any,
) error {
	return f(ctx, topic, source, payload)
}
