package cli_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	kitbus "hop.top/kit/go/runtime/bus"
	"hop.top/kit/go/runtime/policy"

	"hop.top/pod/internal/adapter/mock"
	"hop.top/pod/internal/cli"
	"hop.top/pod/internal/domain"
)

// useTempPolicy points POD_POLICY_FILE at a temp YAML and resets
// the package-internal bootstrap so the next WirePolicyToBus call
// rebuilds against the fresh file. Mirror of withTempPolicyFile in
// the internal-package test, but cli_test runs in the _test package
// so we go via the env-only path.
func useTempPolicy(t *testing.T, yaml string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "policies.yaml")
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatalf("write policies: %v", err)
	}
	prev := os.Getenv("POD_POLICY_FILE")
	t.Cleanup(func() {
		_ = os.Setenv("POD_POLICY_FILE", prev)
		cli.ResetPolicyForTest()
	})
	if err := os.Setenv("POD_POLICY_FILE", path); err != nil {
		t.Fatalf("set env: %v", err)
	}
	cli.ResetPolicyForTest()
}

// policyApp wires a CLI App against a kit/runtime/bus subscribed
// to the policy engine. Each test gets a fresh DB, fresh bus, and
// a fresh engine bound to the YAML written by useTempPolicy.
func policyApp(t *testing.T) *cli.App {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	b := kitbus.New()
	pub := domain.NewBusPublisher(b)
	cancel, err := cli.WirePolicyToBus(b)
	if err != nil {
		t.Fatalf("wire policy: %v", err)
	}
	t.Cleanup(cancel)

	adapter := mock.New(nil, nil)
	comp, err := domain.Bootstrap(dbPath, pub, adapter)
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	return cli.New(comp)
}

const noteRequiredPolicy = `policies:
  - name: delete-requires-note
    on: kit.runtime.entity.pre_persisted
    when: 'payload.Op != "delete" || context.note != ""'
    effect: allow
    otherwise: deny
    message: "deleting a pod requires --note explaining why"
`

func TestPolicy_DeleteWithoutNote_Denied(t *testing.T) {
	useTempPolicy(t, noteRequiredPolicy)
	app := policyApp(t)

	if _, err := run(t, app,
		"create", "deny-delete",
		"--provider", "mock",
	); err != nil {
		t.Fatalf("create: %v", err)
	}

	_, err := run(t, app, "destroy", "deny-delete", "--force")
	if err == nil {
		t.Fatal("expected policy denial, got nil")
	}
	var pde *policy.PolicyDeniedError
	if !errors.As(err, &pde) {
		t.Fatalf("expected *policy.PolicyDeniedError, got %T: %v", err, err)
	}
	if !strings.Contains(err.Error(), "requires --note") {
		t.Fatalf("expected note-required message, got: %v", err)
	}
	if got := cli.ExitCodeFor(err); got != cli.PolicyDeniedExitCode {
		t.Fatalf("exit code: got %d want %d", got, cli.PolicyDeniedExitCode)
	}
}

func TestPolicy_DeleteWithNote_Allowed(t *testing.T) {
	useTempPolicy(t, noteRequiredPolicy)
	app := policyApp(t)

	if _, err := run(t, app,
		"create", "allow-delete",
		"--provider", "mock",
	); err != nil {
		t.Fatalf("create: %v", err)
	}

	if _, err := run(t, app,
		"destroy", "allow-delete",
		"--force",
		"--note", "decom-001",
	); err != nil {
		t.Fatalf("destroy: %v", err)
	}
}

const prodTagPolicy = `policies:
  - name: delete-prod-vm-requires-admin
    on: kit.runtime.entity.pre_persisted
    when: 'payload.Op != "delete" || !has(resource.fields.Spec.Tags) || !("prod" in resource.fields.Spec.Tags) || principal.role == "admin"'
    effect: allow
    otherwise: deny
    message: "deleting a prod-tagged pod requires admin role"
`

func TestPolicy_DeleteProdAsNonAdmin_Denied(t *testing.T) {
	useTempPolicy(t, prodTagPolicy)
	t.Setenv("KIT_POLICY_ROLE", "developer")

	app := policyApp(t)

	if _, err := run(t, app,
		"create", "prod-vm",
		"--provider", "mock",
		"--tag", "prod",
	); err != nil {
		t.Fatalf("create: %v", err)
	}

	_, err := run(t, app,
		"destroy", "prod-vm",
		"--force",
		"--note", "rotate",
	)
	if err == nil {
		t.Fatal("expected denial for non-admin prod delete")
	}
	var pde *policy.PolicyDeniedError
	if !errors.As(err, &pde) {
		t.Fatalf("expected PolicyDeniedError, got %T: %v", err, err)
	}
}

func TestPolicy_DeleteProdAsAdmin_Allowed(t *testing.T) {
	useTempPolicy(t, prodTagPolicy)
	t.Setenv("KIT_POLICY_ROLE", "admin")

	app := policyApp(t)

	if _, err := run(t, app,
		"create", "prod-vm-admin",
		"--provider", "mock",
		"--tag", "prod",
	); err != nil {
		t.Fatalf("create: %v", err)
	}

	if _, err := run(t, app,
		"destroy", "prod-vm-admin",
		"--force",
		"--note", "rotate",
	); err != nil {
		t.Fatalf("admin destroy: %v", err)
	}
}

const crossRegionPolicy = `policies:
  - name: cross-region-launch-requires-note
    on: kit.runtime.entity.pre_persisted
    when: 'payload.Op != "create" || !has(resource.fields.Spec.Region) || resource.fields.Spec.Region == "" || context.note != ""'
    effect: allow
    otherwise: deny
    message: "creating a pod with --region requires --note"
`

func TestPolicy_CrossRegionWithoutNote_Denied(t *testing.T) {
	useTempPolicy(t, crossRegionPolicy)
	app := policyApp(t)

	_, err := run(t, app,
		"create", "us-pod",
		"--provider", "mock",
		"--region", "us-central1",
	)
	if err == nil {
		t.Fatal("expected cross-region denial")
	}
	var pde *policy.PolicyDeniedError
	if !errors.As(err, &pde) {
		t.Fatalf("expected PolicyDeniedError, got %T: %v", err, err)
	}
}

func TestPolicy_CrossRegionWithNote_Allowed(t *testing.T) {
	useTempPolicy(t, crossRegionPolicy)
	app := policyApp(t)

	if _, err := run(t, app,
		"create", "eu-pod",
		"--provider", "mock",
		"--region", "europe-west1",
		"--note", "GDPR shard",
	); err != nil {
		t.Fatalf("create with note: %v", err)
	}
}

func TestPolicy_PreEventVetoBeforeAdapter(t *testing.T) {
	// A deny on pre_persisted MUST abort before the adapter
	// runs. Use a custom adapter that records Create/Destroy
	// calls; the deny case must record zero calls. Mirrors
	// the brief's "no resource consumed" acceptance gate.
	useTempPolicy(t, noteRequiredPolicy)

	dbPath := filepath.Join(t.TempDir(), "test.db")
	b := kitbus.New()
	pub := domain.NewBusPublisher(b)
	cancel, err := cli.WirePolicyToBus(b)
	if err != nil {
		t.Fatalf("wire: %v", err)
	}
	t.Cleanup(cancel)

	rec := &recordingAdapter{Adapter: mock.New(nil, nil)}
	comp, err := domain.Bootstrap(dbPath, pub, rec)
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	app := cli.New(comp)

	if _, err := run(t, app,
		"create", "veto-target",
		"--provider", "mock",
	); err != nil {
		t.Fatalf("create: %v", err)
	}

	rec.reset()
	_, err = run(t, app, "destroy", "veto-target", "--force")
	if err == nil {
		t.Fatal("expected deny")
	}
	if rec.destroys != 0 {
		t.Fatalf("adapter.Destroy called %d times after deny — want 0", rec.destroys)
	}
}

// recordingAdapter wraps a domain.Adapter and counts Destroy calls.
type recordingAdapter struct {
	domain.Adapter
	destroys int
	creates  int
	stops    int
	starts   int
}

func (r *recordingAdapter) Destroy(ctx context.Context, id string, opts domain.DestroyOpts) error {
	r.destroys++
	return r.Adapter.Destroy(ctx, id, opts)
}

func (r *recordingAdapter) Create(ctx context.Context, spec domain.PodSpec) (*domain.Pod, domain.Connector, error) {
	r.creates++
	return r.Adapter.Create(ctx, spec)
}

func (r *recordingAdapter) Stop(ctx context.Context, id string) error {
	r.stops++
	return r.Adapter.Stop(ctx, id)
}

func (r *recordingAdapter) Start(ctx context.Context, id string) (domain.Connector, error) {
	r.starts++
	return r.Adapter.Start(ctx, id)
}

func (r *recordingAdapter) reset() {
	r.destroys = 0
	r.creates = 0
	r.stops = 0
	r.starts = 0
}

// stopRequiresNotePolicy denies a status flip to "stopped" without a
// note. Mirrors delete-requires-note for the Stop seam, exercising
// the LifecycleRepository.Update dispatch refactor (T-1305) — the
// adapter MUST NOT see a Stop call when the pre_persisted veto fires.
const stopRequiresNotePolicy = `policies:
  - name: stop-requires-note
    on: kit.runtime.entity.pre_persisted
    when: 'payload.Op != "update" || !has(resource.fields.Status) || resource.fields.Status != 2 || context.note != ""'
    effect: allow
    otherwise: deny
    message: "stopping a pod requires --note explaining why"
`

// startRequiresNotePolicy is the symmetric Start guard. Status 1 in
// the JSON projection is StatusRunning (PodStatus iota: 0=Provisioning,
// 1=Running, 2=Stopped, 3=Destroyed). The rule denies any Update that
// flips to Running without a note.
const startRequiresNotePolicy = `policies:
  - name: start-requires-note
    on: kit.runtime.entity.pre_persisted
    when: 'payload.Op != "update" || !has(resource.fields.Status) || resource.fields.Status != 1 || context.note != ""'
    effect: allow
    otherwise: deny
    message: "starting a pod requires --note explaining why"
`

func TestPolicy_StopVetoBeforeAdapter(t *testing.T) {
	useTempPolicy(t, stopRequiresNotePolicy)

	dbPath := filepath.Join(t.TempDir(), "test.db")
	b := kitbus.New()
	pub := domain.NewBusPublisher(b)
	cancel, err := cli.WirePolicyToBus(b)
	if err != nil {
		t.Fatalf("wire: %v", err)
	}
	t.Cleanup(cancel)

	rec := &recordingAdapter{Adapter: mock.New(nil, nil)}
	comp, err := domain.Bootstrap(dbPath, pub, rec)
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	app := cli.New(comp)

	if _, err := run(t, app,
		"create", "stop-veto",
		"--provider", "mock",
	); err != nil {
		t.Fatalf("create: %v", err)
	}

	rec.reset()
	_, err = run(t, app, "stop", "stop-veto") // no --note
	if err == nil {
		t.Fatal("expected stop denial")
	}
	var pde *policy.PolicyDeniedError
	if !errors.As(err, &pde) {
		t.Fatalf("expected PolicyDeniedError, got %T: %v", err, err)
	}
	if rec.stops != 0 {
		t.Fatalf("adapter.Stop called %d times after deny — want 0", rec.stops)
	}
}

func TestPolicy_StopWithNote_Allowed(t *testing.T) {
	useTempPolicy(t, stopRequiresNotePolicy)

	dbPath := filepath.Join(t.TempDir(), "test.db")
	b := kitbus.New()
	pub := domain.NewBusPublisher(b)
	cancel, err := cli.WirePolicyToBus(b)
	if err != nil {
		t.Fatalf("wire: %v", err)
	}
	t.Cleanup(cancel)

	rec := &recordingAdapter{Adapter: mock.New(nil, nil)}
	comp, err := domain.Bootstrap(dbPath, pub, rec)
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	app := cli.New(comp)

	if _, err := run(t, app,
		"create", "stop-allow",
		"--provider", "mock",
	); err != nil {
		t.Fatalf("create: %v", err)
	}

	rec.reset()
	if _, err := run(t, app, "stop", "stop-allow", "--note", "patch"); err != nil {
		t.Fatalf("stop with note: %v", err)
	}
	if rec.stops != 1 {
		t.Fatalf("adapter.Stop call count: got %d want 1", rec.stops)
	}
}

func TestPolicy_StartVetoBeforeAdapter(t *testing.T) {
	useTempPolicy(t, startRequiresNotePolicy)

	dbPath := filepath.Join(t.TempDir(), "test.db")
	b := kitbus.New()
	pub := domain.NewBusPublisher(b)
	cancel, err := cli.WirePolicyToBus(b)
	if err != nil {
		t.Fatalf("wire: %v", err)
	}
	t.Cleanup(cancel)

	rec := &recordingAdapter{Adapter: mock.New(nil, nil)}
	comp, err := domain.Bootstrap(dbPath, pub, rec)
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	app := cli.New(comp)

	// Create the pod (status=Running by default), then stop it
	// with a note (allowed under start-requires-note since the
	// rule only fires on flips to Running). Then attempt Start
	// without a note — adapter.Start MUST NOT be called.
	if _, err := run(t, app,
		"create", "start-veto",
		"--provider", "mock",
	); err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := run(t, app, "stop", "start-veto", "--note", "pause"); err != nil {
		t.Fatalf("stop: %v", err)
	}
	rec.reset()
	_, err = run(t, app, "start", "start-veto") // no --note
	if err == nil {
		t.Fatal("expected start denial")
	}
	var pde *policy.PolicyDeniedError
	if !errors.As(err, &pde) {
		t.Fatalf("expected PolicyDeniedError, got %T: %v", err, err)
	}
	if rec.starts != 0 {
		t.Fatalf("adapter.Start called %d times after deny — want 0", rec.starts)
	}
}
