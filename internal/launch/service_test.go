package launch

import (
	"context"
	"io"
	"testing"

	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/model"
)

// fakeRunner records calls for assertions.
type fakeRunner struct {
	lastBin  string
	lastArgs []string
	lastEnv  []string
}

func (f *fakeRunner) Run(
	_ context.Context, name string, args ...string,
) ([]byte, error) {
	f.lastBin = name
	f.lastArgs = args
	return nil, nil
}

func (f *fakeRunner) Interactive(
	_ context.Context, name string, args ...string,
) error {
	f.lastBin = name
	f.lastArgs = args
	return nil
}

func (f *fakeRunner) RunWithEnv(
	_ context.Context,
	env []string,
	name string,
	args ...string,
) error {
	f.lastBin = name
	f.lastArgs = args
	f.lastEnv = env
	return nil
}

func (f *fakeRunner) Start(
	_ context.Context, name string, args ...string,
) (io.Closer, error) {
	f.lastBin = name
	f.lastArgs = args
	return io.NopCloser(nil), nil
}

// fakeForwarder records forward calls.
type fakeForwarder struct {
	localPort  int
	remotePort int
}

func (f *fakeForwarder) Forward(
	_ context.Context,
	localPort, remotePort int,
) (io.Closer, error) {
	f.localPort = localPort
	f.remotePort = remotePort
	return io.NopCloser(nil), nil
}

func TestService_Launch_localAgent(t *testing.T) {
	pod := domain.Pod{
		ID:     "1",
		Name:   "alpha",
		Status: domain.StatusRunning,
	}
	repo := &fakeRepo{
		pods:   []domain.Pod{pod},
		active: &pod,
	}
	lister := &fakeModelLister{
		instances: map[string][]model.ModelInstance{
			"alpha": {
				{
					ModelID: "qwen-32b",
					Port:    8741,
					APIKey:  "sk-test",
					Status:  model.StatusReady,
				},
			},
		},
	}
	runner := &fakeRunner{}
	fwd := &fakeForwarder{}

	svc := NewService(repo, lister, runner, nil, fwd)

	err := svc.Launch(context.Background(), LaunchOptions{
		Tool:      "claude",
		ModelName: "qwen-32b",
		Local:     true,
	})
	if err != nil {
		t.Fatalf("Launch: %v", err)
	}
	if runner.lastBin != "claude" {
		t.Errorf("want claude, got %s", runner.lastBin)
	}
	if fwd.remotePort != 8741 {
		t.Errorf("want remote 8741, got %d",
			fwd.remotePort,
		)
	}
}

func TestService_Launch_dryRun(t *testing.T) {
	pod := domain.Pod{
		ID:     "1",
		Name:   "alpha",
		Status: domain.StatusRunning,
	}
	repo := &fakeRepo{
		pods:   []domain.Pod{pod},
		active: &pod,
	}
	lister := &fakeModelLister{
		instances: map[string][]model.ModelInstance{
			"alpha": {
				{
					ModelID: "qwen-32b",
					Port:    8741,
					Status:  model.StatusReady,
				},
			},
		},
	}

	svc := NewService(
		repo, lister, &fakeRunner{}, nil, &fakeForwarder{},
	)

	err := svc.Launch(context.Background(), LaunchOptions{
		Tool:      "claude",
		ModelName: "qwen-32b",
		DryRun:    true,
	})
	if err != nil {
		t.Fatalf("Launch dry-run: %v", err)
	}
}

func TestService_Launch_unknownTool(t *testing.T) {
	svc := NewService(
		&fakeRepo{},
		&fakeModelLister{},
		&fakeRunner{},
		nil,
		&fakeForwarder{},
	)

	err := svc.Launch(context.Background(), LaunchOptions{
		Tool: "nonexistent",
	})
	if err == nil {
		t.Fatal("expected error for unknown tool")
	}
}

func TestService_ListTools(t *testing.T) {
	svc := NewService(
		&fakeRepo{},
		&fakeModelLister{},
		&fakeRunner{},
		nil,
		&fakeForwarder{},
	)

	tools := svc.ListTools()
	if len(tools) < 8 {
		t.Errorf("want >= 8 tools, got %d", len(tools))
	}
}
