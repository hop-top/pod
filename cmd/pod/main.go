// Command pod is the GPU pod lifecycle manager CLI.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"hop.top/pod/internal/adapter/mock"
	"hop.top/pod/internal/cli"
	"hop.top/pod/internal/domain"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	dbPath, err := defaultDBPath()
	if err != nil {
		return err
	}

	// Wire domain layer with mock adapter as default.
	mockAdapter := mock.New(nil, nil)
	comp, err := domain.Bootstrap(dbPath, nil, mockAdapter)
	if err != nil {
		return fmt.Errorf("bootstrap: %w", err)
	}

	app := cli.New(comp)
	return app.Root.Execute(context.Background())
}

func defaultDBPath() (string, error) {
	dir, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home dir: %w", err)
	}
	dataDir := filepath.Join(dir, ".local", "share", "pod")
	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		return "", fmt.Errorf("create data dir: %w", err)
	}
	return filepath.Join(dataDir, "pods.db"), nil
}
