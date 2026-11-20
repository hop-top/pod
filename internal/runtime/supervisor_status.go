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

// SupervisorRecreator is the optional half of a SupervisorSandbox that
// can drop its sandbox so the next SupervisorUp creates it afresh on the
// configured image.
type SupervisorRecreator interface {
	// SupervisorRemove removes the stopped supervisor sandbox and
	// nothing else: no volume, no image. A running sandbox is refused
	// by the runtime itself.
	SupervisorRemove(
		ctx context.Context, conn domain.Connector, spec SupervisorSpec,
	) error
}

// RecreateResult describes what Recreate saw and did.
type RecreateResult struct {
	// Container is the sandbox name acted on.
	Container string `json:"container"`
	// Existed reports a container was removed; false when none existed.
	Existed bool `json:"existed"`
	// Image and ConfiguredImage are the ids compared; Outdated is nil
	// when either is unknown.
	Image           string `json:"image,omitempty"`
	ConfiguredImage string `json:"configured_image,omitempty"`
	Outdated        *bool  `json:"outdated"`
}

// Recreate removes the stopped supervisor container of spec in rt so
// the next Start creates it on the configured image. Volumes (homes,
// hsd state, secrets) stay. A running supervisor is refused with a
// conflict (exit 4): live sessions are never restarted. An absent
// container is not an error. The image being current does not stop it:
// the request is explicit.
func (s *SupervisorService) Recreate(
	ctx context.Context, rt Runtime, conn domain.Connector, spec SupervisorSpec,
) (RecreateResult, error) {
	var zero RecreateResult
	if _, err := sandboxOf(rt); err != nil {
		return zero, err
	}
	in, iok := rt.(SupervisorInspector)
	rm, rok := rt.(SupervisorRecreator)
	if !iok || !rok {
		return zero, &output.Error{
			Code: output.CodeUsage,
			Message: fmt.Sprintf(
				"recreate is not supported for runtime %q", rt.Name()),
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
	res := RecreateResult{
		Container: spec.Name(), Existed: sb.Exists,
		Image: sb.Image, ConfiguredImage: sb.ConfiguredImage,
	}
	if sb.Image != "" && sb.ConfiguredImage != "" {
		o := sb.Image != sb.ConfiguredImage
		res.Outdated = &o
	}
	if sb.Running {
		return zero, &output.Error{
			Code: output.CodeConflict,
			Message: fmt.Sprintf(
				"supervisor %s is running: recreating it would end its live sessions",
				spec.Name()),
			SuggestedFix: "run `pod supervisor down` (or `pod stop`) first, " +
				"then repeat with --recreate",
			ExitCode: 4,
		}
	}
	if !sb.Exists {
		return res, nil
	}
	if err := rm.SupervisorRemove(ctx, conn, spec); err != nil {
		return zero, err
	}
	return res, nil
}

// imageDrift reports, read-only and best effort, whether the existing
// sandbox runs another image than the configured one. Nil when the
// runtime cannot tell, the sandbox is absent or either id is unknown.
func imageDrift(
	ctx context.Context, rt Runtime, conn domain.Connector, spec SupervisorSpec,
) *bool {
	in, ok := rt.(SupervisorInspector)
	if !ok {
		return nil
	}
	sb, err := in.SupervisorInspect(ctx, conn, spec)
	if err != nil || sb.Image == "" || sb.ConfiguredImage == "" {
		return nil
	}
	o := sb.Image != sb.ConfiguredImage
	return &o
}
