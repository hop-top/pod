package sync

import (
	"testing"
)

func TestMergeExcludes_DefaultsIncluded(t *testing.T) {
	got := mergeExcludes(nil)
	if len(got) != len(DefaultExcludes) {
		t.Errorf(
			"len = %d; want %d",
			len(got), len(DefaultExcludes),
		)
	}
	for _, d := range DefaultExcludes {
		found := false
		for _, g := range got {
			if g == d {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("missing default exclude %q", d)
		}
	}
}

func TestMergeExcludes_Dedup(t *testing.T) {
	got := mergeExcludes([]string{".git", "*.log"})
	count := 0
	for _, g := range got {
		if g == ".git" {
			count++
		}
	}
	if count != 1 {
		t.Errorf(".git appears %d times; want 1", count)
	}
}

func TestMergeExcludes_UserAppended(t *testing.T) {
	got := mergeExcludes([]string{"*.log", "tmp/"})
	found := map[string]bool{}
	for _, g := range got {
		found[g] = true
	}
	if !found["*.log"] {
		t.Error("missing *.log")
	}
	if !found["tmp/"] {
		t.Error("missing tmp/")
	}
}

func TestExcludeArgs(t *testing.T) {
	args := excludeArgs([]string{".git", "*.pyc"})
	want := []string{
		"--exclude", ".git",
		"--exclude", "*.pyc",
	}
	if len(args) != len(want) {
		t.Fatalf("len = %d; want %d", len(args), len(want))
	}
	for i, a := range args {
		if a != want[i] {
			t.Errorf("args[%d] = %q; want %q", i, a, want[i])
		}
	}
}
