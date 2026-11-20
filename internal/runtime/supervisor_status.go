package runtime

import (
	"context"
	"fmt"

	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/domain"
)

// SandboxState is what a runtime reports about its supervisor
// sandbox without changing it.
type SandboxState struct {
	// Exists reports that the sandbox is created (running or not).
	Exists bool
	// Running reports that hsd's sandbox is up.
	Running bool
	// Image is the image id the sandbox was created from; empty when
	// the runtime has no image notion or the sandbox is absent.
	Image string
	// ConfiguredImage is the id the runtime's configured image
	// resolves to now; empty when that image is not on the host.
	ConfiguredImage string
}

// SupervisorInspector is the optional, read-only half of a
// SupervisorSandbox: it reports the sandbox state for status.
type SupervisorInspector interface {
	SupervisorInspect(
		ctx context.Context, conn domain.Connector, spec SupervisorSpec,
	) (SandboxState, error)
}

// SupervisorStatus is the read-only view of one supervisor: the
// sandbox side and what pod published for it. It never carries a
// token or a secret value.
type SupervisorStatus struct {
	// Instance is the registry instance, "<pod>/<runtime>".
	Instance string `json:"instance"`
	// Runtime is the runtime that hosts it.
	Runtime string `json:"runtime"`
	// Exists reports the sandbox is created; Running that it is up.
	Exists  bool `json:"exists"`
	Running bool `json:"running"`
	// Image is the image id the sandbox runs; ConfiguredImage the id
	// of the image pod is configured with now.
	Image           string `json:"image,omitempty"`
	ConfiguredImage string `json:"configured_image,omitempty"`
	// Outdated reports Image differs from ConfiguredImage. Nil when
	// either is unknown (no sandbox, or the configured image is not
	// on the host).
	Outdated *bool `json:"outdated"`
	// Endpoint is the local socket the bridge publishes; Registry
	// reports the hop registry entry exists.
	Endpoint string `json:"endpoint,omitempty"`
	Registry bool   `json:"registry"`
	// BridgePID is the bridge helper pod recorded at start.
	BridgePID int `json:"bridge_pid,omitempty"`
}

// Status reports the supervisor of spec in rt: the sandbox state from
// the runtime and the registry entry and bridge pod published. It
// changes nothing. A runtime that cannot report its sandbox is a
// usage error.
func (s *SupervisorService) Status(
	ctx context.Context, rt Runtime, conn domain.Connector, spec SupervisorSpec,
) (SupervisorStatus, error) {
	var zero SupervisorStatus
	if _, err := sandboxOf(rt); err != nil {
		return zero, err
	}
	in, ok := rt.(SupervisorInspector)
	if !ok {
		return zero, &output.Error{
			Code: output.CodeUsage,
			Message: fmt.Sprintf(
				"supervisor status is not supported for runtime %q", rt.Name()),
			SuggestedFix: "use --runtime devcontainer",
			ExitCode:     2,
		}
	}
	if conn == nil {
		return zero, fmt.Errorf("no transport to the pod host")
	}
	sb, err := in.SupervisorInspect(ctx, conn, spec)
	if err != nil {
		return zero, err
	}
	st := SupervisorStatus{
		Instance: spec.instance(rt.Name()), Runtime: rt.Name(),
		Exists: sb.Exists, Running: sb.Running,
		Image: sb.Image, ConfiguredImage: sb.ConfiguredImage,
	}
	if sb.Image != "" && sb.ConfiguredImage != "" {
		o := sb.Image != sb.ConfiguredImage
		st.Outdated = &o
	}
	store, err := s.registry()
	if err != nil {
		return zero, err
	}
	reg, err := store.Read()
	if err != nil {
		return zero, err
	}
	if ent, ok := reg.Get(SupervisorTool, st.Instance); ok {
		st.Registry = true
		st.Endpoint = ent.Address
	}
	if dir, err := s.localDir(spec.Name()); err == nil {
		if ps, ok := readSupState(dir); ok {
			st.BridgePID = ps.PID
		}
	}
	return st, nil
}
