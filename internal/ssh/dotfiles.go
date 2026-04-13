package ssh

import (
	"context"
	"crypto/md5"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"hop.top/pod/internal/domain"
)

// DefaultDotfiles is the default list of dotfiles to sync.
var DefaultDotfiles = []string{
	".bashrc",
	".vimrc",
	".tmux.conf",
}

// DotfileSyncer copies configured dotfiles to a remote pod
// via scp, skipping unchanged files.
type DotfileSyncer struct {
	Runner Runner
	Files  []string
}

// NewDotfileSyncer returns a syncer with default files.
func NewDotfileSyncer(runner Runner) *DotfileSyncer {
	return &DotfileSyncer{
		Runner: runner,
		Files:  DefaultDotfiles,
	}
}

// Sync copies dotfiles to the remote pod. Returns the list
// of actually synced filenames (skips missing local files
// and unchanged remote files).
func (d *DotfileSyncer) Sync(
	ctx context.Context,
	pod *domain.Pod,
	cfg *domain.SSHConfig,
) ([]string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("dotfiles: user home: %w", err)
	}

	var synced []string
	for _, name := range d.Files {
		local := filepath.Join(home, name)
		if _, err := os.Stat(local); os.IsNotExist(err) {
			continue
		}

		changed, err := d.needsSync(ctx, cfg, local, name)
		if err != nil {
			// checksum fail is non-fatal; sync anyway
			changed = true
		}
		if !changed {
			continue
		}

		if err := d.upload(ctx, cfg, local, name); err != nil {
			return synced, fmt.Errorf(
				"dotfiles: upload %s: %w", name, err,
			)
		}
		synced = append(synced, name)
	}

	return synced, nil
}

// needsSync compares local and remote md5 checksums.
func (d *DotfileSyncer) needsSync(
	ctx context.Context,
	cfg *domain.SSHConfig,
	localPath, remoteName string,
) (bool, error) {
	localHash, err := localMD5(localPath)
	if err != nil {
		return true, err
	}

	args := d.sshArgs(cfg)
	args = append(args,
		fmt.Sprintf("%s@%s", cfg.User, cfg.Host),
		fmt.Sprintf("md5sum ~/%s 2>/dev/null", remoteName),
	)

	out, err := d.Runner.Run(ctx, "ssh", args...)
	if err != nil {
		// file doesn't exist remotely
		return true, nil
	}

	parts := strings.Fields(string(out))
	if len(parts) == 0 {
		return true, nil
	}

	return parts[0] != localHash, nil
}

// upload copies a single file via scp.
func (d *DotfileSyncer) upload(
	ctx context.Context,
	cfg *domain.SSHConfig,
	localPath, remoteName string,
) error {
	args := d.scpArgs(cfg)
	args = append(args,
		localPath,
		fmt.Sprintf(
			"%s@%s:~/%s", cfg.User, cfg.Host, remoteName,
		),
	)

	_, err := d.Runner.Run(ctx, "scp", args...)
	return err
}

// sshArgs builds common SSH flags.
func (d *DotfileSyncer) sshArgs(
	cfg *domain.SSHConfig,
) []string {
	args := []string{
		"-o", "StrictHostKeyChecking=no",
		"-o", "UserKnownHostsFile=/dev/null",
		"-o", "LogLevel=ERROR",
	}
	if cfg.Port != 0 && cfg.Port != 22 {
		args = append(args, "-p", fmt.Sprintf("%d", cfg.Port))
	}
	if cfg.KeyPath != "" {
		args = append(args, "-i", cfg.KeyPath)
	}
	return args
}

// scpArgs builds common SCP flags.
func (d *DotfileSyncer) scpArgs(
	cfg *domain.SSHConfig,
) []string {
	args := []string{
		"-o", "StrictHostKeyChecking=no",
		"-o", "UserKnownHostsFile=/dev/null",
		"-o", "LogLevel=ERROR",
	}
	if cfg.Port != 0 && cfg.Port != 22 {
		args = append(args, "-P", fmt.Sprintf("%d", cfg.Port))
	}
	if cfg.KeyPath != "" {
		args = append(args, "-i", cfg.KeyPath)
	}
	return args
}

// localMD5 returns the hex md5 of a local file.
func localMD5(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", md5.Sum(data)), nil
}
