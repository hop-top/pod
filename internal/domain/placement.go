package domain

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// PlacementField names one provider-neutral placement option.
type PlacementField string

// Placement fields. An adapter declares the subset it can honour
// (PlacementCapable); anything else is refused, never ignored.
const (
	PlacementTemplate        PlacementField = "template"
	PlacementNetwork         PlacementField = "network"
	PlacementFirewalls       PlacementField = "firewalls"
	PlacementIdentityProfile PlacementField = "identity_profile"
	PlacementLabels          PlacementField = "labels"
	PlacementPublicIP        PlacementField = "public_ip"
	PlacementConnect         PlacementField = "connect"
)

// Connect modes.
const (
	ConnectPublic  = "public"
	ConnectPrivate = "private"
	ConnectHost    = "host"
)

// Labels pod puts on everything it creates, so it can find it again.
// User labels may not use the reserved prefix.
const (
	LabelPrefix  = "pod:"
	LabelManaged = LabelPrefix + "managed"
	LabelName    = LabelPrefix + "name"
)

// Placement is where and under what identity a pod runs, in
// provider-neutral terms. Site policy (network, firewall, IAM,
// encryption) lives in the provider-native template it points at;
// every field is optional and unset means "provider/template default".
type Placement struct {
	// Template is a provider-native launch template / profile
	// reference; TemplateVersion pins its version.
	Template        string `json:"template,omitempty" yaml:"template,omitempty"`
	TemplateVersion string `json:"template_version,omitempty" yaml:"template_version,omitempty"`
	// Network is a subnet / VPC / network id.
	Network string `json:"network,omitempty" yaml:"network,omitempty"`
	// Firewalls are security groups / firewall rules / tags.
	Firewalls []string `json:"firewalls,omitempty" yaml:"firewalls,omitempty"`
	// IdentityProfile is an IAM instance profile / service account.
	IdentityProfile string `json:"identity_profile,omitempty" yaml:"identity_profile,omitempty"`
	// Labels merge with pod's own management labels (always present).
	Labels map[string]string `json:"labels,omitempty" yaml:"labels,omitempty"`
	// PublicIP: nil = provider default.
	PublicIP *bool `json:"public_ip,omitempty" yaml:"public_ip,omitempty"`
	// Connect is public (default), private, or host.
	Connect string `json:"connect,omitempty" yaml:"connect,omitempty"`
	// ConnectHost is the host template for Connect == "host";
	// placeholders {id}, {name}, {label:KEY}.
	ConnectHost string `json:"connect_host,omitempty" yaml:"connect_host,omitempty"`
}

// PlacementCapable is implemented by adapters that honour some
// placement fields. Adapters without it support none.
type PlacementCapable interface {
	PlacementSupport() []PlacementField
}

var (
	versionRe = regexp.MustCompile(`^[A-Za-z0-9$._-]+$`)
	hostRe    = regexp.MustCompile(`^[A-Za-z0-9._{}:-]+$`)
	phRe      = regexp.MustCompile(`\{([^{}]*)\}`)
)

// Fields lists the fields that are set, in a stable order.
func (p *Placement) Fields() []PlacementField {
	if p == nil {
		return nil
	}
	var out []PlacementField
	if p.Template != "" || p.TemplateVersion != "" {
		out = append(out, PlacementTemplate)
	}
	if p.Network != "" {
		out = append(out, PlacementNetwork)
	}
	if len(p.Firewalls) > 0 {
		out = append(out, PlacementFirewalls)
	}
	if p.IdentityProfile != "" {
		out = append(out, PlacementIdentityProfile)
	}
	if len(p.Labels) > 0 {
		out = append(out, PlacementLabels)
	}
	if p.PublicIP != nil {
		out = append(out, PlacementPublicIP)
	}
	if p.Connect != "" || p.ConnectHost != "" {
		out = append(out, PlacementConnect)
	}
	return out
}

// Validate checks provider-neutral rules; provider-native id
// formats are the adapter's concern. A nil Placement is valid.
func (p *Placement) Validate() error {
	if p == nil {
		return nil
	}
	if p.TemplateVersion != "" {
		if p.Template == "" {
			return fmt.Errorf("placement.template_version requires placement.template")
		}
		if !versionRe.MatchString(p.TemplateVersion) {
			return fmt.Errorf("placement.template_version %q is not a valid version", p.TemplateVersion)
		}
	}
	for _, f := range p.Firewalls {
		if strings.TrimSpace(f) == "" {
			return fmt.Errorf("placement.firewalls: empty entry")
		}
	}
	for k := range p.Labels {
		if strings.TrimSpace(k) == "" {
			return fmt.Errorf("placement.labels: empty label key")
		}
		if strings.HasPrefix(k, LabelPrefix) {
			return fmt.Errorf("placement.labels: key %q is reserved for pod (prefix %q)", k, LabelPrefix)
		}
	}
	switch p.Connect {
	case "", ConnectPublic, ConnectPrivate:
		if p.ConnectHost != "" {
			return fmt.Errorf("placement.connect_host requires placement.connect: host")
		}
	case ConnectHost:
		if p.ConnectHost == "" {
			return fmt.Errorf("placement.connect: host requires placement.connect_host")
		}
		if !hostRe.MatchString(p.ConnectHost) {
			return fmt.Errorf("placement.connect_host %q: invalid characters", p.ConnectHost)
		}
		for _, m := range phRe.FindAllStringSubmatch(p.ConnectHost, -1) {
			if !validPlaceholder(m[1]) {
				return fmt.Errorf("placement.connect_host: unknown placeholder {%s} (want {id}, {name}, {label:KEY})", m[1])
			}
		}
		if strings.ContainsAny(phRe.ReplaceAllString(p.ConnectHost, ""), "{}") {
			return fmt.Errorf("placement.connect_host %q: unbalanced braces", p.ConnectHost)
		}
	default:
		return fmt.Errorf("placement.connect %q: want %s, %s or %s",
			p.Connect, ConnectPublic, ConnectPrivate, ConnectHost)
	}
	return nil
}

func validPlaceholder(s string) bool {
	if s == "id" || s == "name" {
		return true
	}
	k, ok := strings.CutPrefix(s, "label:")
	return ok && k != ""
}

// CheckPlacement refuses any set placement field the adapter does
// not declare support for. Silently skipping one (a firewall, say)
// would be a security bug.
func CheckPlacement(a Adapter, p *Placement) error {
	if err := p.Validate(); err != nil {
		return err
	}
	set := p.Fields()
	if len(set) == 0 {
		return nil
	}
	supported := map[PlacementField]bool{}
	if c, ok := a.(PlacementCapable); ok {
		for _, f := range c.PlacementSupport() {
			supported[f] = true
		}
	}
	for _, f := range set {
		if !supported[f] {
			return fmt.Errorf("adapter %q does not support placement field %q; remove it from the spec",
				a.Provider().String(), f)
		}
	}
	return nil
}

// Mode returns the connect mode, defaulting to public.
func (p *Placement) Mode() string {
	if p == nil || p.Connect == "" {
		return ConnectPublic
	}
	return p.Connect
}

// AllLabels merges user labels with pod's own management labels,
// which always win and are always present.
func (p *Placement) AllLabels(podName string) map[string]string {
	out := map[string]string{}
	if p != nil {
		for k, v := range p.Labels {
			out[k] = v
		}
	}
	out[LabelManaged] = "true"
	if podName != "" {
		out[LabelName] = podName
	}
	return out
}

// SortedKeys returns the map's keys in order.
func SortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// HostVars supplies placeholder values for ResolveHost. Label is
// called only when the template uses {label:KEY}.
type HostVars struct {
	ID, Name string
	Label    func(key string) (string, error)
}

// ResolveHost expands the connect_host template.
func (p *Placement) ResolveHost(v HostVars) (string, error) {
	var rerr error
	out := phRe.ReplaceAllStringFunc(p.ConnectHost, func(m string) string {
		ph := m[1 : len(m)-1]
		var val string
		switch ph {
		case "id":
			val = v.ID
		case "name":
			val = v.Name
		default:
			key := strings.TrimPrefix(ph, "label:")
			if v.Label == nil {
				rerr = fmt.Errorf("connect_host: {%s} not resolvable by this adapter", ph)
				return m
			}
			l, err := v.Label(key)
			if err != nil {
				rerr = err
				return m
			}
			val = l
		}
		if val == "" && rerr == nil {
			rerr = fmt.Errorf("connect_host: {%s} is empty for this pod", ph)
		}
		return val
	})
	if rerr != nil {
		return "", rerr
	}
	return out, nil
}

type placementKey struct{}

type placementCtx struct {
	p    *Placement
	name string
}

// WithPod attaches a stored pod's spec overrides and placement (and
// name, for connect_host) to ctx so adapters can read them in
// verbs that only receive the instance id.
func WithPod(ctx context.Context, pod *Pod) context.Context {
	ctx = WithOverrides(ctx, pod.Spec.Overrides)
	return context.WithValue(ctx, placementKey{},
		placementCtx{p: pod.Spec.Placement, name: pod.Name})
}

// PlacementFromContext returns the pod's placement and name; nil
// placement when absent.
func PlacementFromContext(ctx context.Context) (*Placement, string) {
	v, _ := ctx.Value(placementKey{}).(placementCtx)
	return v.p, v.name
}
