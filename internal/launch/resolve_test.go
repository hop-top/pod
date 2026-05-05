package launch

import (
	"context"
	"testing"

	kitdomain "hop.top/kit/go/runtime/domain"
	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/model"
)

// fakeRepo implements domain.PodRepository for tests.
type fakeRepo struct {
	pods   []domain.Pod
	active *domain.Pod
}

func (f *fakeRepo) Get(
	_ context.Context, id string,
) (*domain.Pod, error) {
	for i := range f.pods {
		if f.pods[i].ID == id {
			return &f.pods[i], nil
		}
	}
	return nil, kitdomain.ErrNotFound
}

func (f *fakeRepo) List(
	_ context.Context, _ kitdomain.Query,
) ([]domain.Pod, error) {
	return f.pods, nil
}

func (f *fakeRepo) Create(
	_ context.Context, p *domain.Pod,
) error {
	f.pods = append(f.pods, *p)
	return nil
}

func (f *fakeRepo) Update(
	_ context.Context, p *domain.Pod,
) error {
	for i, e := range f.pods {
		if e.ID == p.ID {
			f.pods[i] = *p
			return nil
		}
	}
	return kitdomain.ErrNotFound
}

func (f *fakeRepo) Delete(
	_ context.Context, id string,
) error {
	for i, p := range f.pods {
		if p.ID == id {
			f.pods = append(f.pods[:i], f.pods[i+1:]...)
			return nil
		}
	}
	return kitdomain.ErrNotFound
}

func (f *fakeRepo) ListByProvider(
	_ context.Context, _ domain.PodProvider,
) ([]domain.Pod, error) {
	return f.pods, nil
}

func (f *fakeRepo) SetActive(
	_ context.Context, id string,
) error {
	for _, p := range f.pods {
		if p.ID == id {
			f.active = &p
			return nil
		}
	}
	return kitdomain.ErrNotFound
}

func (f *fakeRepo) GetActive(
	_ context.Context,
) (*domain.Pod, error) {
	if f.active == nil {
		return nil, kitdomain.ErrNotFound
	}
	return f.active, nil
}

// fakeModelLister implements ModelLister for tests.
type fakeModelLister struct {
	instances map[string][]model.ModelInstance
}

func (f *fakeModelLister) List(
	_ context.Context, podName string,
) ([]model.ModelInstance, error) {
	return f.instances[podName], nil
}

func TestResolve_byPod(t *testing.T) {
	repo := &fakeRepo{pods: []domain.Pod{
		{ID: "1", Name: "alpha", Status: domain.StatusRunning},
	}}
	lister := &fakeModelLister{}
	r := &Resolver{Repo: repo, ModelSvc: lister}

	target, err := r.Resolve(
		context.Background(), "alpha", "",
	)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if target.PodName != "alpha" {
		t.Errorf("want alpha, got %s", target.PodName)
	}
}

func TestResolve_byModel_single(t *testing.T) {
	repo := &fakeRepo{pods: []domain.Pod{
		{
			ID:     "1",
			Name:   "alpha",
			Status: domain.StatusRunning,
		},
	}}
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
	r := &Resolver{Repo: repo, ModelSvc: lister}

	target, err := r.Resolve(
		context.Background(), "", "qwen-32b",
	)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if target.PodName != "alpha" {
		t.Errorf("want alpha, got %s", target.PodName)
	}
	if target.Port != 8741 {
		t.Errorf("want port 8741, got %d", target.Port)
	}
}

func TestResolve_byModel_ambiguous(t *testing.T) {
	repo := &fakeRepo{pods: []domain.Pod{
		{
			ID:     "1",
			Name:   "alpha",
			Status: domain.StatusRunning,
		},
		{
			ID:     "2",
			Name:   "beta",
			Status: domain.StatusRunning,
		},
	}}
	lister := &fakeModelLister{
		instances: map[string][]model.ModelInstance{
			"alpha": {
				{
					ModelID: "qwen-32b",
					Status:  model.StatusReady,
				},
			},
			"beta": {
				{
					ModelID: "qwen-32b",
					Status:  model.StatusReady,
				},
			},
		},
	}
	r := &Resolver{Repo: repo, ModelSvc: lister}

	_, err := r.Resolve(
		context.Background(), "", "qwen-32b",
	)
	if err == nil {
		t.Fatal("expected ambiguity error")
	}
}

func TestResolve_default_soleModel(t *testing.T) {
	activePod := domain.Pod{
		ID:     "1",
		Name:   "alpha",
		Status: domain.StatusRunning,
	}
	repo := &fakeRepo{
		pods:   []domain.Pod{activePod},
		active: &activePod,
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
	r := &Resolver{Repo: repo, ModelSvc: lister}

	target, err := r.Resolve(
		context.Background(), "", "",
	)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if target.ModelID != "qwen-32b" {
		t.Errorf("want qwen-32b, got %s", target.ModelID)
	}
}
