package naming

import (
	"math/rand/v2"
	"strings"
	"testing"
)

func seedNamer(t *testing.T) *Namer {
	t.Helper()
	reg := NewDictRegistry(t.TempDir())
	rng := rand.New(rand.NewPCG(42, 0))
	return NewNamer(reg, rng)
}

func TestNamer_Generate_NameOnly(t *testing.T) {
	n := seedNamer(t)
	name, err := n.Generate("nato", "%name%", NameContext{})
	if err != nil {
		t.Fatalf("Generate error: %v", err)
	}
	if name == "" {
		t.Fatal("Generate returned empty name")
	}
	// Should be a NATO word.
	dict, _ := n.registry.Get("nato")
	found := false
	for _, w := range dict.Words {
		if w == name {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("name %q not in nato dictionary", name)
	}
}

func TestNamer_Generate_Deterministic(t *testing.T) {
	// Two namers with same seed should produce same output.
	reg := NewDictRegistry(t.TempDir())
	n1 := NewNamer(reg, rand.New(rand.NewPCG(99, 0)))
	n2 := NewNamer(reg, rand.New(rand.NewPCG(99, 0)))
	ctx := NameContext{}
	name1, _ := n1.Generate("docker", "%name%", ctx)
	name2, _ := n2.Generate("docker", "%name%", ctx)
	if name1 != name2 {
		t.Errorf("determinism failed: %q != %q",
			name1, name2)
	}
}

func TestNamer_Generate_EmptyFormat(t *testing.T) {
	n := seedNamer(t)
	name, err := n.Generate("nato", "", NameContext{})
	if err != nil {
		t.Fatalf("Generate error: %v", err)
	}
	if name == "" {
		t.Fatal("empty format should default to %%name%%")
	}
}

func TestNamer_Generate_MultiToken(t *testing.T) {
	n := seedNamer(t)
	ctx := NameContext{
		Provider: "lambda",
		GPU:      "h100",
		NGPUs:    2,
	}
	name, err := n.Generate(
		"nato", "%name%-%provider%-%gpus%", ctx)
	if err != nil {
		t.Fatalf("Generate error: %v", err)
	}
	parts := strings.Split(name, "-")
	if len(parts) < 3 {
		t.Fatalf("expected 3+ parts, got %d: %q",
			len(parts), name)
	}
	// Last part should be h100x2.
	if !strings.Contains(name, "h100x2") {
		t.Errorf("expected h100x2 in name %q", name)
	}
	if !strings.Contains(name, "lambda") {
		t.Errorf("expected lambda in name %q", name)
	}
}

func TestNamer_Generate_UnknownToken(t *testing.T) {
	n := seedNamer(t)
	name, err := n.Generate(
		"nato", "%name%-%bogus%", NameContext{})
	if err != nil {
		t.Fatalf("Generate error: %v", err)
	}
	if !strings.Contains(name, "%bogus%") {
		t.Errorf("unknown token should pass through: %q",
			name)
	}
}

func TestNamer_Generate_ContextTokens(t *testing.T) {
	n := seedNamer(t)
	ctx := NameContext{
		Provider: "aws",
		Region:   "us-east-1",
		Zone:     "us-east-1a",
		GPU:      "a100",
		VRAM:     80,
		NGPUs:    4,
		Image:    "registry.io/vllm/vllm-openai:latest",
		Build:    "nightly",
		OS:       "linux",
		Arch:     "amd64",
	}
	tests := []struct {
		token string
		want  string
	}{
		{"%provider%", "aws"},
		{"%region%", "us-east-1"},
		{"%zone%", "us-east-1a"},
		{"%gpu%", "a100"},
		{"%vram%", "80"},
		{"%ngpu%", "4"},
		{"%gpus%", "a100x4"},
		{"%image%", "vllm-openai"},
		{"%build%", "nightly"},
		{"%os%", "linux"},
		{"%arch%", "amd64"},
	}
	for _, tt := range tests {
		t.Run(tt.token, func(t *testing.T) {
			name, err := n.Generate(
				"nato", tt.token, ctx)
			if err != nil {
				t.Fatalf("error: %v", err)
			}
			if name != tt.want {
				t.Errorf("got %q, want %q", name, tt.want)
			}
		})
	}
}

func TestNamer_Generate_DateTimeTokens(t *testing.T) {
	n := seedNamer(t)
	name, err := n.Generate(
		"nato", "%date%", NameContext{})
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	// Should be 8 digits (YYYYMMDD).
	if len(name) != 8 {
		t.Errorf("%%date%% = %q, want 8 chars", name)
	}
	name, err = n.Generate("nato", "%time%", NameContext{})
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	// Should be 4 digits (HHMM).
	if len(name) != 4 {
		t.Errorf("%%time%% = %q, want 4 chars", name)
	}
}

func TestNamer_Generate_SeqIncreases(t *testing.T) {
	n := seedNamer(t)
	ctx := NameContext{}
	s1, _ := n.Generate("nato", "%seq%", ctx)
	s2, _ := n.Generate("nato", "%seq%", ctx)
	if s1 == s2 {
		t.Errorf("%%seq%% should increase: %q == %q",
			s1, s2)
	}
}

func TestNamer_Generate_RandToken(t *testing.T) {
	n := seedNamer(t)
	name, err := n.Generate(
		"nato", "%rand%", NameContext{})
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if len(name) != 4 {
		t.Errorf("%%rand%% = %q, want 4 hex chars", name)
	}
}

func TestNamer_Generate_UserHostTokens(t *testing.T) {
	n := seedNamer(t)
	ctx := NameContext{}
	user, err := n.Generate("nato", "%user%", ctx)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if user == "" || user == "%user%" {
		t.Errorf("%%user%% should resolve: got %q", user)
	}
	host, err := n.Generate("nato", "%host%", ctx)
	if err != nil {
		t.Fatalf("error: %v", err)
	}
	if host == "" || host == "%host%" {
		t.Errorf("%%host%% should resolve: got %q", host)
	}
}

func TestNamer_Generate_EmptyCtxDefaults(t *testing.T) {
	n := seedNamer(t)
	ctx := NameContext{}
	tests := []struct {
		token string
		want  string
	}{
		{"%provider%", "unknown"},
		{"%region%", "unknown"},
		{"%zone%", "unknown"},
		{"%gpu%", "unknown"},
		{"%vram%", "0"},
		{"%ngpu%", "0"},
		{"%image%", "noimage"},
		{"%build%", "unknown"},
	}
	for _, tt := range tests {
		t.Run(tt.token, func(t *testing.T) {
			name, err := n.Generate(
				"nato", tt.token, ctx)
			if err != nil {
				t.Fatalf("error: %v", err)
			}
			if name != tt.want {
				t.Errorf("got %q, want %q", name, tt.want)
			}
		})
	}
}

func TestTokenRE(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"hello", "hello"},
		{"%a%", "A"},
		{"%a%-%b%", "A-B"},
		{"pre-%a%-mid-%b%-post", "pre-A-mid-B-post"},
		{"%unknown%", "?"},
		{"no-tokens-here", "no-tokens-here"},
		{"trailing-%a", "trailing-%a"},
		{"%", "%"},
	}
	fn := func(token string) string {
		switch token {
		case "a":
			return "A"
		case "b":
			return "B"
		default:
			return "?"
		}
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got := tokenRE(tt.input, fn)
			if got != tt.want {
				t.Errorf("tokenRE(%q) = %q, want %q",
					tt.input, got, tt.want)
			}
		})
	}
}

func TestNamer_Generate_GPUsVariants(t *testing.T) {
	n := seedNamer(t)
	// Single GPU.
	name, _ := n.Generate("nato", "%gpus%",
		NameContext{GPU: "a100", NGPUs: 1})
	if name != "a100" {
		t.Errorf("single gpu: got %q, want a100", name)
	}
	// No GPU.
	name, _ = n.Generate("nato", "%gpus%", NameContext{})
	if name != "nogpu" {
		t.Errorf("no gpu: got %q, want nogpu", name)
	}
}

func TestNamer_Generate_ImageBasename(t *testing.T) {
	n := seedNamer(t)
	tests := []struct {
		image string
		want  string
	}{
		{"registry.io/org/myimage:v1", "myimage"},
		{"simple-image", "simple-image"},
		{"org/repo:latest", "repo"},
		{"", "noimage"},
	}
	for _, tt := range tests {
		t.Run(tt.image, func(t *testing.T) {
			name, _ := n.Generate("nato", "%image%",
				NameContext{Image: tt.image})
			if name != tt.want {
				t.Errorf("got %q, want %q", name, tt.want)
			}
		})
	}
}
