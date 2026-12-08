// Package meta is the single source of truth for provider
// presentation: display names and the descriptive columns the
// docs render. Doc surfaces are generated from this table
// (internal/tools/providersmd + cog markers); tests/docsync pins
// the remaining hand-written surfaces to it.
package meta

import "sort"

// Provider describes one compute backend for presentation.
type Provider struct {
	Slug      string // enum name from internal/domain
	Display   string // name docs render
	Diagram   string // README diagram label; Display when empty
	Transport string // README table: how pod talks to it
	Purpose   string // README table: what it provisions
	Status    string // README table: maturity
}

// DiagramLabel returns the label the README diagram uses.
func (p Provider) DiagramLabel() string {
	if p.Diagram != "" {
		return p.Diagram
	}
	return p.Display
}

var providers = []Provider{
	{"aws", "AWS", "AWS (aws-cli)", "CLI (aws)", "EC2 instance management", "v1"},
	{"daytona", "Daytona", "", "CLI shell-out", "Persistent dev environments", "v1"},
	{"digitalocean", "DigitalOcean", "", "CLI (doctl)", "Droplet provisioning", "v1"},
	{"docker", "Docker", "", "CLI shell-out", "Local container lifecycle", "v1"},
	{"e2b", "E2B", "", "Go SDK / HTTP", "Ephemeral sandboxed execution", "v1"},
	{"exedev", "exe.dev", "", "HTTP + SSH", "Persistent agent VMs", "v1"},
	{"gcp", "GCP", "GCP (gcloud)", "CLI (gcloud)", "Compute Engine instances", "v1"},
	{"hetzner", "Hetzner", "", "CLI (hcloud)", "Cloud server lifecycle", "v1"},
	{"mock", "Mock", "", "In-memory", "Testing, CI, demos", "v1"},
	{"modal", "Modal", "", "Go SDK (gRPC)", "Serverless sandboxes", "v1"},
	{"openshell", "OpenShell", "", "CLI shell-out", "Policy-enforced agent sandboxes", "v1"},
	{"runloop", "Runloop", "", "HTTP API", "Suspendable devboxes", "v1"},
	{"runpod", "Runpod", "", "HTTP API", "GPU cloud pods", "v1"},
	{"skypilot", "SkyPilot", "", "CLI shell-out", "Multi-cloud GPU orchestration", "v1"},
	{"sprites", "Sprites", "", "REST + Go SDK", "Fly.io-backed agent sandboxes", "v1"},
	{"ssh", "SSH-only", "", "SSH", "BYO machine", "v1"},
}

// All returns every provider, sorted alphabetically by slug.
func All() []Provider {
	out := make([]Provider, len(providers))
	copy(out, providers)
	sort.Slice(out, func(i, j int) bool {
		return out[i].Slug < out[j].Slug
	})
	return out
}

// Display returns the display name for an enum slug, empty when
// unknown.
func Display(slug string) string {
	for _, p := range providers {
		if p.Slug == slug {
			return p.Display
		}
	}
	return ""
}
