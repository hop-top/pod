package newsroom

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The showcase browses other people's servers on the owner's behalf.
// These tests pin the promises that makes: the topic list is data, a
// source nobody vetted cannot be reached, and a config that would make
// the run impolite is refused rather than quietly corrected.
//
// Nothing here opens a socket or shells out. Every input is a byte
// slice; the only file read is the repo's own showcase config, and that
// one exists to catch the shipped files drifting apart.

// allowList is a vetted set for the unit tests.
//
// It deliberately does NOT mirror the shipped news-sites.txt: these
// tests are about the validation rule ("a source must be on the list"),
// not about which sites the showcase happens to ship this month, and
// coupling them would make every future edit of the source list break
// unrelated tests. TestShippedShowcaseConfigIsValid is the one that
// reads the real files, and it is the one that must fail when they
// drift apart.
func allowList() []string {
	return []string{
		"https://news.ycombinator.com/",
		"https://lobste.rs/",
		"https://text.npr.org/",
		"https://lite.cnn.com/",
	}
}

// minimalYAML is a config with topics and nothing else — the shape that
// exercises every default.
const minimalYAML = `
topics:
  - name: technology
    sources:
      - https://lobste.rs/
`

func TestParseAppliesDefaults(t *testing.T) {
	c, err := Parse([]byte(minimalYAML), allowList())
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if got := c.Dwell(); got != DefaultDwellSeconds {
		t.Errorf("Dwell() = %d, want %d", got, DefaultDwellSeconds)
	}
	if got := c.Rounds(); got != DefaultRounds {
		t.Errorf("Rounds() = %d, want %d", got, DefaultRounds)
	}
	if got := c.UserAgent(); got != DefaultUserAgent {
		t.Errorf("UserAgent() = %q, want %q", got, DefaultUserAgent)
	}
}

func TestParseHonoursExplicitSettings(t *testing.T) {
	// Every value is deliberately different from the default, so a
	// renderer that ignored the config and emitted defaults fails
	// here rather than passing by coincidence.
	const src = `
settings:
  dwell_seconds: 30
  rounds: 3
  user_agent: "custom-agent/9 (+mailto:someone@example.com)"
topics:
  - name: world
    sources:
      - https://text.npr.org/
`
	c, err := Parse([]byte(src), allowList())
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if got := c.Dwell(); got != 30 {
		t.Errorf("Dwell() = %d, want 30", got)
	}
	if got := c.Rounds(); got != 3 {
		t.Errorf("Rounds() = %d, want 3", got)
	}
	want := "custom-agent/9 (+mailto:someone@example.com)"
	if got := c.UserAgent(); got != want {
		t.Errorf("UserAgent() = %q, want %q", got, want)
	}
}

func TestValidateRefusals(t *testing.T) {
	tests := []struct {
		name string
		yaml string
		// want is a fragment the error must contain, so a test
		// cannot pass on an unrelated failure of the same call.
		want string
	}{
		{
			name: "no topics at all",
			yaml: "settings:\n  rounds: 1\n",
			want: "no topics configured",
		},
		{
			name: "topic without a name",
			yaml: "topics:\n  - sources: [https://lobste.rs/]\n",
			want: "topic with no name",
		},
		{
			name: "two topics share a name",
			yaml: `
topics:
  - name: tech
    sources: [https://lobste.rs/]
  - name: tech
    sources: [https://text.npr.org/]
`,
			want: `duplicate topic "tech"`,
		},
		{
			name: "topic with no sources",
			yaml: "topics:\n  - name: tech\n",
			want: `topic "tech" has no sources`,
		},
		{
			name: "source outside the image's list",
			yaml: `
topics:
  - name: tech
    sources: [https://example.com/news]
`,
			want: "not in the image's source list",
		},
		{
			name: "source is not a URL scheme we browse",
			yaml: `
topics:
  - name: tech
    sources: ["file:///etc/passwd"]
`,
			want: "is not an http(s) URL",
		},
		{
			name: "source is a bare path",
			yaml: `
topics:
  - name: tech
    sources: ["/news"]
`,
			want: "is not an http(s) URL",
		},
		{
			name: "dwell below the floor",
			yaml: `
settings:
  dwell_seconds: 1
topics:
  - name: tech
    sources: [https://lobste.rs/]
`,
			want: "below the 5 second floor",
		},
		{
			name: "rounds beyond the bound",
			yaml: `
settings:
  rounds: 500
topics:
  - name: tech
    sources: [https://lobste.rs/]
`,
			want: "out of range",
		},
		{
			name: "robots checking turned off",
			yaml: `
settings:
  respect_robots: false
topics:
  - name: tech
    sources: [https://lobste.rs/]
`,
			want: "respect_robots: false is not accepted",
		},
		{
			name: "empty source string",
			yaml: `
topics:
  - name: tech
    sources: ["", https://lobste.rs/]
`,
			want: "has an empty source",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(tt.yaml), allowList())
			if err == nil {
				t.Fatalf("Parse accepted %s", tt.name)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %q, want it to contain %q",
					err.Error(), tt.want)
			}
		})
	}
}

// respect_robots: true is the documented value and must stay
// acceptable — the refusal above must reject `false` specifically, not
// the presence of the key.
func TestValidateAcceptsExplicitRobotsTrue(t *testing.T) {
	const src = `
settings:
  respect_robots: true
topics:
  - name: tech
    sources: [https://lobste.rs/]
`
	if _, err := Parse([]byte(src), allowList()); err != nil {
		t.Fatalf("Parse rejected respect_robots: true: %v", err)
	}
}

func TestParseRejectsMalformedYAML(t *testing.T) {
	_, err := Parse([]byte("topics: [oh: no: yes\n"), allowList())
	if err == nil {
		t.Fatal("Parse accepted malformed YAML")
	}
	if !strings.Contains(err.Error(), "parse topics") {
		t.Errorf("error = %q, want it to name the parse step",
			err.Error())
	}
}

func TestSourcesKeepsTopicOrderAndDeduplicates(t *testing.T) {
	// lobste.rs appears in both topics and second overall. A
	// Sources() that sorted, or that used a bare map, would put it
	// somewhere else or emit it twice.
	const src = `
topics:
  - name: technology
    sources:
      - https://news.ycombinator.com/
      - https://lobste.rs/
  - name: world
    sources:
      - https://lobste.rs/
      - https://text.npr.org/
`
	c, err := Parse([]byte(src), allowList())
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	got := c.Sources()
	want := []string{
		"https://news.ycombinator.com/",
		"https://lobste.rs/",
		"https://text.npr.org/",
	}
	if len(got) != len(want) {
		t.Fatalf("Sources() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("Sources()[%d] = %q, want %q",
				i, got[i], want[i])
		}
	}
}

func TestHostsAreDistinctAndSorted(t *testing.T) {
	const src = `
topics:
  - name: technology
    sources:
      - https://news.ycombinator.com/
      - https://lobste.rs/
  - name: world
    sources:
      - https://text.npr.org/
      - https://lobste.rs/
`
	c, err := Parse([]byte(src), allowList())
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	got := c.Hosts()
	want := []string{"lobste.rs", "news.ycombinator.com", "text.npr.org"}
	if len(got) != len(want) {
		t.Fatalf("Hosts() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("Hosts()[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestParseSourceList(t *testing.T) {
	const raw = `# a comment

https://lobste.rs/
   https://text.npr.org/

# trailing comment
`
	got := ParseSourceList([]byte(raw))
	want := []string{"https://lobste.rs/", "https://text.npr.org/"}
	if len(got) != len(want) {
		t.Fatalf("ParseSourceList = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

// The shipped topics.yaml and news-sites.txt are two files that must
// agree. Nothing at build time checks that, so this does: it is the
// test that goes red when someone adds a topic source without adding it
// to the list the image carries.
func TestShippedShowcaseConfigIsValid(t *testing.T) {
	dir := filepath.Join("..", "..", "examples", "showcase")

	sites, err := os.ReadFile(filepath.Join(dir, "news-sites.txt"))
	if err != nil {
		t.Fatalf("read news-sites.txt: %v", err)
	}
	topics, err := os.ReadFile(filepath.Join(dir, "topics.yaml"))
	if err != nil {
		t.Fatalf("read topics.yaml: %v", err)
	}

	allowed := ParseSourceList(sites)
	if len(allowed) == 0 {
		t.Fatal("news-sites.txt yielded no sources")
	}

	c, err := Parse(topics, allowed)
	if err != nil {
		t.Fatalf("shipped topics.yaml is invalid: %v", err)
	}
	if len(c.Sources()) == 0 {
		t.Fatal("shipped topics.yaml resolves to no sources")
	}
	// The dwell the README quotes has to be the dwell the config
	// sets, or the guide describes a run nobody can reproduce.
	if got := c.Dwell(); got != 12 {
		t.Errorf("shipped dwell = %d, want 12 (README quotes it)",
			got)
	}
}
