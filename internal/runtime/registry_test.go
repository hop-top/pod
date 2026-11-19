package runtime_test

import (
	"context"
	"strings"
	"testing"

	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/runtime"
)

// stub is a Runtime with a fixed availability answer.
type stub struct {
	name   string
	avail  bool
	reason string
}

func (s stub) Name() string { return s.name }
func (s stub) Available(
	context.Context, domain.Connector, *domain.Pod,
) (bool, string) {
	return s.avail, s.reason
}
func (s stub) Prepare(
	context.Context, domain.Connector, runtime.Spec,
) (runtime.Session, error) {
	return runtime.Session{Runtime: s.name}, nil
}
func (s stub) Stop(
	context.Context, domain.Connector, runtime.Session,
) error {
	return nil
}

func reg(rts ...runtime.Runtime) *runtime.Registry {
	r := runtime.NewRegistry()
	for _, rt := range rts {
		r.Register(rt)
	}
	return r
}

func TestRegistryGetAndNames(t *testing.T) {
	r := reg(stub{name: "host", avail: true}, stub{name: "devvm"})
	if _, err := r.Get("host"); err != nil {
		t.Fatalf("Get host: %v", err)
	}
	_, err := r.Get("nope")
	if err == nil || !strings.Contains(err.Error(), "host") {
		t.Fatalf("unknown runtime error must list known: %v", err)
	}
	got := strings.Join(r.Names(), ",")
	if got != "devvm,host" {
		t.Fatalf("Names = %q, want sorted devvm,host", got)
	}
}

func TestDefaultHasHost(t *testing.T) {
	if _, err := runtime.Default().Get("host"); err != nil {
		t.Fatalf("default registry lacks host: %v", err)
	}
}

func TestSelectAutoOrder(t *testing.T) {
	ctx := context.Background()
	pod := &domain.Pod{Name: "p"}
	cases := []struct {
		name string
		rts  []runtime.Runtime
		want string
	}{
		{"devvm wins", []runtime.Runtime{
			stub{name: "host", avail: true},
			stub{name: "devcontainer", avail: true},
			stub{name: "devvm", avail: true},
		}, "devvm"},
		{"devcontainer when devvm unavailable", []runtime.Runtime{
			stub{name: "host", avail: true},
			stub{name: "devcontainer", avail: true},
			stub{name: "devvm", reason: "no kvm"},
		}, "devcontainer"},
		{"host last resort", []runtime.Runtime{
			stub{name: "host", avail: true},
			stub{name: "devvm", reason: "no kvm"},
		}, "host"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sel, err := runtime.Select(ctx, reg(tc.rts...), nil, pod, "claude", "")
			if err != nil {
				t.Fatalf("Select: %v", err)
			}
			if sel.Runtime.Name() != tc.want {
				t.Fatalf("picked %q, want %q",
					sel.Runtime.Name(), tc.want)
			}
		})
	}
}

func TestSelectAutoRecordsSkipReasons(t *testing.T) {
	r := reg(
		stub{name: "host", avail: true},
		stub{name: "devvm", reason: "no kvm"},
	)
	sel, err := runtime.Select(
		context.Background(), r, nil, &domain.Pod{}, "claude", "")
	if err != nil {
		t.Fatal(err)
	}
	if sel.Skipped["devvm"] != "no kvm" {
		t.Fatalf("skipped = %v", sel.Skipped)
	}
}

func TestSelectUnknownNameInAutoOrderIgnored(t *testing.T) {
	// Only host registered: devvm/devcontainer absent, not an error.
	sel, err := runtime.Select(
		context.Background(),
		reg(stub{name: "host", avail: true}), nil, &domain.Pod{}, "claude", "")
	if err != nil || sel.Runtime.Name() != "host" {
		t.Fatalf("sel=%v err=%v", sel, err)
	}
}

func TestSelectForcedUnavailableIsError(t *testing.T) {
	r := reg(
		stub{name: "host", avail: true},
		stub{name: "devvm", reason: "no kvm"},
	)
	_, err := runtime.Select(
		context.Background(), r, nil, &domain.Pod{}, "claude", "devvm")
	if err == nil || !strings.Contains(err.Error(), "no kvm") {
		t.Fatalf("forced unavailable must fail with reason: %v", err)
	}
}

func TestSelectForcedUnknownIsError(t *testing.T) {
	_, err := runtime.Select(
		context.Background(),
		reg(stub{name: "host", avail: true}), nil, &domain.Pod{}, "claude", "zzz")
	if err == nil || !strings.Contains(err.Error(), "known") {
		t.Fatalf("unknown forced runtime: %v", err)
	}
}

func TestSelectNoneAvailable(t *testing.T) {
	_, err := runtime.Select(
		context.Background(),
		reg(stub{name: "host", reason: "tmux missing"}),
		nil, &domain.Pod{}, "claude", "")
	if err == nil || !strings.Contains(err.Error(), "tmux missing") {
		t.Fatalf("want reasons in error: %v", err)
	}
}

func TestSelectAutoKeyword(t *testing.T) {
	sel, err := runtime.Select(
		context.Background(),
		reg(stub{name: "host", avail: true}), nil, &domain.Pod{}, "claude", "auto")
	if err != nil || sel.Runtime.Name() != "host" {
		t.Fatalf("auto keyword: sel=%v err=%v", sel, err)
	}
}

// filtered is a stub that also implements runtime.ToolFilter.
type filtered struct {
	stub
	tools map[string]bool
}

func (f filtered) Supports(tool string) (bool, string) {
	if f.tools[tool] {
		return true, ""
	}
	return false, tool + " unsupported by " + f.name
}

func TestSelectAutoSkipsUnsupportedTool(t *testing.T) {
	r := reg(
		stub{name: "host", avail: true},
		filtered{stub{name: "devvm", avail: true},
			map[string]bool{"claude": true}},
	)
	sel, err := runtime.Select(
		context.Background(), r, nil, &domain.Pod{}, "pi", "")
	if err != nil {
		t.Fatal(err)
	}
	if sel.Runtime.Name() != "host" {
		t.Fatalf("picked %q, want host", sel.Runtime.Name())
	}
	if !strings.Contains(sel.Skipped["devvm"], "pi unsupported") {
		t.Fatalf("skipped = %v", sel.Skipped)
	}
	sel, err = runtime.Select(
		context.Background(), r, nil, &domain.Pod{}, "claude", "")
	if err != nil || sel.Runtime.Name() != "devvm" {
		t.Fatalf("supported tool: sel=%v err=%v", sel, err)
	}
}

func TestSelectForcedUnsupportedToolIsError(t *testing.T) {
	r := reg(
		stub{name: "host", avail: true},
		filtered{stub{name: "devvm", avail: true},
			map[string]bool{"claude": true}},
	)
	_, err := runtime.Select(
		context.Background(), r, nil, &domain.Pod{}, "pi", "devvm")
	if err == nil || !strings.Contains(err.Error(), "pi unsupported") {
		t.Fatalf("forced unsupported must fail with reason: %v", err)
	}
}

func TestSelectWithoutFilterSupportsEveryTool(t *testing.T) {
	r := reg(stub{name: "host", avail: true})
	for _, tool := range []string{"pi", "aider", ""} {
		sel, err := runtime.Select(
			context.Background(), r, nil, &domain.Pod{}, tool, "host")
		if err != nil || sel.Runtime.Name() != "host" {
			t.Fatalf("tool %q: sel=%v err=%v", tool, sel, err)
		}
	}
}
