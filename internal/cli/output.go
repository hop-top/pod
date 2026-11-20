package cli

import (
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/domain"
)

// podRow is the table/json/yaml serialisation for pod list.
type podRow struct {
	Name     string `table:"NAME"     json:"name"     yaml:"name"`
	Provider string `table:"PROVIDER" json:"provider" yaml:"provider"`
	GPU      string `table:"GPU"      json:"gpu"      yaml:"gpu"`
	Status   string `table:"STATUS"   json:"status"   yaml:"status"`
	Active   string `table:"ACTIVE"   json:"active"   yaml:"active"`
}

// podDetail is the full detail view for pod show.
//
// ComputerUse is always present so a consumer can tell "off" from
// "this pod predates the field". ViewURL appears only while a display
// stack is live: `show` reports it and opens nothing (ADR-014).
type podDetail struct {
	Name        string            `table:"NAME"      json:"name"      yaml:"name"`
	ID          string            `table:"ID"        json:"id"        yaml:"id"`
	Provider    string            `table:"PROVIDER"  json:"provider"  yaml:"provider"`
	Status      string            `table:"STATUS"    json:"status"    yaml:"status"`
	Active      string            `table:"ACTIVE"    json:"active"    yaml:"active"`
	Image       string            `table:"-"         json:"image"     yaml:"image"`
	GPU         string            `table:"-"         json:"gpu"       yaml:"gpu"`
	GPUCount    int               `table:"-"         json:"gpu_count" yaml:"gpu_count"`
	VLLMBuild   string            `table:"-"         json:"vllm_build" yaml:"vllm_build"`
	ComputerUse string            `table:"-"         json:"computer_use" yaml:"computer_use"`
	ViewURL     string            `table:"-"         json:"view_url,omitempty" yaml:"view_url,omitempty"`
	Supervisor  *supervisorBrief  `table:"-"         json:"supervisor,omitempty" yaml:"supervisor,omitempty"`
	CreatedAt   string            `table:"-"         json:"created_at" yaml:"created_at"`
	UpdatedAt   string            `table:"-"         json:"updated_at" yaml:"updated_at"`
	Metadata    map[string]string `table:"-"         json:"metadata,omitempty" yaml:"metadata,omitempty"`
}

// podWide extends podRow with extra columns for --format wide.
type podWide struct {
	Name      string `table:"NAME"      json:"name"      yaml:"name"`
	ID        string `table:"ID"        json:"id"        yaml:"id"`
	Provider  string `table:"PROVIDER"  json:"provider"  yaml:"provider"`
	GPU       string `table:"GPU"       json:"gpu"       yaml:"gpu"`
	Status    string `table:"STATUS"    json:"status"    yaml:"status"`
	Active    string `table:"ACTIVE"    json:"active"    yaml:"active"`
	Image     string `table:"IMAGE"     json:"image"     yaml:"image"`
	CreatedAt string `table:"CREATED"   json:"created_at" yaml:"created_at"`
}

// renderPods renders a list of pods in the requested format. An
// empty result stays machine-parseable in json/yaml (empty array),
// and human-friendly prose is reserved for the table formats.
func renderPods(w io.Writer, format string, pods []domain.Pod) error {
	if len(pods) == 0 {
		switch format {
		case output.JSON, output.YAML:
			return output.Render(w, format, []podDetail{})
		default:
			fmt.Fprintln(w, "No pods found.")
			return nil
		}
	}

	switch format {
	case "wide":
		rows := make([]podWide, len(pods))
		for i, p := range pods {
			rows[i] = toPodWide(p)
		}
		return output.Render(w, output.Table, rows)
	case output.JSON, output.YAML:
		rows := make([]podDetail, len(pods))
		for i, p := range pods {
			rows[i] = toPodDetail(p)
		}
		return output.Render(w, format, rows)
	default:
		rows := make([]podRow, len(pods))
		for i, p := range pods {
			rows[i] = toPodRow(p)
		}
		return output.Render(w, output.Table, rows)
	}
}

// renderPod renders a single pod in the requested format.
func renderPod(w io.Writer, format string, p domain.Pod) error {
	return renderPodView(w, format, p, "", nil)
}

// renderPodView renders a single pod, reporting viewURL alongside the
// computer-use capability when a display stack is live. An empty
// viewURL omits the field entirely rather than showing a dead URL.
func renderPodView(
	w io.Writer, format string, p domain.Pod, viewURL string,
	sup *supervisorBrief,
) error {
	switch format {
	case "wide":
		return output.Render(w, output.Table, toPodWide(p))
	case output.JSON, output.YAML:
		return output.Render(w, format, toPodDetailView(p, viewURL, sup))
	default:
		return renderDetailTable(w, p, viewURL, sup)
	}
}

// renderDetailTable prints key-value pairs for a single pod.
func renderDetailTable(
	w io.Writer, p domain.Pod, viewURL string, sup *supervisorBrief,
) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	kv := func(k, v string) { fmt.Fprintf(tw, "%s\t%s\n", k, v) }

	kv("Name:", p.Name)
	kv("ID:", p.ID)
	kv("Provider:", p.Spec.Provider.String())
	kv("Status:", p.Status.String())
	kv("Active:", activeStr(p.Active))
	kv("Image:", p.Spec.Image)
	kv("GPU:", gpuStr(p.Spec.GPUs))
	kv("vLLM Build:", p.Spec.VLLMBuild)
	kv("computer-use:", onOffStr(p.Spec.ComputerUse))
	if viewURL != "" {
		kv("View URL:", viewURL)
	}
	if sup != nil {
		kv("supervisor:", supervisorLine(sup))
	}
	kv("Created:", p.CreatedAt.Format(time.RFC3339))
	kv("Updated:", p.UpdatedAt.Format(time.RFC3339))

	if len(p.Metadata) > 0 {
		kv("Metadata:", "")
		for mk, mv := range p.Metadata {
			kv("  "+mk+":", mv)
		}
	}
	return tw.Flush()
}

// renderSpec renders a PodSpec for dry-run display.
func renderSpec(w io.Writer, format string, spec domain.PodSpec) error {
	switch format {
	case output.JSON, output.YAML:
		return output.Render(w, format, spec)
	default:
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
		kv := func(k, v string) { fmt.Fprintf(tw, "%s\t%s\n", k, v) }
		kv("Name:", spec.Name)
		kv("Provider:", spec.Provider.String())
		kv("Image:", spec.Image)
		kv("GPU:", gpuStr(spec.GPUs))
		kv("vLLM Build:", spec.VLLMBuild)
		kv("computer-use:", onOffStr(spec.ComputerUse))
		if len(spec.EnvVars) > 0 {
			kv("Env:", "")
			for ek, ev := range spec.EnvVars {
				kv("  "+ek+":", ev)
			}
		}
		if len(spec.Storage) > 0 {
			kv("Storage:", "")
			for _, s := range spec.Storage {
				kv("  "+s.Source+":", s.Target)
			}
		}
		return tw.Flush()
	}
}

func toPodRow(p domain.Pod) podRow {
	return podRow{
		Name:     p.Name,
		Provider: p.Spec.Provider.String(),
		GPU:      gpuStr(p.Spec.GPUs),
		Status:   p.Status.String(),
		Active:   activeStr(p.Active),
	}
}

func toPodDetail(p domain.Pod) podDetail {
	return toPodDetailView(p, "", nil)
}

func toPodDetailView(
	p domain.Pod, viewURL string, sup *supervisorBrief,
) podDetail {
	return podDetail{
		Name:        p.Name,
		ID:          p.ID,
		Provider:    p.Spec.Provider.String(),
		Status:      p.Status.String(),
		Active:      activeStr(p.Active),
		Image:       p.Spec.Image,
		GPU:         gpuStr(p.Spec.GPUs),
		GPUCount:    p.Spec.GPUs.Count,
		VLLMBuild:   p.Spec.VLLMBuild,
		ComputerUse: onOffStr(p.Spec.ComputerUse),
		ViewURL:     viewURL,
		Supervisor:  sup,
		CreatedAt:   p.CreatedAt.Format(time.RFC3339),
		UpdatedAt:   p.UpdatedAt.Format(time.RFC3339),
		Metadata:    p.Metadata,
	}
}

func toPodWide(p domain.Pod) podWide {
	return podWide{
		Name:      p.Name,
		ID:        p.ID,
		Provider:  p.Spec.Provider.String(),
		GPU:       gpuStr(p.Spec.GPUs),
		Status:    p.Status.String(),
		Active:    activeStr(p.Active),
		Image:     p.Spec.Image,
		CreatedAt: p.CreatedAt.Format(time.RFC3339),
	}
}

func gpuStr(g domain.GPUSpec) string {
	if g.Type == "" {
		return "-"
	}
	if g.Count <= 1 {
		return g.Type
	}
	return fmt.Sprintf("%dx%s", g.Count, g.Type)
}

// onOffStr renders a capability flag the way ADR-014 specifies it be
// reported: "on" or "off", never a bare boolean.
func onOffStr(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

func activeStr(active bool) string {
	if active {
		return "*"
	}
	return ""
}
