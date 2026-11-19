package runtime

import (
	"regexp"
	"strings"
)

var (
	validSession = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	unsafeName   = regexp.MustCompile(`[^A-Za-z0-9_-]+`)
)

// SessionPrefix prefixes every harness session name.
const SessionPrefix = "pod-"

// SessionName names the session for a pod+tool pair. Characters
// tmux and the shell would choke on collapse to "-".
func SessionName(pod, tool string) string {
	return SessionPrefix +
		unsafeName.ReplaceAllString(pod, "-") + "-" +
		unsafeName.ReplaceAllString(tool, "-")
}

// ValidSession reports whether name is safe to embed in a
// command line unquoted.
func ValidSession(name string) bool { return validSession.MatchString(name) }

// Quote single-quotes s for a POSIX shell.
func Quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// QuoteAll quotes (only where needed) and joins argv for a POSIX shell.
func QuoteAll(argv []string) string {
	q := make([]string, len(argv))
	for i, a := range argv {
		q[i] = Word(a)
	}
	return strings.Join(q, " ")
}

var plainWord = regexp.MustCompile(`^[A-Za-z0-9_./+:=@-]+$`)

// Word returns s unchanged when it needs no quoting, else Quote(s).
func Word(s string) string {
	if plainWord.MatchString(s) {
		return s
	}
	return Quote(s)
}
