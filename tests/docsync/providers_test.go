// Package docsync pins every user-facing provider enumeration to
// the PodProvider enum. Two invariants per surface: the name set
// matches the enum (minus an explicit shrink-only allowlist where
// coverage is still being written), and entries are alphabetical.
package docsync

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"testing"

	poddomain "hop.top/pod/internal/domain"
)

// display maps enum slug to the display name docs use. A new
// provider fails TestDisplayMapComplete until added here, which
// cascades the new name into every surface check below.
var display = map[string]string{
	"aws":          "AWS",
	"daytona":      "Daytona",
	"digitalocean": "DigitalOcean",
	"docker":       "Docker",
	"e2b":          "E2B",
	"exedev":       "exe.dev",
	"gcp":          "GCP",
	"hetzner":      "Hetzner",
	"mock":         "Mock",
	"modal":        "Modal",
	"runloop":      "Runloop",
	"runpod":       "Runpod",
	"skypilot":     "SkyPilot",
	"sprites":      "Sprites",
	"ssh":          "SSH-only",
}

// Shrink-only allowlists: surfaces that do not yet cover every
// provider. Removing coverage re-adds a name here loudly; adding
// coverage without shrinking these fails the exact-match check.
var (
	adaptersDocMissing = []string{
		"AWS", "DigitalOcean", "Docker", "GCP", "Hetzner",
	}
	computerUseMissing = []string{
		"AWS", "DigitalOcean", "GCP", "Hetzner",
	}
	installInfoMissing = []string{
		"aws", "digitalocean", "gcp", "hetzner",
	}
)

func enumSlugs(t *testing.T) []string {
	t.Helper()
	var names []string
	for i := 0; ; i++ {
		n := poddomain.PodProvider(i).String()
		if strings.HasPrefix(n, "PodProvider(") {
			break
		}
		names = append(names, n)
	}
	if len(names) == 0 {
		t.Fatal("enum iteration produced no provider names")
	}
	return names
}

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Join(filepath.Dir(file), "..", "..")
}

func readDoc(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoRoot(t), rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(b)
}

func lower(ss []string) []string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = strings.ToLower(s)
	}
	return out
}

func assertAlphabetical(t *testing.T, surface string, got []string) {
	t.Helper()
	if !sort.StringsAreSorted(lower(got)) {
		t.Errorf("%s: not alphabetical: %v", surface, got)
	}
}

// assertSet checks got == want minus missing, and that every
// missing entry is genuinely absent (shrink-only allowlist).
func assertSet(t *testing.T, surface string, got, want, missing []string) {
	t.Helper()
	gotSet := map[string]bool{}
	for _, g := range got {
		if gotSet[g] {
			t.Errorf("%s: duplicate entry %q", surface, g)
		}
		gotSet[g] = true
	}
	missSet := map[string]bool{}
	for _, m := range missing {
		missSet[m] = true
		if gotSet[m] {
			t.Errorf("%s: %q is covered now — remove it from the allowlist", surface, m)
		}
	}
	for _, w := range want {
		if !gotSet[w] && !missSet[w] {
			t.Errorf("%s: missing %q", surface, w)
		}
	}
	for _, g := range got {
		found := false
		for _, w := range want {
			if g == w {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%s: unknown entry %q (not in enum)", surface, g)
		}
	}
}

func displays(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, s := range enumSlugs(t) {
		out = append(out, display[s])
	}
	return out
}

func TestDisplayMapComplete(t *testing.T) {
	slugs := enumSlugs(t)
	if len(slugs) != len(display) {
		t.Errorf("display map has %d entries, enum has %d", len(display), len(slugs))
	}
	for _, s := range slugs {
		if display[s] == "" {
			t.Errorf("display map missing enum slug %q", s)
		}
	}
}

func TestReadmeDiagram(t *testing.T) {
	txt := readDoc(t, "README.md")
	i := strings.Index(txt, "──→ Adapter")
	if i < 0 {
		t.Fatal("README.md: adapter diagram not found")
	}
	seg := txt[i:]
	if j := strings.Index(seg, "```"); j > 0 {
		seg = seg[:j]
	}
	re := regexp.MustCompile(`[├└]─ ([A-Za-z0-9.\-]+(?:-only)?)`)
	var got []string
	for _, m := range re.FindAllStringSubmatch(seg, -1) {
		got = append(got, m[1])
	}
	assertSet(t, "README diagram", got, displays(t), nil)
	assertAlphabetical(t, "README diagram", got)
}

func TestReadmeAdapterTable(t *testing.T) {
	txt := readDoc(t, "README.md")
	got := tableFirstCells(t, txt, "| Adapter | Transport |")
	assertSet(t, "README adapters table", got, displays(t), nil)
	assertAlphabetical(t, "README adapters table", got)
}

func TestConfigurationProviderList(t *testing.T) {
	txt := readDoc(t, "docs/configuration.md")
	i := strings.Index(txt, "Provider must be one of:")
	if i < 0 {
		t.Fatal("configuration.md: 'Provider must be one of:' not found")
	}
	seg := txt[i:]
	if j := strings.Index(seg, "\n\n"); j > 0 {
		seg = seg[:j]
	}
	got := backticked(seg)
	assertSet(t, "configuration.md provider list", got, enumSlugs(t), nil)
	assertAlphabetical(t, "configuration.md provider list", got)
}

func TestCLIReferenceProviderRow(t *testing.T) {
	txt := readDoc(t, "docs/pod/cli-reference.md")
	var row string
	for _, l := range strings.Split(txt, "\n") {
		if strings.Contains(l, "`--provider`") {
			row = l
			break
		}
	}
	if row == "" {
		t.Fatal("cli-reference.md: --provider row not found")
	}
	got := backticked(row)
	got = got[1:] // drop the flag name itself
	assertSet(t, "cli-reference --provider row", got, enumSlugs(t), nil)
	assertAlphabetical(t, "cli-reference --provider row", got)
}

func TestAdaptersDocSections(t *testing.T) {
	txt := readDoc(t, "docs/adapters.md")
	known := map[string]bool{}
	for _, d := range displays(t) {
		known[d] = true
	}
	var got []string
	for _, l := range strings.Split(txt, "\n") {
		name, ok := strings.CutPrefix(l, "## ")
		if ok && known[strings.TrimSpace(name)] {
			got = append(got, strings.TrimSpace(name))
		}
	}
	assertSet(t, "adapters.md sections", got, displays(t), adaptersDocMissing)
	assertAlphabetical(t, "adapters.md sections", got)
}

func TestComputerUseMatrix(t *testing.T) {
	txt := readDoc(t, "docs/adapters.md")
	got := tableFirstCells(t, txt, "| Adapter  | GUI display")
	assertSet(t, "computer-use matrix", got, displays(t), computerUseMissing)
	assertAlphabetical(t, "computer-use matrix", got)
}

func TestInstallInfoKeys(t *testing.T) {
	txt := readDoc(t, "internal/cli/adapter.go")
	re := regexp.MustCompile(`(?m)^\t"([a-z0-9]+)": \{`)
	var got []string
	for _, m := range re.FindAllStringSubmatch(txt, -1) {
		got = append(got, m[1])
	}
	assertSet(t, "adapterInstallInfo", got, enumSlugs(t), installInfoMissing)
}

func tableFirstCells(t *testing.T, txt, header string) []string {
	t.Helper()
	lines := strings.Split(txt, "\n")
	for i, l := range lines {
		if !strings.HasPrefix(l, header) {
			continue
		}
		var out []string
		for _, row := range lines[i+2:] {
			if !strings.HasPrefix(row, "|") {
				break
			}
			cells := strings.Split(row, "|")
			if len(cells) < 2 {
				break
			}
			out = append(out, strings.TrimSpace(cells[1]))
		}
		return out
	}
	t.Fatalf("table with header %q not found", header)
	return nil
}

func backticked(s string) []string {
	re := regexp.MustCompile("`([a-z0-9.\\-]+)`")
	var out []string
	for _, m := range re.FindAllStringSubmatch(s, -1) {
		out = append(out, m[1])
	}
	return out
}
