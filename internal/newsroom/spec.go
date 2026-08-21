package newsroom

import (
	"fmt"
	"strings"

	"hop.top/pod/internal/computeruse"
)

// ProcessName is what the assistant is called in pod-side state. It
// names the pid file and the log under computeruse.StateDir, so it must
// stay a bare token, and it must stay stable: the stack's teardown
// reaps what the pid files name.
const ProcessName = "news-assistant"

// AssistantPath is where the image puts the assistant. It is baked in
// at build time (see the Dockerfile's COPY), which is what lets
// StartOnDisplay exec it on a pod nothing has ever uploaded to.
const AssistantPath = "/usr/local/bin/news-assistant"

// SourceListPath is the source list the image carries. The assistant
// reads it directly rather than taking URLs on argv: a list on the
// command line would be re-quoted through the detach script's shell,
// and a file is what the image already ships.
const SourceListPath = "/home/pod/news-sites.txt"

// Spec renders the ProcessSpec that starts the assistant on the pod's
// display.
//
// The returned spec goes to cli.App.StartOnDisplay, which resolves the
// pod, confirms a live display stack, and execs the command detached
// with the stack's DISPLAY exported. Nothing here starts anything; a
// renderer that also ran the process would be untestable without a pod.
//
// DISPLAY is deliberately absent from Env. The live stack owns it —
// computeruse.ProcessSpec.validate refuses a spec that sets it, because
// a caller guessing ":1" would draw on a display that may not be the
// one the viewer is watching.
func (c *Config) Spec() (computeruse.ProcessSpec, error) {
	if len(c.Topics) == 0 {
		return computeruse.ProcessSpec{}, fmt.Errorf(
			"newsroom: cannot start an assistant with no topics")
	}
	return computeruse.ProcessSpec{
		Name:    ProcessName,
		Command: c.Command(),
	}, nil
}

// Command is the shell command line the assistant is started from.
//
// Every value that varies is quoted, because this string is
// concatenated into computeruse's detach script and run by `sh -c` on
// the pod. A User-Agent with a space in it — the default has three —
// would otherwise arrive as several arguments and the script would
// reject the run.
func (c *Config) Command() string {
	parts := []string{
		AssistantPath,
		"--sources", shellQuote(SourceListPath),
		"--dwell", fmt.Sprintf("%d", c.Dwell()),
		"--rounds", fmt.Sprintf("%d", c.Rounds()),
		"--user-agent", shellQuote(c.UserAgent()),
	}
	return strings.Join(parts, " ")
}

// shellQuote wraps s in single quotes, escaping any it contains.
//
// Single quotes suppress every expansion sh performs, so a source or a
// User-Agent carrying `$`, backticks, or `;` reaches the script as
// text. Escaping an embedded quote takes the only route POSIX sh
// offers: close the string, emit a backslash-escaped quote, reopen.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
