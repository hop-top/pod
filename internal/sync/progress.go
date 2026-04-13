package sync

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// rsync --stats output patterns.
var (
	reFiles = regexp.MustCompile(
		`Number of regular files transferred:\s+(\d[\d,]*)`,
	)
	reBytes = regexp.MustCompile(
		`Total transferred file size:\s+(\d[\d,]*)`,
	)
)

// parseStats extracts transfer metrics from rsync --stats
// output combined with a wall-clock duration.
func parseStats(output []byte, elapsed time.Duration) Stats {
	s := Stats{Elapsed: elapsed}
	text := string(output)

	if m := reFiles.FindStringSubmatch(text); len(m) == 2 {
		s.Files, _ = strconv.Atoi(stripCommas(m[1]))
	}
	if m := reBytes.FindStringSubmatch(text); len(m) == 2 {
		s.Bytes, _ = strconv.ParseInt(
			stripCommas(m[1]), 10, 64,
		)
	}
	return s
}

func stripCommas(s string) string {
	return strings.ReplaceAll(s, ",", "")
}
