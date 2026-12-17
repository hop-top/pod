// Package spec handles pod.yaml spec file loading and
// flag-over-YAML merging. Flags always win.
package spec

import (
	"fmt"
	"os"

	"gopkg.in/yaml.v3"

	"hop.top/pod/internal/domain"
)

// File is the YAML structure of a pod.yaml file.
type File struct {
	Name        string            `yaml:"name,omitempty"`
	Provider    string            `yaml:"provider,omitempty"`
	Image       string            `yaml:"image,omitempty"`
	Region      string            `yaml:"region,omitempty"`
	Tags        []string          `yaml:"tags,omitempty"`
	GPU         gpuYAML           `yaml:"gpu,omitempty"`
	Storage     []mountYAML       `yaml:"storage,omitempty"`
	Env         map[string]string `yaml:"env,omitempty"`
	VLLMBuild   string            `yaml:"vllm_build,omitempty"`
	ComputerUse bool              `yaml:"computer_use,omitempty"`
	Supervisor  bool              `yaml:"supervisor,omitempty"`
	Overrides   map[string]any    `yaml:"overrides,omitempty"`
	Placement   *domain.Placement `yaml:"placement,omitempty"`
}

type gpuYAML struct {
	Type  string `yaml:"type,omitempty"`
	Count int    `yaml:"count,omitempty"`
}

type mountYAML struct {
	Source string `yaml:"source"`
	Target string `yaml:"target"`
	FSType string `yaml:"fstype,omitempty"`
}

// LoadResult holds the parsed spec and metadata about which
// fields were explicitly set in the YAML file.
type LoadResult struct {
	Spec        *domain.PodSpec
	ProviderSet bool
}

// Load reads a pod.yaml from path and converts to PodSpec.
func Load(path string) (*LoadResult, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read spec file: %w", err)
	}

	var f File
	if err := yaml.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("parse spec file: %w", err)
	}

	s, err := toSpec(&f)
	if err != nil {
		return nil, err
	}
	return &LoadResult{
		Spec:        s,
		ProviderSet: f.Provider != "",
	}, nil
}

// toSpec converts a parsed YAML file to a domain PodSpec.
func toSpec(f *File) (*domain.PodSpec, error) {
	spec := &domain.PodSpec{
		Name:        f.Name,
		Image:       f.Image,
		Region:      f.Region,
		Tags:        append([]string(nil), f.Tags...),
		VLLMBuild:   f.VLLMBuild,
		ComputerUse: f.ComputerUse,
		Supervisor:  f.Supervisor,
		EnvVars:     f.Env,
		Overrides:   f.Overrides,
		Placement:   f.Placement,
		GPUs: domain.GPUSpec{
			Type:  f.GPU.Type,
			Count: f.GPU.Count,
		},
	}

	if err := f.Placement.Validate(); err != nil {
		return nil, fmt.Errorf("spec file: %w", err)
	}

	if f.Provider != "" {
		p, err := domain.ParsePodProvider(f.Provider)
		if err != nil {
			return nil, fmt.Errorf("spec file: %w", err)
		}
		spec.Provider = p
	}

	for _, m := range f.Storage {
		spec.Storage = append(spec.Storage, domain.MountSpec{
			Source: m.Source,
			Target: m.Target,
			FSType: m.FSType,
		})
	}

	return spec, nil
}

// Merge overlays CLI flag values onto a base spec. Non-zero
// flag values override the corresponding spec field.
func Merge(base *domain.PodSpec, flags *domain.PodSpec) {
	if flags == nil || base == nil {
		return
	}
	if flags.Name != "" {
		base.Name = flags.Name
	}
	if flags.Image != "" {
		base.Image = flags.Image
	}
	if flags.Region != "" {
		base.Region = flags.Region
	}
	if len(flags.Tags) > 0 {
		base.Tags = append([]string(nil), flags.Tags...)
	}
	if flags.GPUs.Type != "" {
		base.GPUs.Type = flags.GPUs.Type
	}
	if flags.GPUs.Count > 0 {
		base.GPUs.Count = flags.GPUs.Count
	}
	if flags.VLLMBuild != "" {
		base.VLLMBuild = flags.VLLMBuild
	}
	// Opt-in capability: only a set flag overrides. An unset
	// flag is the zero value and must not clear a spec file
	// that already asked for it.
	if flags.ComputerUse {
		base.ComputerUse = true
	}
	if flags.Supervisor {
		base.Supervisor = true
	}
	if len(flags.Storage) > 0 {
		base.Storage = flags.Storage
	}
	if len(flags.EnvVars) > 0 {
		if base.EnvVars == nil {
			base.EnvVars = make(map[string]string)
		}
		for k, v := range flags.EnvVars {
			base.EnvVars[k] = v
		}
	}
}
