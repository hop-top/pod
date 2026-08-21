package computeruse

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	kitdomain "hop.top/kit/go/runtime/domain"
)

// EventSource names this CLI as the origin of every event it emits.
// kit's EventPublisher carries a source alongside the topic; this
// package's narrower Publisher does not, so the adapter supplies it.
const EventSource = "pod"

// KitPublisher adapts a kit EventPublisher onto this package's
// narrower Publisher.
//
// The two interfaces differ by one argument — kit takes
// (topic, source, payload), this package takes (topic, payload) — and
// that gap is the whole reason the viewer lifecycle events were
// implemented but never reached anything: there was nothing to hand
// the driver that satisfied its interface.
//
// A zero KitPublisher is inert, so a pod with no bus configured
// behaves exactly as before.
type KitPublisher struct {
	Publisher kitdomain.EventPublisher
}

// Publish forwards to the wrapped publisher, stamping the source.
func (k KitPublisher) Publish(
	ctx context.Context, topic string, payload any,
) error {
	if k.Publisher == nil {
		return nil
	}
	return k.Publisher.Publish(ctx, topic, EventSource, payload)
}

// FilePublisher appends events to a JSONL file.
//
// kit ships the EventPublisher interface but no transport, so without
// a concrete implementation the seam would be untestable and unusable
// — "wire the publisher" would mean "write your own Kafka client
// first". A file sink is the smallest thing that makes the events
// observable: one JSON object per line, appended, greppable, and
// tailable while a pod runs.
//
// It is deliberately not a bus. Anything that wants Kafka or NATS
// implements kitdomain.EventPublisher and goes through KitPublisher
// instead.
type FilePublisher struct {
	// Path is the JSONL file events are appended to.
	Path string

	mu sync.Mutex
}

// Publish appends one JSON line describing the event.
//
// The file is opened per call in append mode rather than held open:
// a CLI invocation emits a handful of events and exits, and appending
// is what keeps two pod commands running at once from truncating each
// other's log.
func (f *FilePublisher) Publish(
	ctx context.Context, topic, source string, payload any,
) error {
	if f == nil || f.Path == "" {
		return nil
	}
	line, err := json.Marshal(struct {
		Topic   string `json:"topic"`
		Source  string `json:"source"`
		Payload any    `json:"payload,omitempty"`
	}{Topic: topic, Source: source, Payload: payload})
	if err != nil {
		return fmt.Errorf("computer-use: encode event %s: %w",
			topic, err)
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	if dir := filepath.Dir(f.Path); dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf(
				"computer-use: event log dir: %w", err)
		}
	}
	fh, err := os.OpenFile(
		f.Path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600,
	)
	if err != nil {
		return fmt.Errorf("computer-use: open event log: %w", err)
	}
	defer func() { _ = fh.Close() }()

	if _, err := fh.Write(append(line, '\n')); err != nil {
		return fmt.Errorf("computer-use: write event: %w", err)
	}
	return nil
}

var _ kitdomain.EventPublisher = (*FilePublisher)(nil)
var _ Publisher = KitPublisher{}
