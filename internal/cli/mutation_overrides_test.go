package cli_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"hop.top/pod/internal/cli"
	"hop.top/pod/internal/domain"
)

// captureAdapter records the spec overrides visible on ctx at each
// mutation. Start and Stop are dispatched directly by the CLI
// verbs, which hold the resolved pod and must attach its
// Spec.Overrides via domain.WithOverrides — the adapter receives
// only the id, and gcloud reads gcp.project from ctx to scope the
// mutation to the pod's project instead of the ambient one.
type captureAdapter struct {
	stopOv  map[string]any
	startOv map[string]any
}

var _ domain.Adapter = (*captureAdapter)(nil)

func (a *captureAdapter) Create(
	context.Context, domain.PodSpec,
) (*domain.Pod, domain.Connector, error) {
	return nil, nil, nil
}

func (a *captureAdapter) Destroy(
	context.Context, string, domain.DestroyOpts,
) error {
	return nil
}

func (a *captureAdapter) Start(
	ctx context.Context, _ string,
) (domain.Connector, error) {
	a.startOv = domain.OverridesFromContext(ctx)
	return nil, nil
}

func (a *captureAdapter) Stop(ctx context.Context, _ string) error {
	a.stopOv = domain.OverridesFromContext(ctx)
	return nil
}

func (a *captureAdapter) Connect(
	context.Context, string,
) (domain.Connector, error) {
	return nil, nil
}

func (a *captureAdapter) Provider() domain.PodProvider {
	return domain.ProviderMock
}

func TestStartStop_ThreadSpecOverridesToAdapter(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "overrides.db")
	ad := &captureAdapter{}
	comp, err := domain.Bootstrap(dbPath, nil, ad)
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}

	now := time.Now().UTC()
	pod := &domain.Pod{
		ID:   "pod-ov",
		Name: "pod-ov",
		Spec: domain.PodSpec{
			Provider:  domain.ProviderMock,
			Overrides: map[string]any{"gcp.project": "proj-x"},
		},
		Status:    domain.StatusRunning,
		Active:    true,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := comp.Repo.Create(context.Background(), pod); err != nil {
		t.Fatalf("seed: %v", err)
	}

	app := cli.New(comp)
	if out, err := run(t, app, "stop", "pod-ov"); err != nil {
		t.Fatalf("stop: %v\n%s", err, out)
	}
	if p, _ := ad.stopOv["gcp.project"].(string); p != "proj-x" {
		t.Errorf("Stop ctx gcp.project = %q, want proj-x", p)
	}

	if out, err := run(t, app, "start", "pod-ov"); err != nil {
		t.Fatalf("start: %v\n%s", err, out)
	}
	if p, _ := ad.startOv["gcp.project"].(string); p != "proj-x" {
		t.Errorf("Start ctx gcp.project = %q, want proj-x", p)
	}
}
