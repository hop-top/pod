// Package naming provides dictionary-driven pod name generation.
//
// Dictionaries are word lists (one word per line, UTF-8, # comments).
// Seven builtin dictionaries are embedded at compile time; users can
// install additional dictionaries from URLs or gh: shorthand.
package naming

import (
	"bufio"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
)

// Dictionary holds a named word list.
type Dictionary struct {
	Name    string
	Builtin bool
	Words   []string
	Path    string // empty for builtins
}

// DictRegistry manages builtin and user-installed dictionaries.
type DictRegistry struct {
	dataDir string // XDG data dir for user dicts
}

// NewDictRegistry creates a registry backed by the given data
// directory for user-installed dictionaries.
func NewDictRegistry(dataDir string) *DictRegistry {
	return &DictRegistry{dataDir: dataDir}
}

// DefaultDataDir returns the default XDG data directory for pod
// dictionaries (~/.local/share/pod/dicts/).
func DefaultDataDir() (string, error) {
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("home dir: %w", err)
		}
		base = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(base, "pod", "dicts"), nil
}

// List returns all available dictionaries (builtin + user).
func (r *DictRegistry) List() ([]Dictionary, error) {
	var dicts []Dictionary
	// Builtins.
	for name := range builtinDicts {
		words, err := loadBuiltin(name)
		if err != nil {
			return nil, err
		}
		dicts = append(dicts, Dictionary{
			Name:    name,
			Builtin: true,
			Words:   words,
		})
	}
	// User dicts from data dir.
	userDicts, err := r.listUserDicts()
	if err != nil {
		return nil, err
	}
	dicts = append(dicts, userDicts...)
	return dicts, nil
}

// Get loads a dictionary by name, checking builtins first, then
// user-installed.
func (r *DictRegistry) Get(name string) (*Dictionary, error) {
	// Try builtin.
	if _, ok := builtinDicts[name]; ok {
		words, err := loadBuiltin(name)
		if err != nil {
			return nil, err
		}
		return &Dictionary{
			Name:    name,
			Builtin: true,
			Words:   words,
		}, nil
	}
	// Try user dict.
	path := filepath.Join(r.dataDir, name+".txt")
	words, err := parseFile(path)
	if err != nil {
		return nil, fmt.Errorf("dictionary %q not found: %w",
			name, err)
	}
	return &Dictionary{
		Name:  name,
		Words: words,
		Path:  path,
	}, nil
}

// Add installs a dictionary from raw content. The name is derived
// from the provided name parameter.
func (r *DictRegistry) Add(name string, content io.Reader) (
	*Dictionary, error,
) {
	words, err := parseReader(content)
	if err != nil {
		return nil, fmt.Errorf("parse dictionary: %w", err)
	}
	if len(words) == 0 {
		return nil, fmt.Errorf(
			"dictionary %q has no words after parsing", name)
	}
	// Write to data dir.
	if err := os.MkdirAll(r.dataDir, 0o750); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	path := filepath.Join(r.dataDir, name+".txt")
	f, err := os.Create(path)
	if err != nil {
		return nil, fmt.Errorf("create dict file: %w", err)
	}
	for _, w := range words {
		if _, err := fmt.Fprintln(f, w); err != nil {
			f.Close()
			return nil, fmt.Errorf(
				"write dict file: %w", err)
		}
	}
	if err := f.Close(); err != nil {
		return nil, fmt.Errorf(
			"close dict file: %w", err)
	}
	return &Dictionary{
		Name:  name,
		Words: words,
		Path:  path,
	}, nil
}

// Remove deletes a user-installed dictionary. Refuses to remove
// builtins.
func (r *DictRegistry) Remove(name string) error {
	if _, ok := builtinDicts[name]; ok {
		return fmt.Errorf(
			"cannot remove builtin dictionary %q", name)
	}
	path := filepath.Join(r.dataDir, name+".txt")
	if err := os.Remove(path); err != nil {
		return fmt.Errorf(
			"remove dictionary %q: %w", name, err)
	}
	return nil
}

// Preview returns n random words from the named dictionary.
func (r *DictRegistry) Preview(name string, n int) (
	[]string, error,
) {
	dict, err := r.Get(name)
	if err != nil {
		return nil, err
	}
	if n <= 0 || n > len(dict.Words) {
		n = len(dict.Words)
	}
	perm := rand.Perm(len(dict.Words))
	result := make([]string, n)
	for i := 0; i < n; i++ {
		result[i] = dict.Words[perm[i]]
	}
	return result, nil
}

// listUserDicts scans the data directory for .txt files.
func (r *DictRegistry) listUserDicts() ([]Dictionary, error) {
	entries, err := os.ReadDir(r.dataDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read data dir: %w", err)
	}
	var dicts []Dictionary
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".txt") {
			continue
		}
		name := strings.TrimSuffix(e.Name(), ".txt")
		if _, ok := builtinDicts[name]; ok {
			continue // skip shadowed builtins
		}
		path := filepath.Join(r.dataDir, e.Name())
		words, err := parseFile(path)
		if err != nil {
			continue
		}
		dicts = append(dicts, Dictionary{
			Name:  name,
			Words: words,
			Path:  path,
		})
	}
	return dicts, nil
}

// parseFile reads a dictionary file and returns the word list.
func parseFile(path string) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return parseReader(f)
}

// parseReader extracts words from a reader, stripping comments
// and blank lines.
func parseReader(r io.Reader) ([]string, error) {
	var words []string
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		words = append(words, line)
	}
	return words, sc.Err()
}

// ResolveGHShorthand expands gh:owner/repo/path to a raw
// GitHub content URL.
func ResolveGHShorthand(ref string) (string, error) {
	if !strings.HasPrefix(ref, "gh:") {
		return ref, nil
	}
	parts := strings.SplitN(ref[3:], "/", 3)
	if len(parts) < 3 {
		return "", fmt.Errorf(
			"invalid gh: shorthand %q: "+
				"expected gh:owner/repo/path", ref)
	}
	return fmt.Sprintf(
		"https://raw.githubusercontent.com/%s/%s/main/%s",
		parts[0], parts[1], parts[2],
	), nil
}
