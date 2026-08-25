// Command providersmd renders provider-list doc fragments from
// internal/adapter/meta. Invoked by the cog markers embedded in
// README.md, docs/configuration.md, and docs/pod/cli-reference.md
// (see `make docs-gen`); never run in production paths.
package main

import (
	"fmt"
	"os"
	"strings"

	"hop.top/pod/internal/adapter/meta"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: providersmd diagram|table|config-list|cli-providers")
		os.Exit(2)
	}
	switch os.Args[1] {
	case "diagram":
		diagram()
	case "table":
		table()
	case "config-list":
		configList()
	case "cli-providers":
		cliProviders()
	default:
		fmt.Fprintf(os.Stderr, "unknown fragment %q\n", os.Args[1])
		os.Exit(2)
	}
}

func diagram() {
	all := meta.All()
	fmt.Println("```text")
	fmt.Println("CLI ──→ PodService (domain.Service[Pod]) ──→ Adapter")
	for i, p := range all {
		branch := "├─"
		if i == len(all)-1 {
			branch = "└─"
		}
		fmt.Printf(" │                                            %s %s\n",
			branch, p.DiagramLabel())
	}
	fmt.Println("```")
}

func table() {
	fmt.Println("| Adapter | Transport | Purpose | Status |")
	fmt.Println("|---------|-----------|---------|--------|")
	for _, p := range meta.All() {
		fmt.Printf("| %s | %s | %s | %s |\n",
			p.Display, p.Transport, p.Purpose, p.Status)
	}
}

// configList emits the validation bullet for docs/configuration.md,
// wrapped under the repo's 100-column markdownlint limit.
func configList() {
	var names []string
	for _, p := range meta.All() {
		names = append(names, "`"+p.Slug+"`")
	}
	words := append(
		[]string{"-", "Provider", "must", "be", "one", "of:"},
		strings.Split(strings.Join(names, ", "), " ")...,
	)
	line := ""
	for _, w := range words {
		next := w
		if line != "" {
			next = line + " " + w
		}
		if len(next) > 72 {
			fmt.Println(line)
			line = "  " + w
			continue
		}
		line = next
	}
	fmt.Println(line)
}

// cliProviders emits the value list referenced by the --provider
// row in docs/pod/cli-reference.md, wrapped under the repo's
// 100-column markdownlint limit.
func cliProviders() {
	line := "Providers:"
	for i, p := range meta.All() {
		w := "`" + p.Slug + "`,"
		if i == len(meta.All())-1 {
			w = "`" + p.Slug + "`."
		}
		if len(line)+1+len(w) > 72 {
			fmt.Println(line)
			line = w
			continue
		}
		line += " " + w
	}
	fmt.Println(line)
}
