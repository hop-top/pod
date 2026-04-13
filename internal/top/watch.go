package top

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"
)

// Watch runs a continuous refresh loop, collecting and
// rendering metrics at the given interval. Blocks until
// ctx is cancelled.
func Watch(
	ctx context.Context,
	collector *Collector,
	w io.Writer,
	podHeader string,
	interval time.Duration,
	gpusOnly bool,
) error {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		snap, err := collector.Collect(ctx)
		if err != nil {
			return fmt.Errorf("collect: %w", err)
		}

		// Clear screen.
		if f, ok := w.(*os.File); ok && f == os.Stdout {
			fmt.Fprint(w, "\033[2J\033[H")
		}

		header := fmt.Sprintf(
			"%s     [refreshing every %s]",
			podHeader, interval,
		)
		Render(w, snap, header, gpusOnly)

		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}
