package daytona

import (
	"context"
	"fmt"
	"io"

	poddomain "hop.top/pod/internal/domain"
)

// Compile-time check.
var _ poddomain.Connector = (*daytonaConnector)(nil)

// daytonaConnector implements Connector against the sandbox-centric
// daytona CLI (v0.205.x).
//
// Only Exec is carried by the CLI. The verbs the previous
// `workspace` surface offered for file transfer (`workspace cp`)
// and port forwarding (`workspace forward`) have no successors:
// the sandbox CLI ships no copy verb at all, `ssh` accepts exactly
// one argument and rejects tunnel flags (`unknown shorthand flag:
// 'L'`), and `preview-url` returns a signed PUBLIC url for a
// sandbox port — the opposite of a loopback forward. Upload,
// Download, and Forward therefore fail honestly instead of
// shelling out to commands that do not exist.
type daytonaConnector struct {
	sandbox string
	run     runner
}

func (c *daytonaConnector) Exec(
	ctx context.Context,
	cmd string,
) (string, string, error) {
	// `daytona exec [SANDBOX] -- [COMMAND] [ARGS...]`. A single
	// string after `--` runs with shell semantics on the sandbox
	// (verified live: `echo one && echo two` prints both lines),
	// and the remote exit code propagates.
	stdout, stderr, err := c.run.Run(
		ctx, "daytona",
		"exec", c.sandbox, "--", cmd,
	)
	if err != nil {
		return "", stderr, fmt.Errorf(
			"daytona exec: %w", err,
		)
	}
	return stdout, stderr, nil
}

func (c *daytonaConnector) Upload(
	_ context.Context,
	_, _ string,
) error {
	return fmt.Errorf(
		"daytona: upload not supported: the daytona CLI has " +
			"no file-transfer command (the former `workspace " +
			"cp` was removed in the sandbox CLI)",
	)
}

func (c *daytonaConnector) Download(
	_ context.Context,
	_, _ string,
) error {
	return fmt.Errorf(
		"daytona: download not supported: the daytona CLI has " +
			"no file-transfer command (the former `workspace " +
			"cp` was removed in the sandbox CLI)",
	)
}

// Forward is not supported by the sandbox-centric daytona CLI.
//
// Probed against v0.205.1: there is no forward verb; `daytona ssh`
// accepts exactly one argument and rejects ssh tunnel flags; and
// `preview-url` returns a signed remote URL reachable from the
// internet, which ADR-014's no-public-ports rule would have to
// clear before it could ever substitute for a loopback bind.
func (c *daytonaConnector) Forward(
	_ context.Context,
	_, _ int,
) (io.Closer, error) {
	return nil, fmt.Errorf(
		"daytona: port forwarding not supported: the daytona " +
			"CLI has no forward command and its ssh accepts no " +
			"tunnel flags",
	)
}

// CanForward reports false: Forward is unimplemented against the
// current CLI, so there is no local bind to advertise (and
// SSHConfig is nil, so nothing can tunnel over ssh either).
func (c *daytonaConnector) CanForward() bool { return false }

// SSHConfig is nil: pod has no usable SSH transport to a sandbox.
// `daytona ssh <sandbox>` is a launcher that mints a short-lived
// token and execs ssh itself; it takes exactly one argument and
// rejects tunnel flags (`unknown shorthand flag: 'L'`, probed
// v0.231.1), and the sandbox id is not a resolvable ssh host, so
// the former {Host: sandbox} config could only fail late. nil is
// the contract for "not SSH-capable": the supervisor seam refuses
// up front, `pod ssh` and remote launch degrade with a note.
func (c *daytonaConnector) SSHConfig() *poddomain.SSHConfig { return nil }

var _ poddomain.PortForwarder = (*daytonaConnector)(nil)
