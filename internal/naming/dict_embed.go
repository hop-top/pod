package naming

import (
	"embed"
	"fmt"
	"strings"
)

//go:embed dicts/*.txt
var dictsFS embed.FS

// builtinDicts maps dictionary name to the embedded filename.
var builtinDicts = map[string]string{
	"docker":    "dicts/docker.txt",
	"nato":      "dicts/nato.txt",
	"pokemon":   "dicts/pokemon.txt",
	"sci":       "dicts/sci.txt",
	"norse":     "dicts/norse.txt",
	"celestial": "dicts/celestial.txt",
	"elements":  "dicts/elements.txt",
}

// BuiltinNames returns the names of all builtin dictionaries.
func BuiltinNames() []string {
	names := make([]string, 0, len(builtinDicts))
	for k := range builtinDicts {
		names = append(names, k)
	}
	return names
}

// loadBuiltin reads and parses an embedded dictionary file.
func loadBuiltin(name string) ([]string, error) {
	path, ok := builtinDicts[name]
	if !ok {
		return nil, fmt.Errorf(
			"unknown builtin dictionary: %q", name)
	}
	data, err := dictsFS.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf(
			"read embedded dict %q: %w", name, err)
	}
	return parseReader(strings.NewReader(string(data)))
}
