package sync

import "time"

// Options controls push/pull behaviour.
type Options struct {
	// Excludes lists rsync --exclude patterns.
	Excludes []string

	// DryRun prints what would be transferred without
	// actually transferring.
	DryRun bool

	// Delete removes remote files not present locally.
	Delete bool
}

// WatchOptions extends Options with watcher-specific knobs.
type WatchOptions struct {
	Options

	// Debounce coalesces rapid filesystem events.
	// Zero means DefaultDebounce.
	Debounce time.Duration
}

// DefaultDebounce is the default coalesce window.
const DefaultDebounce = 200 * time.Millisecond

// DefaultExcludes are patterns excluded by default.
var DefaultExcludes = []string{
	".git",
	"node_modules",
	"__pycache__",
	".venv",
	"*.pyc",
}
