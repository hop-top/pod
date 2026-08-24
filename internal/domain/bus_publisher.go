package domain

import (
	"context"

	kitbus "hop.top/kit/go/runtime/bus"
	kitdomain "hop.top/kit/go/runtime/domain"
)

// BusPublisher adapts kit/runtime/bus.Bus to the
// kitdomain.EventPublisher interface so the pod domain.Service can
// fan out lifecycle events through kit's bus. The bus then carries
// those events to subscribers — most importantly the
// kit/runtime/policy.Engine wired in internal/cli/policy.go, which
// vetoes mutations on the pre-* topics.
//
// The adapter is a thin wrapper: kit's EventPublisher.Publish takes
// (ctx, topic, source, payload); kitbus.NewEvent assembles the same
// envelope. No envelope enrichment happens here — pod has no notion
// of WorkspaceID or other cross-tool scopes today.
type BusPublisher struct {
	b kitbus.Bus
}

// NewBusPublisher returns an EventPublisher that publishes through b.
// A nil bus produces a no-op publisher (every Publish returns nil),
// which keeps Bootstrap happy in tests that don't care about events.
func NewBusPublisher(b kitbus.Bus) *BusPublisher {
	return &BusPublisher{b: b}
}

// Publish implements kitdomain.EventPublisher.
func (p *BusPublisher) Publish(ctx context.Context, topic, source string, payload any) error {
	if p == nil || p.b == nil {
		return nil
	}
	ev := kitbus.NewEvent(kitbus.Topic(topic), source, payload)
	return p.b.Publish(ctx, ev)
}

// Compile-time check.
var _ kitdomain.EventPublisher = (*BusPublisher)(nil)
