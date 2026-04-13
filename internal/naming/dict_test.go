package naming

import (
	"sort"
	"strings"
	"testing"
)

func TestBuiltinDicts_AllLoadable(t *testing.T) {
	for name := range builtinDicts {
		t.Run(name, func(t *testing.T) {
			words, err := loadBuiltin(name)
			if err != nil {
				t.Fatalf("loadBuiltin(%q) error: %v",
					name, err)
			}
			if len(words) == 0 {
				t.Errorf("builtin %q has 0 words", name)
			}
		})
	}
}

func TestBuiltinDicts_NoComments(t *testing.T) {
	for name := range builtinDicts {
		words, err := loadBuiltin(name)
		if err != nil {
			t.Fatalf("loadBuiltin(%q): %v", name, err)
		}
		for _, w := range words {
			if strings.HasPrefix(w, "#") {
				t.Errorf("%s: comment leaked: %q", name, w)
			}
			if strings.TrimSpace(w) == "" {
				t.Errorf("%s: blank word found", name)
			}
		}
	}
}

func TestBuiltinNames(t *testing.T) {
	names := BuiltinNames()
	if len(names) != 7 {
		t.Errorf("BuiltinNames() = %d, want 7", len(names))
	}
	sort.Strings(names)
	want := []string{
		"celestial", "docker", "elements", "nato",
		"norse", "pokemon", "sci",
	}
	for i, n := range want {
		if names[i] != n {
			t.Errorf("BuiltinNames()[%d] = %q, want %q",
				i, names[i], n)
		}
	}
}

func TestDictRegistry_ListIncludesBuiltins(t *testing.T) {
	reg := NewDictRegistry(t.TempDir())
	dicts, err := reg.List()
	if err != nil {
		t.Fatalf("List() error: %v", err)
	}
	if len(dicts) < 7 {
		t.Errorf("List() returned %d dicts, want >=7",
			len(dicts))
	}
	for _, d := range dicts {
		if !d.Builtin {
			continue
		}
		if len(d.Words) == 0 {
			t.Errorf("builtin %q has 0 words", d.Name)
		}
	}
}

func TestDictRegistry_Get_Builtin(t *testing.T) {
	reg := NewDictRegistry(t.TempDir())
	d, err := reg.Get("nato")
	if err != nil {
		t.Fatalf("Get(nato) error: %v", err)
	}
	if d.Name != "nato" {
		t.Errorf("Name = %q, want nato", d.Name)
	}
	if !d.Builtin {
		t.Error("expected Builtin=true")
	}
	if len(d.Words) != 26 {
		t.Errorf("nato dict has %d words, want 26",
			len(d.Words))
	}
}

func TestDictRegistry_Get_NotFound(t *testing.T) {
	reg := NewDictRegistry(t.TempDir())
	_, err := reg.Get("nonexistent")
	if err == nil {
		t.Fatal("Get(nonexistent) should return error")
	}
}

func TestDictRegistry_AddRemove(t *testing.T) {
	reg := NewDictRegistry(t.TempDir())
	content := strings.NewReader(
		"# test dict\nalpha\nbeta\ngamma\n")
	d, err := reg.Add("testdict", content)
	if err != nil {
		t.Fatalf("Add() error: %v", err)
	}
	if d.Name != "testdict" {
		t.Errorf("Name = %q, want testdict", d.Name)
	}
	if len(d.Words) != 3 {
		t.Errorf("Words count = %d, want 3", len(d.Words))
	}
	if d.Builtin {
		t.Error("user dict should not be Builtin")
	}

	// Should be retrievable.
	got, err := reg.Get("testdict")
	if err != nil {
		t.Fatalf("Get(testdict) error: %v", err)
	}
	if len(got.Words) != 3 {
		t.Errorf("Get words = %d, want 3", len(got.Words))
	}

	// Remove.
	if err := reg.Remove("testdict"); err != nil {
		t.Fatalf("Remove() error: %v", err)
	}
	_, err = reg.Get("testdict")
	if err == nil {
		t.Fatal("Get after Remove should fail")
	}
}

func TestDictRegistry_Add_Empty(t *testing.T) {
	reg := NewDictRegistry(t.TempDir())
	content := strings.NewReader("# only comments\n\n")
	_, err := reg.Add("empty", content)
	if err == nil {
		t.Fatal("Add(empty) should return error")
	}
}

func TestDictRegistry_Remove_Builtin(t *testing.T) {
	reg := NewDictRegistry(t.TempDir())
	err := reg.Remove("docker")
	if err == nil {
		t.Fatal("Remove(builtin) should return error")
	}
}

func TestDictRegistry_Preview(t *testing.T) {
	reg := NewDictRegistry(t.TempDir())
	words, err := reg.Preview("nato", 5)
	if err != nil {
		t.Fatalf("Preview() error: %v", err)
	}
	if len(words) != 5 {
		t.Errorf("Preview returned %d words, want 5",
			len(words))
	}
}

func TestDictRegistry_Preview_ExceedsLen(t *testing.T) {
	reg := NewDictRegistry(t.TempDir())
	words, err := reg.Preview("norse", 100)
	if err != nil {
		t.Fatalf("Preview() error: %v", err)
	}
	dict, _ := reg.Get("norse")
	if len(words) != len(dict.Words) {
		t.Errorf("Preview(100) = %d, want %d (dict size)",
			len(words), len(dict.Words))
	}
}

func TestResolveGHShorthand(t *testing.T) {
	tests := []struct {
		input string
		want  string
		err   bool
	}{
		{
			"gh:jadb/pod-dicts/cyberpunk.txt",
			"https://raw.githubusercontent.com/" +
				"jadb/pod-dicts/main/cyberpunk.txt",
			false,
		},
		{
			"https://example.com/dict.txt",
			"https://example.com/dict.txt",
			false,
		},
		{"gh:invalid", "", true},
		{"gh:only/two", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := ResolveGHShorthand(tt.input)
			if tt.err {
				if err == nil {
					t.Fatal("expected error")
				}
				return
			}
			if err != nil {
				t.Fatalf("error: %v", err)
			}
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestParseReader(t *testing.T) {
	input := "# comment\nfoo\n\nbar\n# another\nbaz\n"
	words, err := parseReader(strings.NewReader(input))
	if err != nil {
		t.Fatalf("parseReader error: %v", err)
	}
	if len(words) != 3 {
		t.Fatalf("got %d words, want 3", len(words))
	}
	want := []string{"foo", "bar", "baz"}
	for i, w := range want {
		if words[i] != w {
			t.Errorf("word[%d] = %q, want %q",
				i, words[i], w)
		}
	}
}
