package exedev

import (
	"context"
	"fmt"
	"time"

	"hop.top/kit/go/runtime/domain"

	"hop.top/pod/internal/adapter/sshconn"
	poddomain "hop.top/pod/internal/domain"
)

// Compile-time check.
var _ poddomain.Adapter = (*Adapter)(nil)

// sshUser is the login user on every exe.dev VM (uid 1000,
// passwordless sudo, docker group).
const sshUser = "exedev"

// defaultSSHPort fills in when a payload omits ssh_port (`ls`
// rows carry none); the probed direct-SSH port is 22.
const defaultSSHPort = 22

// Adapter implements poddomain.Adapter on exe.dev VMs: lifecycle
// over the HTTPS control plane, data plane over direct SSH.
type Adapter struct {
	client Client
}

// New creates an exe.dev adapter backed by the given client.
func New(client Client) (*Adapter, error) {
	if client == nil {
		return nil, fmt.Errorf(
			"exedev: client must not be nil",
		)
	}
	return &Adapter{client: client}, nil
}

func (a *Adapter) Provider() poddomain.PodProvider {
	return poddomain.ProviderExeDev
}

// Create provisions a VM via `new`. The spec is validated first
// so an unsupported spec never reaches the control plane. Create
// is synchronous upstream — the returned pod is running.
func (a *Adapter) Create(
	ctx context.Context,
	spec poddomain.PodSpec,
) (*poddomain.Pod, poddomain.Connector, error) {
	if err := validateSpec(spec); err != nil {
		return nil, nil, err
	}

	info, err := newVM(ctx, a.client, spec)
	if err != nil {
		return nil, nil, err
	}

	// vm_name is the identity primitive upstream — there is no
	// separate VM ID. When spec.Name is empty the server
	// auto-generates one; the returned name is authoritative
	// either way.
	name := spec.Name
	if name == "" {
		name = info.VMName
	}

	now := time.Now().UTC()
	pod := &poddomain.Pod{
		ID:        info.VMName,
		Name:      name,
		Spec:      spec,
		Status:    mapStatus(info.Status),
		Active:    true,
		CreatedAt: now,
		UpdatedAt: now,
	}
	conn, err := connectorFor(*info)
	if err != nil {
		return nil, nil, err
	}
	return pod, conn, nil
}

// Destroy tears the VM down via `rm`. With Force the verb is
// idempotent: when the VM is already absent upstream, the state
// Destroy exists to guarantee already holds, so the rm failure
// is forgiven once `ls` confirms absence. A VM that is still
// alive after a failed rm surfaces the error regardless of
// Force; without Force, any rm failure is an error.
func (a *Adapter) Destroy(
	ctx context.Context,
	id string,
	opts poddomain.DestroyOpts,
) error {
	err := removeVM(ctx, a.client, id)
	if err == nil {
		return a.forgetHostKeys(id)
	}
	if !opts.Force {
		return err
	}

	vms, lsErr := listVMs(ctx, a.client)
	if lsErr != nil {
		// Absence unconfirmed; the original rm failure stands.
		return err
	}
	for _, vm := range vms {
		if vm.VMName == id {
			return err
		}
	}
	return a.forgetHostKeys(id)
}

// forgetHostKeys drops the VM's pinned host keys once the VM is
// confirmed gone, so a later VM reusing the name starts clean.
func (a *Adapter) forgetHostKeys(id string) error {
	if err := sshconn.ForgetHostKeys("exedev", id); err != nil {
		return fmt.Errorf(
			"exedev: vm %s removed, but clearing pinned host "+
				"keys failed: %w", id, err,
		)
	}
	return nil
}

// Start confirms the VM exists and returns its connector. exe.dev
// VMs are always-on — no start verb upstream — so existence is
// the whole check (the sshonly idiom).
func (a *Adapter) Start(
	ctx context.Context, id string,
) (poddomain.Connector, error) {
	return a.lookup(ctx, id)
}

// Stop is advisory: exe.dev has no stop verb (VMs are always-on),
// so Stop returns nil without touching the network. State
// transitions are handled by PodService, not the adapter.
func (a *Adapter) Stop(
	_ context.Context, _ string,
) error {
	return nil
}

// Connect returns a connector for an existing VM.
func (a *Adapter) Connect(
	ctx context.Context, id string,
) (poddomain.Connector, error) {
	return a.lookup(ctx, id)
}

// lookup finds the VM by name in `ls` and builds its connector;
// absence is domain.ErrNotFound.
func (a *Adapter) lookup(
	ctx context.Context, id string,
) (poddomain.Connector, error) {
	vms, err := listVMs(ctx, a.client)
	if err != nil {
		return nil, err
	}
	for _, vm := range vms {
		if vm.VMName == id {
			return connectorFor(vm)
		}
	}
	return nil, domain.ErrNotFound
}

// connectorFor builds the direct-SSH connector for a VM from its
// payload coordinates, defaulting the port when the payload
// omitted it. The host key is pinned per VM name (exedev-<name>).
func connectorFor(
	info vmInfo,
) (poddomain.Connector, error) {
	port := info.SSHPort
	if port == 0 {
		port = defaultSSHPort
	}
	cfg, err := sshconn.Pin("exedev", info.VMName, poddomain.SSHConfig{
		Host: info.SSHHost,
		Port: port,
		User: sshUser,
	})
	if err != nil {
		return nil, fmt.Errorf("exedev: host-key pin: %w", err)
	}
	return newSSHConnector(cfg), nil
}

// mapStatus converts exe.dev's lifecycle string to the domain
// status. "running" is the only value observed in the live probe;
// unknown non-empty strings map conservatively to
// StatusProvisioning (not-yet-running). Empty means the payload
// carried no status at all — only `new` responses omit it, and
// create is synchronous upstream, so absence reads as running.
func mapStatus(s string) poddomain.PodStatus {
	switch s {
	case "running", "":
		return poddomain.StatusRunning
	default:
		return poddomain.StatusProvisioning
	}
}
