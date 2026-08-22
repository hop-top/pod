package runloop

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	poddomain "hop.top/pod/internal/domain"
)

// defaultSSHGateway is the TLS endpoint the ProxyCommand dials
// when the per-devbox host URL does not reveal one. Runloop's SSH
// hosts are <devbox-id>.ssh.runloop.ai and the gateway is the
// same name minus the devbox label, on 443.
const defaultSSHGateway = "ssh.runloop.ai:443"

// SSHProxyCommand returns the ProxyCommand that carries SSH
// traffic to hostURL through Runloop's TLS gateway. This is
// Runloop's documented connection flow (their CLI runs exactly
// this): SSH is wrapped in TLS with SNI naming the devbox host.
//
// %h is left for ssh(1) to substitute so the same command works
// in a Host block covering many devboxes.
func SSHProxyCommand(hostURL string) string {
	gateway := defaultSSHGateway
	// <devbox>.ssh.<domain> -> ssh.<domain>:443
	if i := strings.Index(hostURL, "."); i >= 0 &&
		i+1 < len(hostURL) {
		gateway = hostURL[i+1:] + ":443"
	}
	return fmt.Sprintf(
		"openssl s_client -quiet -servername %%h "+
			"-connect %s", gateway,
	)
}

// materializeSSH fetches the devbox's SSH credentials and writes
// them under keyDir:
//
//	<keyDir>/<id>.pem   PEM private key, 0600
//	<keyDir>/<id>.conf  ready-to-use ssh_config snippet
//
// It returns the domain SSHConfig pointing at the key file.
//
// The domain struct has no ProxyCommand field, and Runloop SSH is
// unreachable without one — plain `ssh -p 22 user@host` never
// touches the TLS gateway. The .conf snippet is the executable
// form of the documented flow: `ssh -F <keyDir>/<id>.conf <host>`
// works as-is, and its contents show any other consumer what to
// merge into their own config.
func materializeSSH(
	ctx context.Context,
	client RunloopClient,
	id, keyDir string,
) (*poddomain.SSHConfig, error) {
	key, err := client.CreateSSHKey(ctx, id)
	if err != nil {
		return nil, fmt.Errorf(
			"runloop: create ssh key: %w", err,
		)
	}
	if key.URL == "" || key.User == "" ||
		key.PrivateKey == "" {
		return nil, fmt.Errorf(
			"runloop: create ssh key: incomplete "+
				"response (url=%q user=%q key present=%t)",
			key.URL, key.User, key.PrivateKey != "",
		)
	}

	if err := os.MkdirAll(keyDir, 0o700); err != nil {
		return nil, fmt.Errorf(
			"runloop: ssh key dir: %w", err,
		)
	}

	keyPath := filepath.Join(keyDir, id+".pem")
	if err := os.WriteFile(
		keyPath, []byte(key.PrivateKey), 0o600,
	); err != nil {
		return nil, fmt.Errorf(
			"runloop: write ssh key: %w", err,
		)
	}

	conf := fmt.Sprintf(
		`Host %s
  HostName %s
  User %s
  IdentityFile %s
  StrictHostKeyChecking no
  UserKnownHostsFile /dev/null
  ServerAliveInterval 60
  ProxyCommand %s
`,
		key.URL, key.URL, key.User, keyPath,
		SSHProxyCommand(key.URL),
	)
	confPath := filepath.Join(keyDir, id+".conf")
	if err := os.WriteFile(
		confPath, []byte(conf), 0o600,
	); err != nil {
		return nil, fmt.Errorf(
			"runloop: write ssh config snippet: %w", err,
		)
	}

	return &poddomain.SSHConfig{
		Host: key.URL,
		// ssh's own port is inert behind the ProxyCommand — the
		// TLS gateway carries the traffic — so this is the
		// protocol default consumers already assume.
		Port:    22,
		User:    key.User,
		KeyPath: keyPath,
	}, nil
}

// defaultSSHKeyDir is where materialized keys land when the
// adapter is not told otherwise: the same directory Runloop's own
// CLI uses. The API hands out one stable key pair per devbox, so
// sharing the path with rl-cli writes identical bytes, never
// conflicting ones.
func defaultSSHKeyDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf(
			"runloop: resolve home dir: %w", err,
		)
	}
	return filepath.Join(
		home, ".runloop", "ssh_keys",
	), nil
}
