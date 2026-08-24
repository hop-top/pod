package computeruse

import (
	"context"
	"fmt"
	"reflect"
	"time"
)

// Bus topics for computer-use, matching docs/api/events.md.
const (
	// TopicStarted fires when the display stack comes up on a
	// computer-use pod, or a terminal view attaches.
	TopicStarted = "pod.computer-use.started"
	// TopicStopped fires when the stack goes down with the pod, or
	// on idle teardown.
	TopicStopped = "pod.computer-use.stopped"
)

// StartedEvent is the `data` payload of pod.computer-use.started.
// LocalPort is GUI-only and stays zero — and omitted on the wire —
// for terminal views.
type StartedEvent struct {
	Mode      Mode   `json:"mode"`
	SessionID string `json:"session_id"`
	LocalPort int    `json:"local_port,omitempty"`
}

// StoppedEvent is the `data` payload of pod.computer-use.stopped.
type StoppedEvent struct {
	Mode            Mode       `json:"mode"`
	SessionID       string     `json:"session_id"`
	Reason          StopReason `json:"reason"`
	DurationSeconds int        `json:"duration_seconds"`
}

// Publisher is the narrow slice of an event bus this package needs.
// kit's domain.EventPublisher satisfies it.
//
// A nil Publisher is a supported state, not an error: cmd/pod wires a
// nil publisher into domain.Bootstrap today, so events are inert until
// a bus is attached. Route every publish through Publish so that stays
// a no-op instead of a nil dereference.
type Publisher interface {
	Publish(ctx context.Context, topic string, payload any) error
}

// Publish emits payload on topic, tolerating a nil publisher.
//
// Emitting an event is never the point of the operation that emits it:
// a stack that came up has come up whether or not anyone was listening.
// So a publish failure is returned for the caller to log, never to
// unwind the work that triggered it.
func Publish(
	ctx context.Context,
	pub Publisher,
	topic string,
	payload any,
) error {
	if isNilPublisher(pub) {
		return nil
	}
	if err := pub.Publish(ctx, topic, payload); err != nil {
		return fmt.Errorf("publish %s: %w", topic, err)
	}
	return nil
}

// isNilPublisher reports whether pub carries no publisher to call.
//
// A bare nil is the easy case. The one that bites is a typed nil — a
// (*bus.Publisher)(nil) stored in the interface — which is not == nil
// and so sails past the obvious check into a nil dereference inside
// the implementation. cmd/pod hands domain.Bootstrap a nil publisher
// today, and the value that reaches here is whatever the wiring
// forwards, so both shapes have to be absorbed here rather than
// assumed away.
func isNilPublisher(pub Publisher) bool {
	if pub == nil {
		return true
	}
	switch v := reflect.ValueOf(pub); v.Kind() {
	case reflect.Ptr, reflect.Interface, reflect.Map,
		reflect.Slice, reflect.Func, reflect.Chan:
		return v.IsNil()
	default:
		return false
	}
}

// StartedPayload builds the started payload for a session.
func StartedPayload(s Session) StartedEvent {
	ev := StartedEvent{Mode: s.Mode, SessionID: s.ID}
	if s.Mode == ModeGUI {
		ev.LocalPort = s.LocalPort
	}
	return ev
}

// StoppedPayload builds the stopped payload for a session torn down at
// stoppedAt for the given reason. Duration never goes negative — a
// clock that moved backwards reports zero, not a nonsense figure.
func StoppedPayload(
	s Session, reason StopReason, stoppedAt time.Time,
) StoppedEvent {
	secs := int(stoppedAt.Sub(s.StartedAt).Seconds())
	if secs < 0 {
		secs = 0
	}
	return StoppedEvent{
		Mode:            s.Mode,
		SessionID:       s.ID,
		Reason:          reason,
		DurationSeconds: secs,
	}
}
