// Package newsroom turns the showcase's topic configuration into
// something the pod-side assistant can run.
//
// The showcase is a virtual assistant gathering news on topics its
// owner follows, by driving a browser on a pod's virtual display while
// the owner watches view-only. This package owns the "what news do I
// care about" half of that: it parses examples/showcase/topics.yaml,
// checks the sources against the image's source list, and renders the
// argv the pod-side `news-assistant` script is started with.
//
// It deliberately does NOT browse. Nothing here opens a socket, shells
// out, or reads a page; it is a config parser and a command renderer,
// so it is testable without a pod, a network, or a browser. The
// browsing is the script's job, on the pod, under
// computeruse.DisplayRunner.
//
// The topic config is data the reader edits. A topic list compiled into
// Go would make "what news do I care about" a code change, which is the
// wrong shape for the one thing every reader of the showcase will want
// to change first.
package newsroom

import (
	"fmt"
	"net/url"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Defaults for a run. Each is what a config that omits the field gets,
// so a minimal topics.yaml — topics and nothing else — is a valid,
// well-behaved run rather than a run with a zero dwell hammering four
// servers as fast as Chromium can load them.
const (
	// DefaultDwellSeconds is how long each page stays on screen. It
	// doubles as the rate limit: one navigation per source per dwell.
	DefaultDwellSeconds = 12
	// DefaultRounds is how many times the source list is walked.
	DefaultRounds = 1
	// DefaultUserAgent identifies the showcase to the servers it
	// visits. Automated browsing without a contactable identity is
	// the thing site operators rightly object to.
	DefaultUserAgent = "pod-showcase-newsroom/0.1 " +
		"(+https://github.com/hop-top/pod)"

	// MinDwellSeconds is the floor a config may not go under.
	//
	// It is a refusal rather than a clamp on purpose: silently
	// raising a 1-second dwell to 5 would let a config say one thing
	// and the run do another, and the reader would never learn that
	// their config was ignored. Failing tells them.
	MinDwellSeconds = 5
	// MaxRounds bounds a run. The assistant has no supervisor
	// (computeruse.DisplayRunner.Start starts it detached and walks
	// away), so an unbounded round count is a process that browses
	// until the pod is destroyed.
	MaxRounds = 20
)

// Config is the parsed topics.yaml.
type Config struct {
	Settings Settings `yaml:"settings"`
	Topics   []Topic  `yaml:"topics"`
}

// Settings is how a run behaves, as opposed to what it gathers.
type Settings struct {
	// DwellSeconds is seconds spent on each page. Zero means
	// DefaultDwellSeconds.
	DwellSeconds int `yaml:"dwell_seconds"`
	// Rounds is how many passes over the source list. Zero means
	// DefaultRounds.
	Rounds int `yaml:"rounds"`
	// UserAgent goes on every request. Empty means DefaultUserAgent.
	UserAgent string `yaml:"user_agent"`
	// RespectRobots asks the assistant to check robots.txt before
	// browsing. It is a *bool so an omitted key can default to true
	// while an explicit `false` still reaches Validate, which
	// refuses it — the field exists to be read in the config, not to
	// be turned off.
	RespectRobots *bool `yaml:"respect_robots"`
}

// Topic is one subject the owner follows and the sources it comes from.
type Topic struct {
	// Name labels the topic in the run's notes. Required, unique.
	Name string `yaml:"name"`
	// Match is free-form keywords describing the topic. It is
	// documentation, not behaviour: the scripted assistant does not
	// search or filter on it. Kept in the schema because a later,
	// smarter assistant would need exactly this field, and dropping
	// it would make the config lie about the topic's shape.
	Match []string `yaml:"match"`
	// Sources are the URLs to visit, in order. Required.
	Sources []string `yaml:"sources"`
}

// Parse reads a topics.yaml.
//
// It validates as it parses: a config that round-trips through YAML but
// names an unreachable source or a one-second dwell is not a config,
// and returning it for the caller to maybe check later is how the
// unchecked path gets taken.
func Parse(data []byte, allowed []string) (*Config, error) {
	var c Config
	if err := yaml.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("newsroom: parse topics: %w", err)
	}
	if err := c.Validate(allowed); err != nil {
		return nil, err
	}
	return &c, nil
}

// Validate refuses a config that would make a badly-behaved run.
//
// allowed is the source list the image carries (news-sites.txt). A
// topic may only name a URL that appears there, so widening what the
// showcase browses takes a deliberate edit of the shipped list as well
// as the topic config. A typo in one file cannot point the browser at a
// host nobody vetted.
func (c *Config) Validate(allowed []string) error {
	if len(c.Topics) == 0 {
		return fmt.Errorf("newsroom: no topics configured")
	}

	permitted := make(map[string]bool, len(allowed))
	for _, a := range allowed {
		permitted[strings.TrimSpace(a)] = true
	}

	seenTopic := make(map[string]bool, len(c.Topics))
	for _, t := range c.Topics {
		name := strings.TrimSpace(t.Name)
		if name == "" {
			return fmt.Errorf("newsroom: topic with no name")
		}
		if seenTopic[name] {
			return fmt.Errorf("newsroom: duplicate topic %q", name)
		}
		seenTopic[name] = true

		if len(t.Sources) == 0 {
			return fmt.Errorf(
				"newsroom: topic %q has no sources", name)
		}
		for _, s := range t.Sources {
			if err := checkSource(name, s, permitted); err != nil {
				return err
			}
		}
	}

	if d := c.Settings.DwellSeconds; d != 0 && d < MinDwellSeconds {
		return fmt.Errorf(
			"newsroom: dwell_seconds %d is below the %d second "+
				"floor; a faster run would hammer the sources",
			d, MinDwellSeconds)
	}
	if r := c.Settings.Rounds; r < 0 || r > MaxRounds {
		return fmt.Errorf(
			"newsroom: rounds %d out of range (1..%d)",
			r, MaxRounds)
	}
	if c.Settings.RespectRobots != nil && !*c.Settings.RespectRobots {
		return fmt.Errorf(
			"newsroom: respect_robots: false is not accepted; the " +
				"showcase browses other people's servers")
	}
	return nil
}

// checkSource rejects a source that is not an absolute http(s) URL or
// is not on the image's list.
func checkSource(topic, raw string, permitted map[string]bool) error {
	s := strings.TrimSpace(raw)
	if s == "" {
		return fmt.Errorf("newsroom: topic %q has an empty source", topic)
	}
	u, err := url.Parse(s)
	if err != nil {
		return fmt.Errorf(
			"newsroom: topic %q source %q: %w", topic, s, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf(
			"newsroom: topic %q source %q is not an http(s) URL",
			topic, s)
	}
	if u.Host == "" {
		return fmt.Errorf(
			"newsroom: topic %q source %q has no host", topic, s)
	}
	if !permitted[s] {
		return fmt.Errorf(
			"newsroom: topic %q source %q is not in the image's "+
				"source list; add it to news-sites.txt first",
			topic, s)
	}
	return nil
}

// Dwell returns the configured dwell, or the default.
func (c *Config) Dwell() int {
	if c.Settings.DwellSeconds > 0 {
		return c.Settings.DwellSeconds
	}
	return DefaultDwellSeconds
}

// Rounds returns the configured round count, or the default.
func (c *Config) Rounds() int {
	if c.Settings.Rounds > 0 {
		return c.Settings.Rounds
	}
	return DefaultRounds
}

// UserAgent returns the configured User-Agent, or the default.
func (c *Config) UserAgent() string {
	if ua := strings.TrimSpace(c.Settings.UserAgent); ua != "" {
		return ua
	}
	return DefaultUserAgent
}

// Sources is every source across every topic, in topic order, with
// duplicates removed.
//
// Order is the config's, not sorted: the reader wrote the topics in the
// order they want to watch them, and a demo that reorders itself is
// harder to follow along with. Deduplication keeps a URL two topics
// share from being visited twice per round, which would double that
// host's request rate for no extra content.
func (c *Config) Sources() []string {
	seen := make(map[string]bool)
	var out []string
	for _, t := range c.Topics {
		for _, s := range t.Sources {
			s = strings.TrimSpace(s)
			if s == "" || seen[s] {
				continue
			}
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// Hosts is every distinct host the config would reach, sorted.
//
// It is what a reader checks before a run to see the blast radius, and
// what the README's "what this touches" table is generated against.
func (c *Config) Hosts() []string {
	seen := make(map[string]bool)
	var out []string
	for _, s := range c.Sources() {
		u, err := url.Parse(s)
		if err != nil || u.Host == "" || seen[u.Host] {
			continue
		}
		seen[u.Host] = true
		out = append(out, u.Host)
	}
	sort.Strings(out)
	return out
}

// ParseSourceList reads a news-sites.txt: one URL per line, '#'
// comments and blank lines ignored. It is the same shape the pod-side
// script reads, parsed here so Validate can check topics against it.
func ParseSourceList(data []byte) []string {
	var out []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, line)
	}
	return out
}
