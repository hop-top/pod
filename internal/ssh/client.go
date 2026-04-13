package ssh

import (
	"context"
	"fmt"
	"log"

	"hop.top/pod/internal/domain"
)

// DefaultClient implements SSHClient by orchestrating
// config upsert, dotfile sync, port-forwarding, tmux,
// and the final interactive SSH session.
type DefaultClient struct {
	Runner  Runner
	Config  *ConfigManager
	Dots    *DotfileSyncer
	Tmux    *TmuxManager
	Ports   *PortChecker
	Logger  *log.Logger
}

// NewDefaultClient creates a fully wired client.
func NewDefaultClient(
	logger *log.Logger,
) (*DefaultClient, error) {
	runner := DefaultRunner{}
	if logger == nil {
		logger = log.Default()
	}
	cfgMgr, err := NewConfigManager()
	if err != nil {
		return nil, fmt.Errorf(
			"config manager: %w", err,
		)
	}
	return &DefaultClient{
		Runner: runner,
		Config: cfgMgr,
		Dots:   NewDotfileSyncer(runner),
		Tmux:   NewTmuxManager(runner),
		Ports:  NewPortChecker(),
		Logger: logger,
	}, nil
}

// Connect orchestrates the full SSH connect flow:
//  1. Upsert SSH config entry
//  2. Sync dotfiles (non-fatal on failure)
//  3. Check port conflicts
//  4. Build SSH command with port-forwards + tmux
//  5. Execute interactive SSH
func (c *DefaultClient) Connect(
	ctx context.Context,
	pod *domain.Pod,
	conn *domain.SSHConfig,
	opts ConnectOptions,
) error {
	cfg := c.resolveSSHConfig(conn, opts)

	// 1. SSH config upsert
	if err := c.Config.Upsert(pod, cfg); err != nil {
		c.Logger.Printf(
			"[warn] ssh config upsert: %v", err,
		)
	}

	// 2. Dotfile sync (non-fatal)
	if opts.SyncDotfiles {
		synced, err := c.Dots.Sync(ctx, pod, cfg)
		if err != nil {
			c.Logger.Printf(
				"[warn] dotfile sync: %v", err,
			)
		} else if len(synced) > 0 {
			c.Logger.Printf(
				"[dotfiles synced: %v]",
				synced,
			)
		}
	}

	// 3. Port conflict check
	if len(opts.ForwardPorts) > 0 {
		if err := c.Ports.CheckConflicts(
			opts.ForwardPorts,
		); err != nil {
			return fmt.Errorf("port conflict: %w", err)
		}
	}

	// 4. Build SSH args
	args := c.connectArgs(cfg, opts)

	// 5. Tmux — -t flag must come before destination,
	// remote command comes after.
	var remoteCmd string
	if opts.TmuxPrefix != "" {
		session := opts.TmuxPrefix + pod.Name
		tmuxArgs, err := c.Tmux.AttachOrCreate(
			ctx, cfg, session,
		)
		if err != nil {
			c.Logger.Printf(
				"[warn] tmux: %v", err,
			)
		} else {
			// tmuxArgs = ["-t", "tmux ..."]
			// -t goes before destination; cmd after
			args = append(
				args, tmuxArgs[0],
			) // "-t"
			remoteCmd = tmuxArgs[1]
			c.Logger.Printf(
				"[tmux session: %s]", session,
			)
		}
	}

	// 6. Destination (after all SSH options)
	args = append(args,
		fmt.Sprintf("%s@%s", cfg.User, cfg.Host),
	)

	// 7. Remote command (tmux) comes after destination
	if remoteCmd != "" {
		args = append(args, remoteCmd)
	}

	// 8. Port-forward logging
	if len(opts.ForwardPorts) > 0 {
		c.Logger.Printf(
			"[ports forwarded: %s]",
			FormatForwards(opts.ForwardPorts),
		)
	}

	// 9. Interactive SSH
	return c.Runner.Interactive(ctx, "ssh", args...)
}

// Exec runs a single command on the pod. No dotfile sync
// or tmux -- direct SSH only.
func (c *DefaultClient) Exec(
	ctx context.Context,
	pod *domain.Pod,
	conn *domain.SSHConfig,
	cmd []string,
	opts ExecOptions,
) ([]byte, error) {
	cfg := c.resolveSSHConfigExec(conn, opts)
	args := c.execArgs(cfg, cmd, opts)
	return c.Runner.Run(ctx, "ssh", args...)
}

// resolveSSHConfig merges ConnectOptions overrides into
// the base SSHConfig.
func (c *DefaultClient) resolveSSHConfig(
	cfg *domain.SSHConfig, opts ConnectOptions,
) *domain.SSHConfig {
	resolved := *cfg
	if opts.Port != 0 {
		resolved.Port = opts.Port
	}
	if resolved.Port == 0 {
		resolved.Port = 22
	}
	if opts.IdentityKey != "" {
		resolved.KeyPath = opts.IdentityKey
	}
	return &resolved
}

// resolveSSHConfigExec merges ExecOptions overrides.
func (c *DefaultClient) resolveSSHConfigExec(
	cfg *domain.SSHConfig, opts ExecOptions,
) *domain.SSHConfig {
	resolved := *cfg
	if opts.Port != 0 {
		resolved.Port = opts.Port
	}
	if resolved.Port == 0 {
		resolved.Port = 22
	}
	if opts.IdentityKey != "" {
		resolved.KeyPath = opts.IdentityKey
	}
	return &resolved
}

// connectArgs builds SSH options for Connect (no
// destination or remote command — those are appended
// by the caller so flags like -t come before user@host).
func (c *DefaultClient) connectArgs(
	cfg *domain.SSHConfig, opts ConnectOptions,
) []string {
	args := sshBaseArgs(cfg)

	// port-forward flags
	if len(opts.ForwardPorts) > 0 {
		args = append(
			args, ForwardArgs(opts.ForwardPorts)...,
		)
	}

	return args
}

// execArgs builds the SSH command-line for Exec.
func (c *DefaultClient) execArgs(
	cfg *domain.SSHConfig,
	cmd []string,
	opts ExecOptions,
) []string {
	args := sshBaseArgs(cfg)

	if opts.TTY {
		args = append(args, "-t")
	}

	args = append(args,
		fmt.Sprintf("%s@%s", cfg.User, cfg.Host),
	)
	args = append(args, cmd...)

	return args
}
