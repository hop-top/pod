package naming

import (
	"fmt"
	"math/rand/v2"
	"strings"
)

// Namer generates pod names from a dictionary and format string.
type Namer struct {
	registry *DictRegistry
	rng      *rand.Rand // nil means use global rand
}

// NewNamer creates a Namer backed by the given registry.
// If rng is nil, the global PRNG is used.
func NewNamer(registry *DictRegistry, rng *rand.Rand) *Namer {
	return &Namer{registry: registry, rng: rng}
}

// Generate produces a name by resolving format tokens. The %name%
// token picks a random word from the named dictionary. All other
// tokens are resolved from ctx via the token resolver.
func (n *Namer) Generate(
	dictName, format string, ctx NameContext,
) (string, error) {
	if format == "" {
		format = "%name%"
	}

	resolve := tokenResolver(ctx)

	var dictErr error
	result := tokenRE(format, func(token string) string {
		if token == "name" {
			word, err := n.pickWord(dictName)
			if err != nil {
				dictErr = err
				return "%name%"
			}
			return word
		}
		return resolve(token)
	})

	if dictErr != nil {
		return "", fmt.Errorf(
			"resolve %%name%%: %w", dictErr)
	}
	return result, nil
}

// pickWord selects a random word from the named dictionary.
func (n *Namer) pickWord(dictName string) (string, error) {
	dict, err := n.registry.Get(dictName)
	if err != nil {
		return "", err
	}
	if len(dict.Words) == 0 {
		return "", fmt.Errorf(
			"dictionary %q is empty", dictName)
	}
	idx := n.intn(len(dict.Words))
	return dict.Words[idx], nil
}

// intn returns a random int in [0, max) using the Namer's RNG.
func (n *Namer) intn(max int) int {
	if n.rng != nil {
		return n.rng.IntN(max)
	}
	return rand.IntN(max)
}

// tokenRE finds %token% patterns in s and replaces each with
// the result of fn(token).
func tokenRE(s string, fn func(string) string) string {
	var b strings.Builder
	b.Grow(len(s))
	for {
		start := strings.Index(s, "%")
		if start < 0 {
			b.WriteString(s)
			break
		}
		end := strings.Index(s[start+1:], "%")
		if end < 0 {
			b.WriteString(s)
			break
		}
		end += start + 1
		token := s[start+1 : end]
		b.WriteString(s[:start])
		b.WriteString(fn(token))
		s = s[end+1:]
	}
	return b.String()
}
