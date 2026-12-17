package domain

import (
	"fmt"
	"time"

	"hop.top/kit/go/runtime/domain"
)

// Compile-time check: Pod implements domain.Entity.
var _ domain.Entity = Pod{}

// PodStatus represents the lifecycle state of a pod.
type PodStatus int

const (
	StatusProvisioning PodStatus = iota
	StatusRunning
	StatusStopped
	StatusDestroyed
)

var podStatusNames = [...]string{
	"provisioning",
	"running",
	"stopped",
	"destroyed",
}

func (s PodStatus) String() string {
	if int(s) >= 0 && int(s) < len(podStatusNames) {
		return podStatusNames[s]
	}
	return fmt.Sprintf("PodStatus(%d)", s)
}

// ParsePodStatus parses a string into a PodStatus.
func ParsePodStatus(s string) (PodStatus, error) {
	for i, name := range podStatusNames {
		if name == s {
			return PodStatus(i), nil
		}
	}
	return 0, fmt.Errorf("unknown pod status: %q", s)
}

// PodProvider identifies the compute backend.
type PodProvider int

const (
	ProviderSkyPilot PodProvider = iota
	ProviderSSH
	ProviderMock
	ProviderDaytona
	ProviderE2B
	ProviderDocker
	ProviderDigitalOcean
	ProviderHetzner
	ProviderGCP
	ProviderAWS
	ProviderRunloop
	ProviderSprites
	ProviderRunpod
	ProviderModal
	ProviderExeDev
	ProviderOpenShell
)

var podProviderNames = [...]string{
	"skypilot",
	"ssh",
	"mock",
	"daytona",
	"e2b",
	"docker",
	"digitalocean",
	"hetzner",
	"gcp",
	"aws",
	"runloop",
	"sprites",
	"runpod",
	"modal",
	"exedev",
	"openshell",
}

func (p PodProvider) String() string {
	if int(p) >= 0 && int(p) < len(podProviderNames) {
		return podProviderNames[p]
	}
	return fmt.Sprintf("PodProvider(%d)", p)
}

// ParsePodProvider parses a string into a PodProvider.
func ParsePodProvider(s string) (PodProvider, error) {
	for i, name := range podProviderNames {
		if name == s {
			return PodProvider(i), nil
		}
	}
	return 0, fmt.Errorf("unknown pod provider: %q", s)
}

// GPUSpec describes GPU requirements.
type GPUSpec struct {
	Type  string
	Count int
}

// MountSpec describes a storage mount.
type MountSpec struct {
	Source string
	Target string
	FSType string
}

// PodSpec defines the desired configuration for a new pod.
type PodSpec struct {
	Provider PodProvider
	Name     string
	GPUs     GPUSpec
	CPU      int    // Number of vCPUs
	RAM      int    // RAM in GB
	Disk     int    // Disk size in GB
	Image    string // OS image or container image
	// Region selects a provider-specific region (e.g. gcp
	// "us-central1", hetzner "fsn1"). Empty means provider
	// default; populated values surface in policy CEL via
	// resource.fields.Region for cross-region-launch rules.
	Region string
	// Tags are user-supplied metadata visible to policy CEL
	// via resource.fields.Tags. Used for environment gating
	// (e.g. payload.entity.tags includes "prod"). Pod's
	// existing Metadata map is provider-set; Tags is the
	// caller-controlled equivalent.
	Tags      []string
	Storage   []MountSpec
	EnvVars   map[string]string
	VLLMBuild string
	// ComputerUse declares the pod carries a virtual display an
	// agent can drive and a viewer can watch view-only. Declared
	// at create time; not every provider can host one.
	ComputerUse bool
	// Supervisor opts the pod in to the session supervisor
	// lifecycle: start brings it up after the adapter start, stop
	// brings it down before the adapter stop, destroy releases its
	// local state. Off by default; devcontainer runtime only.
	Supervisor bool `json:"Supervisor,omitempty"`
	Overrides  map[string]any
	// Placement is provider-neutral placement and connection;
	// see Placement. Nil = provider defaults.
	Placement *Placement `json:"Placement,omitempty"`
}

// Pod is the core domain entity.
type Pod struct {
	ID          string
	Name        string
	Spec        PodSpec
	Status      PodStatus
	Active      bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
	DestroyedAt *time.Time
	Metadata    map[string]string
}

// GetID implements domain.Entity.
func (p Pod) GetID() string { return p.ID }

// DestroyOpts controls pod destruction behavior.
type DestroyOpts struct {
	Force       bool
	KeepStorage bool
}

// PodQuery extends domain.Query with pod-specific filters.
type PodQuery struct {
	domain.Query
	Provider *PodProvider
	GPUType  *string
	Status   *PodStatus
}
