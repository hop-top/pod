package domain

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func bp(b bool) *bool { return &b }

func TestPlacementValidate(t *testing.T) {
	for _, tc := range []struct {
		name string
		p    *Placement
		want string // "" = valid
	}{
		{"nil", nil, ""},
		{"empty", &Placement{}, ""},
		{"full", &Placement{Template: "t", TemplateVersion: "$Latest", Network: "n",
			Firewalls: []string{"a"}, Labels: map[string]string{"team": "ml"},
			Connect: ConnectHost, ConnectHost: "pod-{name}.{label:zone}.mesh"}, ""},
		{"version no template", &Placement{TemplateVersion: "3"}, "requires placement.template"},
		{"bad version", &Placement{Template: "t", TemplateVersion: "a b"}, "template_version"},
		{"empty firewall", &Placement{Firewalls: []string{" "}}, "firewalls"},
		{"reserved label", &Placement{Labels: map[string]string{"pod:managed": "x"}}, "reserved"},
		{"empty label key", &Placement{Labels: map[string]string{"": "x"}}, "labels"},
		{"bad mode", &Placement{Connect: "mesh"}, "placement.connect"},
		{"host no template", &Placement{Connect: ConnectHost}, "connect_host"},
		{"host tpl without host mode", &Placement{Connect: ConnectPrivate, ConnectHost: "x"}, "requires placement.connect: host"},
		{"bad placeholder", &Placement{Connect: ConnectHost, ConnectHost: "{bogus}.mesh"}, "unknown placeholder"},
		{"unbalanced", &Placement{Connect: ConnectHost, ConnectHost: "{name.mesh"}, "invalid characters|unbalanced"},
		{"empty label placeholder", &Placement{Connect: ConnectHost, ConnectHost: "{label:}"}, "unknown placeholder"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.p.Validate()
			if tc.want == "" {
				if err != nil {
					t.Fatalf("err = %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("want error containing %q", tc.want)
			}
			ok := false
			for _, w := range strings.Split(tc.want, "|") {
				ok = ok || strings.Contains(err.Error(), w)
			}
			if !ok {
				t.Errorf("err = %v; want %q", err, tc.want)
			}
		})
	}
}

func TestPlacementFields(t *testing.T) {
	p := &Placement{Template: "t", Firewalls: []string{"a"}, PublicIP: bp(false), Connect: "private"}
	want := []PlacementField{PlacementTemplate, PlacementFirewalls, PlacementPublicIP, PlacementConnect}
	if got := p.Fields(); !reflect.DeepEqual(got, want) {
		t.Errorf("Fields = %v; want %v", got, want)
	}
	if (*Placement)(nil).Fields() != nil || len((&Placement{}).Fields()) != 0 {
		t.Error("empty placement has fields")
	}
}

type capAdapter struct {
	stubAdapter
	sup []PlacementField
}

func (a *capAdapter) PlacementSupport() []PlacementField { return a.sup }

func TestCheckPlacement(t *testing.T) {
	p := &Placement{Firewalls: []string{"sg-1"}, Network: "n"}
	// Adapter without the capability interface: supports nothing.
	err := CheckPlacement(&stubAdapter{provider: ProviderMock}, p)
	if err == nil || !strings.Contains(err.Error(), `"firewalls"`) &&
		!strings.Contains(err.Error(), `"network"`) {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(err.Error(), ProviderMock.String()) {
		t.Errorf("adapter not named: %v", err)
	}
	// Partial support: the unsupported field is named.
	a := &capAdapter{stubAdapter{provider: ProviderMock}, []PlacementField{PlacementNetwork}}
	err = CheckPlacement(a, p)
	if err == nil || !strings.Contains(err.Error(), `"firewalls"`) {
		t.Fatalf("err = %v", err)
	}
	a.sup = append(a.sup, PlacementFirewalls)
	if err := CheckPlacement(a, p); err != nil {
		t.Fatalf("supported fields refused: %v", err)
	}
	// Nothing set: always fine, even with no capability.
	if err := CheckPlacement(&stubAdapter{provider: ProviderMock}, nil); err != nil {
		t.Fatal(err)
	}
}

func TestLifecycle_CreateRefusesUnsupportedPlacement(t *testing.T) {
	a := &recordingAdapter{stubAdapter: stubAdapter{provider: ProviderMock}}
	repo, _ := newLifecycle(t, a)
	pod := &Pod{Spec: PodSpec{Provider: ProviderMock, Name: "x",
		Placement: &Placement{Firewalls: []string{"sg-1"}}}}
	err := repo.Create(context.Background(), pod)
	if err == nil || !strings.Contains(err.Error(), "firewalls") {
		t.Fatalf("err = %v", err)
	}
	if len(a.calls) != 0 {
		t.Errorf("adapter ran: %v", a.calls)
	}
}

func TestAllLabelsPodWins(t *testing.T) {
	p := &Placement{Labels: map[string]string{"team": "ml"}}
	got := p.AllLabels("web")
	want := map[string]string{"team": "ml", LabelManaged: "true", LabelName: "web"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v", got)
	}
	if g := (*Placement)(nil).AllLabels(""); len(g) != 1 || g[LabelManaged] != "true" {
		t.Errorf("nil placement labels = %v", g)
	}
}

func TestResolveHost(t *testing.T) {
	p := &Placement{Connect: ConnectHost, ConnectHost: "pod-{name}-{id}.{label:zone}.mesh"}
	got, err := p.ResolveHost(HostVars{ID: "i-1", Name: "web",
		Label: func(k string) (string, error) { return "k-" + k, nil }})
	if err != nil || got != "pod-web-i-1.k-zone.mesh" {
		t.Fatalf("got %q, %v", got, err)
	}
	if _, err := p.ResolveHost(HostVars{ID: "i-1", Name: "web"}); err == nil {
		t.Error("label placeholder resolved without a resolver")
	}
	if _, err := p.ResolveHost(HostVars{ID: "i-1", Name: "",
		Label: func(string) (string, error) { return "z", nil }}); err == nil {
		t.Error("empty {name} accepted")
	}
	boom := errors.New("boom")
	if _, err := p.ResolveHost(HostVars{ID: "i", Name: "n",
		Label: func(string) (string, error) { return "", boom }}); !errors.Is(err, boom) {
		t.Errorf("label error lost: %v", err)
	}
}

func TestWithPodCarriesPlacementAndName(t *testing.T) {
	pl := &Placement{Connect: ConnectPrivate}
	ctx := WithPod(context.Background(), &Pod{Name: "web",
		Spec: PodSpec{Placement: pl, Overrides: map[string]any{"k": "v"}}})
	got, name := PlacementFromContext(ctx)
	if got != pl || name != "web" || OverridesFromContext(ctx)["k"] != "v" {
		t.Errorf("got %v %q", got, name)
	}
	if p, _ := PlacementFromContext(context.Background()); p != nil {
		t.Error("placement from empty ctx")
	}
}
