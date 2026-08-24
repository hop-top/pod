package newsroom

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"hop.top/pod/internal/computeruse"
	"hop.top/pod/internal/domain"
)

// The rendered command is concatenated into computeruse's detach script
// and run by `sh -c` on the pod. These tests pin what that string may
// contain: the configured values rather than the defaults, every
// varying value quoted, and no DISPLAY — the live stack owns that.

func TestSpecCarriesConfiguredValues(t *testing.T) {
	// 30 and 3 are both different from the defaults, so a Command()
	// that ignored the config and emitted DefaultDwellSeconds would
	// fail rather than pass by coincidence.
	const src = `
settings:
  dwell_seconds: 30
  rounds: 3
topics:
  - name: world
    sources: [https://text.npr.org/]
`
	c, err := Parse([]byte(src), allowList())
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	spec, err := c.Spec()
	if err != nil {
		t.Fatalf("Spec: %v", err)
	}

	if spec.Name != ProcessName {
		t.Errorf("Name = %q, want %q", spec.Name, ProcessName)
	}
	for _, want := range []string{
		AssistantPath,
		"--dwell 30",
		"--rounds 3",
		"--sources '" + SourceListPath + "'",
	} {
		if !strings.Contains(spec.Command, want) {
			t.Errorf("Command %q missing %q", spec.Command, want)
		}
	}
	if strings.Contains(spec.Command, "--dwell 12") {
		t.Errorf("Command used the default dwell, not the config: %q",
			spec.Command)
	}
}

// The spec must survive computeruse's own validation, since that is
// what StartOnDisplay runs it through. Rendering a spec the runner
// refuses would be a bug this package could otherwise never see, and
// only the pod would find out.
//
// The transport is a fake that records commands: nothing dials, nothing
// forks, and the assertion is on the script that would have been sent.
func TestSpecIsAcceptedByTheDisplayRunner(t *testing.T) {
	c, err := Parse([]byte(minimalYAML), allowList())
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	spec, err := c.Spec()
	if err != nil {
		t.Fatalf("Spec: %v", err)
	}

	conn := &recordingConn{}
	// Display 7, not the package default of 1: a runner that
	// exported a hardcoded ":1" would pass an assertion against the
	// default and fail this one.
	runner := &computeruse.DisplayRunner{
		Stack: fixedStack{
			stack: computeruse.Stack{
				Display: 7,
				VNCPort: computeruse.VNCBasePort + 7,
				WebPort: computeruse.DefaultWebPort,
			},
			live: true,
		},
	}
	pod := &domain.Pod{
		Name: "newsroom",
		ID:   "newsroom-id",
		Spec: domain.PodSpec{ComputerUse: true},
	}

	proc, err := runner.Start(t.Context(), pod, conn, spec)
	if err != nil {
		t.Fatalf("DisplayRunner refused the rendered spec: %v", err)
	}
	if proc.Display != ":7" {
		t.Errorf("Display = %q, want \":7\"", proc.Display)
	}
	if len(conn.commands) == 0 {
		t.Fatal("nothing reached the transport")
	}
	script := conn.commands[len(conn.commands)-1]
	if !strings.Contains(script, AssistantPath) {
		t.Errorf("script %q does not run %q", script, AssistantPath)
	}
	if !strings.Contains(script, "export DISPLAY=:7") {
		t.Errorf("script %q does not export the live display", script)
	}
}

// --- fakes: nothing here opens a socket or shells out ----------------

// recordingConn is a Connector that answers everything and remembers
// what it was asked to run.
type recordingConn struct {
	commands []string
}

func (c *recordingConn) Exec(
	_ context.Context, cmd string,
) (string, string, error) {
	c.commands = append(c.commands, cmd)
	return "", "", nil
}

func (c *recordingConn) Upload(context.Context, string, string) error {
	return nil
}

func (c *recordingConn) Download(context.Context, string, string) error {
	return nil
}

func (c *recordingConn) Forward(
	context.Context, int, int,
) (io.Closer, error) {
	return nil, errors.New("recordingConn: no forward")
}

func (c *recordingConn) SSHConfig() *domain.SSHConfig { return nil }

// fixedStack answers from a canned stack, so the test pins a DISPLAY
// without a pod or a marker file.
type fixedStack struct {
	stack computeruse.Stack
	live  bool
}

func (f fixedStack) LiveStack(
	context.Context, *domain.Pod, domain.Connector,
) (computeruse.Stack, bool, error) {
	return f.stack, f.live, nil
}

func TestSpecSetsNoDisplay(t *testing.T) {
	c, err := Parse([]byte(minimalYAML), allowList())
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	spec, err := c.Spec()
	if err != nil {
		t.Fatalf("Spec: %v", err)
	}
	for _, kv := range spec.Env {
		if strings.HasPrefix(kv, computeruse.DisplayEnvKey+"=") {
			t.Errorf("spec sets %s itself: %q",
				computeruse.DisplayEnvKey, kv)
		}
	}
}

func TestSpecRefusesEmptyConfig(t *testing.T) {
	var c Config
	if _, err := c.Spec(); err == nil {
		t.Fatal("Spec accepted a config with no topics")
	}
}

// The User-Agent has spaces and parentheses; an unquoted one would
// arrive at the script as several arguments and be rejected as unknown.
func TestCommandQuotesTheUserAgent(t *testing.T) {
	c, err := Parse([]byte(minimalYAML), allowList())
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	want := "--user-agent '" + DefaultUserAgent + "'"
	if !strings.Contains(c.Command(), want) {
		t.Errorf("Command %q missing %q", c.Command(), want)
	}
}

func TestShellQuote(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"plain", "abc", `'abc'`},
		{"spaces", "a b", `'a b'`},
		{
			name: "command substitution stays inert",
			in:   "a$(id)b",
			want: `'a$(id)b'`,
		},
		{
			name: "embedded single quote is escaped out and back",
			in:   "it's",
			want: `'it'\''s'`,
		},
		{
			name: "semicolon cannot end the command",
			in:   "a; rm -rf /",
			want: `'a; rm -rf /'`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := shellQuote(tt.in); got != tt.want {
				t.Errorf("shellQuote(%q) = %q, want %q",
					tt.in, got, tt.want)
			}
		})
	}
}
