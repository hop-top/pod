package naming

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/user"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// NameContext carries runtime state used by token resolvers.
type NameContext struct {
	Provider string
	Region   string
	Zone     string
	GPU      string
	VRAM     int
	NGPUs    int
	Image    string
	Build    string
	OS       string
	Arch     string
}

// seq is a process-scoped monotonic counter for %seq%.
var seq atomic.Uint64

// tokenResolver returns a function that resolves a single token
// using the given context. Unknown tokens pass through as literals.
func tokenResolver(ctx NameContext) func(string) string {
	resolvers := map[string]func() string{
		"seq":      resolveSeq,
		"rand":     resolveRand,
		"date":     resolveDate,
		"time":     resolveTime,
		"ts":       resolveTS,
		"user":     resolveUser,
		"host":     resolveHost,
		"provider": func() string { return fallback(ctx.Provider) },
		"region":   func() string { return fallback(ctx.Region) },
		"zone":     func() string { return fallback(ctx.Zone) },
		"gpu":      func() string { return fallback(ctx.GPU) },
		"gpus":     func() string { return resolveGPUs(ctx) },
		"vram":     func() string { return resolveVRAM(ctx) },
		"ngpu":     func() string { return resolveNGPU(ctx) },
		"image":    func() string { return resolveImage(ctx) },
		"build":    func() string { return fallback(ctx.Build) },
		"os":       func() string { return resolveOS(ctx) },
		"arch":     func() string { return resolveArch(ctx) },
	}

	return func(token string) string {
		if fn, ok := resolvers[token]; ok {
			return fn()
		}
		// Unknown token: pass through as literal.
		return "%" + token + "%"
	}
}

func resolveSeq() string {
	return strconv.FormatUint(seq.Add(1), 10)
}

func resolveRand() string {
	b := make([]byte, 2)
	if _, err := rand.Read(b); err != nil {
		// Fallback: crypto/rand unavailable (e.g. entropy
		// pool exhausted). Use static placeholder so callers
		// still get a usable name rather than crashing.
		return "0000"
	}
	return hex.EncodeToString(b)
}

func resolveDate() string {
	return time.Now().Format("20060102")
}

func resolveTime() string {
	return time.Now().Format("1504")
}

func resolveTS() string {
	return strconv.FormatInt(time.Now().Unix(), 10)
}

func resolveUser() string {
	u, err := user.Current()
	if err != nil {
		return "unknown"
	}
	return u.Username
}

func resolveHost() string {
	h, err := os.Hostname()
	if err != nil {
		return "unknown"
	}
	return h
}

func resolveGPUs(ctx NameContext) string {
	if ctx.GPU == "" {
		return "nogpu"
	}
	if ctx.NGPUs <= 1 {
		return ctx.GPU
	}
	return fmt.Sprintf("%sx%d", ctx.GPU, ctx.NGPUs)
}

func resolveVRAM(ctx NameContext) string {
	if ctx.VRAM <= 0 {
		return "0"
	}
	return strconv.Itoa(ctx.VRAM)
}

func resolveNGPU(ctx NameContext) string {
	return strconv.Itoa(ctx.NGPUs)
}

func resolveImage(ctx NameContext) string {
	img := ctx.Image
	if img == "" {
		return "noimage"
	}
	// Strip tag and registry prefix, keep basename.
	if i := strings.LastIndex(img, "/"); i >= 0 {
		img = img[i+1:]
	}
	if i := strings.Index(img, ":"); i >= 0 {
		img = img[:i]
	}
	return img
}

func resolveOS(ctx NameContext) string {
	if ctx.OS != "" {
		return ctx.OS
	}
	return runtime.GOOS
}

func resolveArch(ctx NameContext) string {
	if ctx.Arch != "" {
		return ctx.Arch
	}
	return runtime.GOARCH
}

func fallback(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}
