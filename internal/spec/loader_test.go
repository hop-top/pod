package spec_test

import (
	"os"
	"path/filepath"
	"testing"

	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/spec"
	"hop.top/pod/tests/testutil"
)

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "pod.yaml")
	content := testutil.LoadFixtureBytes(
		t, "specs/loader-full.yaml",
	)
	if err := os.WriteFile(
		path, content, 0o644,
	); err != nil {
		t.Fatalf("write: %v", err)
	}

	res, err := spec.Load(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}

	if !res.ProviderSet {
		t.Error("ProviderSet = false, want true")
	}

	s := res.Spec
	if s.Name != "test-pod" {
		t.Errorf(
			"name = %q, want test-pod", s.Name,
		)
	}
	if s.Provider != domain.ProviderMock {
		t.Errorf(
			"provider = %v, want mock", s.Provider,
		)
	}
	if s.Image != "ubuntu:22.04" {
		t.Errorf(
			"image = %q, want ubuntu:22.04", s.Image,
		)
	}
	if s.GPUs.Type != "A100" {
		t.Errorf(
			"gpu type = %q, want A100", s.GPUs.Type,
		)
	}
	if s.GPUs.Count != 4 {
		t.Errorf(
			"gpu count = %d, want 4", s.GPUs.Count,
		)
	}
	if s.EnvVars["FOO"] != "bar" {
		t.Errorf(
			"env FOO = %q, want bar",
			s.EnvVars["FOO"],
		)
	}
	if len(s.Storage) != 1 {
		t.Fatalf(
			"storage len = %d, want 1",
			len(s.Storage),
		)
	}
	if s.Storage[0].Source != "/data" {
		t.Errorf(
			"mount source = %q, want /data",
			s.Storage[0].Source,
		)
	}
}

func TestLoadComputerUse(t *testing.T) {
	tests := []struct {
		name    string
		fixture string
		want    bool
	}{
		{
			name:    "declared true",
			fixture: "specs/computer-use.yaml",
			want:    true,
		},
		{
			name:    "field absent defaults false",
			fixture: "specs/loader-full.yaml",
			want:    false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "pod.yaml")
			content := testutil.LoadFixtureBytes(t, tt.fixture)
			if err := os.WriteFile(
				path, content, 0o644,
			); err != nil {
				t.Fatalf("write: %v", err)
			}

			res, err := spec.Load(path)
			if err != nil {
				t.Fatalf("load: %v", err)
			}
			if res.Spec.ComputerUse != tt.want {
				t.Errorf(
					"ComputerUse = %v, want %v",
					res.Spec.ComputerUse, tt.want,
				)
			}
		})
	}
}

func TestMergeComputerUse(t *testing.T) {
	tests := []struct {
		name  string
		base  bool
		flags bool
		want  bool
	}{
		{name: "flag sets on unset base", flags: true, want: true},
		{name: "flag reinforces spec file", base: true, flags: true, want: true},
		{
			name: "unset flag preserves spec file",
			base: true, flags: false, want: true,
		},
		{name: "neither declares", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base := &domain.PodSpec{ComputerUse: tt.base}
			spec.Merge(base, &domain.PodSpec{
				ComputerUse: tt.flags,
			})
			if base.ComputerUse != tt.want {
				t.Errorf(
					"ComputerUse = %v, want %v",
					base.ComputerUse, tt.want,
				)
			}
		})
	}
}

func TestLoadMissing(t *testing.T) {
	missing := filepath.Join(
		t.TempDir(), "missing.yaml",
	)
	_, err := spec.Load(missing)
	if err == nil {
		t.Fatal("expected error for missing file")
	}
}

func TestMerge(t *testing.T) {
	base := &domain.PodSpec{
		Name:  "base",
		Image: "old-image",
		GPUs:  domain.GPUSpec{Type: "V100", Count: 1},
	}

	flags := &domain.PodSpec{
		Name:  "override",
		Image: "new-image",
		GPUs:  domain.GPUSpec{Count: 8},
	}

	spec.Merge(base, flags)

	if base.Name != "override" {
		t.Errorf(
			"name = %q, want override", base.Name,
		)
	}
	if base.Image != "new-image" {
		t.Errorf(
			"image = %q, want new-image", base.Image,
		)
	}
	// An empty GPU type in flags should not overwrite
	// the base spec's type.
	if base.GPUs.Type != "V100" {
		t.Errorf(
			"gpu type = %q, want V100",
			base.GPUs.Type,
		)
	}
	if base.GPUs.Count != 8 {
		t.Errorf(
			"gpu count = %d, want 8",
			base.GPUs.Count,
		)
	}
}

func TestMergeNilSafe(t *testing.T) {
	// Should not panic.
	spec.Merge(nil, nil)
	spec.Merge(&domain.PodSpec{}, nil)
	spec.Merge(nil, &domain.PodSpec{})
}

func TestLoadSupervisorField(t *testing.T) {
	dir := t.TempDir()
	on := filepath.Join(dir, "on.yaml")
	off := filepath.Join(dir, "off.yaml")
	if err := os.WriteFile(on, []byte("name: a\nsupervisor: true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(off, []byte("name: a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := spec.Load(on)
	if err != nil || !r.Spec.Supervisor {
		t.Fatalf("supervisor: true not loaded: %v %+v", err, r)
	}
	r, err = spec.Load(off)
	if err != nil || r.Spec.Supervisor {
		t.Fatalf("supervisor defaults on: %v %+v", err, r)
	}
	base := &domain.PodSpec{Supervisor: true}
	spec.Merge(base, &domain.PodSpec{})
	if !base.Supervisor {
		t.Error("an unset flag cleared the spec file's supervisor")
	}
	spec.Merge(base, &domain.PodSpec{Supervisor: true})
	if !base.Supervisor {
		t.Error("flag did not set supervisor")
	}
}
