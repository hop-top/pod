// Package runtimetest holds test doubles for runtime
// implementations: a scripted Connector that records every Exec.
package runtimetest

import (
	"context"
	"io"
	"strings"
	"sync"

	"hop.top/pod/internal/domain"
)

// Reply is a canned Exec result.
type Reply struct {
	Stdout string
	Stderr string
	Err    error
}

// Conn is a scripted domain.Connector. Exec returns the first
// Rules entry whose Match is a substring of the command; with no
// match it returns an empty success.
type Conn struct {
	mu    sync.Mutex
	Rules []Rule
	SSH   *domain.SSHConfig
	// Calls records every command passed to Exec or ExecStdin, in
	// order.
	Calls []string
	// Stdins records what ExecStdin read, in order, paired with
	// the command in StdinCalls.
	Stdins     []string
	StdinCalls []string
}

// Rule maps a command substring to a Reply.
type Rule struct {
	Match string
	Reply Reply
}

// Exec records cmd and returns the scripted reply.
func (c *Conn) Exec(
	_ context.Context, cmd string,
) (string, string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Calls = append(c.Calls, cmd)
	for _, r := range c.Rules {
		if strings.Contains(cmd, r.Match) {
			return r.Reply.Stdout, r.Reply.Stderr, r.Reply.Err
		}
	}
	return "", "", nil
}

// ExecStdin records cmd and the stdin it was given, then returns
// the scripted reply like Exec.
func (c *Conn) ExecStdin(
	ctx context.Context, cmd string, stdin io.Reader,
) (string, string, error) {
	b, _ := io.ReadAll(stdin)
	c.mu.Lock()
	c.Stdins = append(c.Stdins, string(b))
	c.StdinCalls = append(c.StdinCalls, cmd)
	c.mu.Unlock()
	return c.Exec(ctx, cmd)
}

func (c *Conn) Upload(context.Context, string, string) error   { return nil }
func (c *Conn) Download(context.Context, string, string) error { return nil }

func (c *Conn) Forward(
	context.Context, int, int,
) (io.Closer, error) {
	return io.NopCloser(nil), nil
}

// SSHConfig returns the configured SSH details (nil allowed).
func (c *Conn) SSHConfig() *domain.SSHConfig { return c.SSH }

// Joined returns every recorded command, newline separated.
func (c *Conn) Joined() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return strings.Join(c.Calls, "\n")
}

var _ domain.Connector = (*Conn)(nil)
