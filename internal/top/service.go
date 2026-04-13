package top

import (
	"context"
	"io"
	"time"
)

// TopService provides resource monitoring operations.
type TopService interface {
	Snapshot(ctx context.Context) (MetricSnapshot, error)
	WatchLoop(ctx context.Context, w io.Writer, interval time.Duration, gpusOnly bool) error
}

// Service implements TopService using a Collector.
type Service struct {
	collector *Collector
	podHeader string
}

// NewService creates a top service for the given pod.
func NewService(exec Executor, podHeader string) *Service {
	return &Service{
		collector: NewCollector(exec),
		podHeader: podHeader,
	}
}

// Snapshot collects a single metric snapshot.
func (s *Service) Snapshot(
	ctx context.Context,
) (MetricSnapshot, error) {
	return s.collector.Collect(ctx)
}

// WatchLoop runs the continuous refresh loop.
func (s *Service) WatchLoop(
	ctx context.Context,
	w io.Writer,
	interval time.Duration,
	gpusOnly bool,
) error {
	return Watch(ctx, s.collector, w, s.podHeader, interval, gpusOnly)
}
