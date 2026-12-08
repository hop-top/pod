package meta

import (
	"regexp"
	"strings"
	"testing"

	poddomain "hop.top/pod/internal/domain"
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

// TestCompleteAgainstEnum pins the table to the PodProvider enum
// in both directions: a new provider fails here until a meta row
// exists, and a stale row fails when the enum drops a name.
func TestCompleteAgainstEnum(t *testing.T) {
	slugs := enumSlugs(t)
	if len(slugs) != len(providers) {
		t.Errorf("meta has %d providers, enum has %d", len(providers), len(slugs))
	}
	for _, s := range slugs {
		if Display(s) == "" {
			t.Errorf("meta missing enum slug %q", s)
		}
	}
	for _, p := range providers {
		if _, err := poddomain.ParsePodProvider(p.Slug); err != nil {
			t.Errorf("meta slug %q not in enum: %v", p.Slug, err)
		}
	}
}

func TestRowsPopulated(t *testing.T) {
	for _, p := range providers {
		if p.Display == "" || p.Transport == "" || p.Purpose == "" || p.Status == "" {
			t.Errorf("provider %q has empty presentation fields: %+v", p.Slug, p)
		}
	}
}

func TestAllSorted(t *testing.T) {
	all := All()
	for i := 1; i < len(all); i++ {
		if all[i-1].Slug >= all[i].Slug {
			t.Errorf("All() not sorted at %q >= %q", all[i-1].Slug, all[i].Slug)
		}
	}
}

func TestCLITransportsLinkInstallDocs(t *testing.T) {
	re := regexp.MustCompile(`^CLI \(\[[a-z0-9-]+\]\(https://[^)\s]+\)\)$`)
	for _, p := range providers {
		if strings.Contains(p.Transport, "CLI") && !re.MatchString(p.Transport) {
			t.Errorf("provider %q CLI transport %q must link official install docs or repo: want CLI ([<bin>](https://...))",
				p.Slug, p.Transport)
		}
	}
}
