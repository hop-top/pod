package aws

import (
	"context"
	"reflect"
	"strings"
	"testing"

	poddomain "hop.top/pod/internal/domain"
)

const runOut = `{"Instances":[{"InstanceId":"i-0aaa"}]}`

// podTags is the tag-specifications argument for a pod named "web"
// with no user tags: instance and volume both carry pod's own tags.
const podTags = `[{"ResourceType":"instance","Tags":[` +
	`{"Key":"pod:managed","Value":"true"},{"Key":"pod:name","Value":"web"}]},` +
	`{"ResourceType":"volume","Tags":[` +
	`{"Key":"pod:managed","Value":"true"},{"Key":"pod:name","Value":"web"}]}]`

func bp(b bool) *bool { return &b }

func createArgv(t *testing.T, pl *poddomain.Placement, ov map[string]any, spec poddomain.PodSpec) []string {
	t.Helper()
	f := &connFake{stdout: runOut}
	spec.Name = "web"
	spec.Overrides = ov
	spec.Placement = pl
	if _, _, err := New(WithRunner(f)).Create(context.Background(), spec); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if len(f.calls) != 1 {
		t.Fatalf("calls = %d; want 1", len(f.calls))
	}
	return f.calls[0]
}

func wantArgv(t *testing.T, got []string, want ...string) {
	t.Helper()
	want = append([]string{"aws"}, want...)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("argv mismatch\n got: %q\nwant: %q", got, want)
	}
}

func TestCreate_NoTemplateKeepsDefaults(t *testing.T) {
	got := createArgv(t, nil, nil, poddomain.PodSpec{CPU: 2, RAM: 4})
	wantArgv(t, got,
		"ec2", "run-instances",
		"--image-id", "ami-xxxxxxxx",
		"--instance-type", "t2.medium",
		"--count", "1", "--output", "json",
		"--tag-specifications", podTags,
	)
}

func TestCreate_TemplateOnlyOverridesNothing(t *testing.T) {
	got := createArgv(t, &poddomain.Placement{Template: "site-gpu"}, nil,
		poddomain.PodSpec{CPU: 2, RAM: 4})
	wantArgv(t, got,
		"ec2", "run-instances",
		"--launch-template", "LaunchTemplateName=site-gpu",
		"--count", "1", "--output", "json",
		"--tag-specifications", podTags,
	)
}

func TestCreate_TemplateByIDAndVersion(t *testing.T) {
	for _, tc := range []struct{ id, ver, want string }{
		{"lt-0abc123def", "$Latest", "LaunchTemplateId=lt-0abc123def,Version=$Latest"},
		{"site-gpu", "$Default", "LaunchTemplateName=site-gpu,Version=$Default"},
		{"site-gpu", "7", "LaunchTemplateName=site-gpu,Version=7"},
	} {
		got := createArgv(t, &poddomain.Placement{Template: tc.id, TemplateVersion: tc.ver},
			nil, poddomain.PodSpec{})
		wantArgv(t, got,
			"ec2", "run-instances",
			"--launch-template", tc.want,
			"--count", "1", "--output", "json",
			"--tag-specifications", podTags,
		)
	}
}

func TestCreate_TemplateWithExplicitOverrides(t *testing.T) {
	ov := map[string]any{
		"aws.instance_type": "g5.xlarge",
		"aws.image_id":      "ami-0123",
		"aws.key_name":      "ops",
		"aws.region":        "ca-central-1",
	}
	got := createArgv(t, &poddomain.Placement{Template: "site-gpu"}, ov, poddomain.PodSpec{})
	wantArgv(t, got,
		"ec2", "run-instances",
		"--launch-template", "LaunchTemplateName=site-gpu",
		"--image-id", "ami-0123",
		"--instance-type", "g5.xlarge",
		"--key-name", "ops",
		"--count", "1", "--output", "json",
		"--tag-specifications", podTags,
		"--region", "ca-central-1",
	)
}

func TestCreate_TemplateSpecImageIsExplicit(t *testing.T) {
	got := createArgv(t, &poddomain.Placement{Template: "t1x"}, nil,
		poddomain.PodSpec{Image: "ami-0999"})
	wantArgv(t, got,
		"ec2", "run-instances",
		"--launch-template", "LaunchTemplateName=t1x",
		"--image-id", "ami-0999",
		"--count", "1", "--output", "json",
		"--tag-specifications", podTags,
	)
}

func TestCreate_TemplateSubnetSGsNoPublicIP(t *testing.T) {
	pl := &poddomain.Placement{
		Template: "site-gpu", TemplateVersion: "$Default",
		Network:         "subnet-0a1",
		Firewalls:       []string{"sg-1", "sg-2"},
		IdentityProfile: "pod-role",
		PublicIP:        bp(false),
	}
	got := createArgv(t, pl, nil, poddomain.PodSpec{})
	wantArgv(t, got,
		"ec2", "run-instances",
		"--launch-template", "LaunchTemplateName=site-gpu,Version=$Default",
		"--subnet-id", "subnet-0a1",
		"--security-group-ids", "sg-1", "sg-2",
		"--iam-instance-profile", "Name=pod-role",
		"--no-associate-public-ip-address",
		"--count", "1", "--output", "json",
		"--tag-specifications", podTags,
	)
}

func TestCreate_PublicIPTrueAndUnset(t *testing.T) {
	got := strings.Join(createArgv(t, &poddomain.Placement{PublicIP: bp(true)}, nil,
		poddomain.PodSpec{Image: "ami-1"}), " ")
	if !strings.Contains(got, " --associate-public-ip-address ") {
		t.Errorf("argv = %s", got)
	}
	got = strings.Join(createArgv(t, &poddomain.Placement{Network: "subnet-0a1"}, nil,
		poddomain.PodSpec{Image: "ami-1"}), " ")
	if strings.Contains(got, "associate-public-ip-address") {
		t.Errorf("unset public_ip emitted a flag: %s", got)
	}
}

func TestCreate_InstanceProfileARN(t *testing.T) {
	arn := "arn:aws:iam::123456789012:instance-profile/pod-role"
	got := createArgv(t, &poddomain.Placement{IdentityProfile: arn}, nil,
		poddomain.PodSpec{Image: "ami-1"})
	if !strings.Contains(strings.Join(got, " "), "--iam-instance-profile Arn="+arn+" ") {
		t.Errorf("argv = %q", got)
	}
}

func TestCreate_NoTemplatePlacementFlags(t *testing.T) {
	pl := &poddomain.Placement{Network: "subnet-0a1", PublicIP: bp(false)}
	got := createArgv(t, pl, nil, poddomain.PodSpec{Image: "ami-1", CPU: 1, RAM: 1})
	wantArgv(t, got,
		"ec2", "run-instances",
		"--image-id", "ami-1",
		"--instance-type", "t2.micro",
		"--subnet-id", "subnet-0a1",
		"--no-associate-public-ip-address",
		"--count", "1", "--output", "json",
		"--tag-specifications", podTags,
	)
}

func TestCreate_LabelsMergeWithPodLabels(t *testing.T) {
	pl := &poddomain.Placement{Template: "site-gpu",
		Labels: map[string]string{"team": "ml", "env": "stag"}}
	got := createArgv(t, pl, nil, poddomain.PodSpec{})
	tags := `[{"Key":"env","Value":"stag"},{"Key":"pod:managed","Value":"true"},` +
		`{"Key":"pod:name","Value":"web"},{"Key":"team","Value":"ml"}]`
	want := `[{"ResourceType":"instance","Tags":` + tags +
		`},{"ResourceType":"volume","Tags":` + tags + `}]`
	wantArgv(t, got,
		"ec2", "run-instances",
		"--launch-template", "LaunchTemplateName=site-gpu",
		"--count", "1", "--output", "json",
		"--tag-specifications", want,
	)
}

func TestCreate_UnnamedPodStillTagged(t *testing.T) {
	f := &connFake{stdout: runOut}
	_, _, err := New(WithRunner(f)).Create(context.Background(), poddomain.PodSpec{})
	if err != nil {
		t.Fatal(err)
	}
	l := f.line(0)
	if !strings.Contains(l, `{"Key":"pod:managed","Value":"true"}`) ||
		strings.Contains(l, "pod:name") {
		t.Errorf("argv = %s", l)
	}
}

func TestCreate_ValidationErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		pl   *poddomain.Placement
		ov   map[string]any
		want string
	}{
		{"version without template", &poddomain.Placement{TemplateVersion: "$Latest"}, nil,
			"requires placement.template"},
		{"bad version", &poddomain.Placement{Template: "t1x", TemplateVersion: "latest"}, nil,
			"template_version"},
		{"template with comma", &poddomain.Placement{Template: "a,Version=1"}, nil,
			"invalid launch template"},
		{"bad subnet", &poddomain.Placement{Network: "vpc-1"}, nil, "placement.network"},
		{"bad sg", &poddomain.Placement{Firewalls: []string{"sg-1", "nope"}}, nil,
			"placement.firewalls"},
		{"reserved label", &poddomain.Placement{Labels: map[string]string{"pod:managed": "x"}}, nil,
			"reserved"},
		{"bad connect", &poddomain.Placement{Connect: "mesh"}, nil, "placement.connect"},
		{"override not string", nil, map[string]any{"aws.instance_type": 5},
			"aws.instance_type must be a string"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &connFake{stdout: runOut}
			_, _, err := New(WithRunner(f)).Create(context.Background(),
				poddomain.PodSpec{Name: "web", Overrides: tc.ov, Placement: tc.pl})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v; want containing %q", err, tc.want)
			}
			if len(f.calls) != 0 {
				t.Errorf("aws ran despite invalid config: %v", f.calls)
			}
		})
	}
}

func TestPlacementSupport_Everything(t *testing.T) {
	var a poddomain.Adapter = New()
	c, ok := a.(poddomain.PlacementCapable)
	if !ok {
		t.Fatal("aws adapter is not PlacementCapable")
	}
	full := &poddomain.Placement{Template: "t1x", Network: "subnet-1",
		Firewalls: []string{"sg-1"}, IdentityProfile: "p",
		Labels: map[string]string{"a": "b"}, PublicIP: bp(false),
		Connect: poddomain.ConnectPrivate}
	if len(c.PlacementSupport()) != len(full.Fields()) {
		t.Errorf("support %v; set %v", c.PlacementSupport(), full.Fields())
	}
	if err := poddomain.CheckPlacement(a, full); err != nil {
		t.Errorf("CheckPlacement: %v", err)
	}
}

func connectCtx(pl *poddomain.Placement, name string) context.Context {
	return poddomain.WithPod(context.Background(), &poddomain.Pod{
		Name: name, Spec: poddomain.PodSpec{Placement: pl}})
}

func TestConnect_PrivateAddress(t *testing.T) {
	f := &connFake{stdout: "10.0.3.9\n"}
	ctx := connectCtx(&poddomain.Placement{Connect: poddomain.ConnectPrivate}, "web")
	conn, err := New(WithRunner(f)).Connect(ctx, "i-0abc")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if cfg := conn.SSHConfig(); cfg.Host != "10.0.3.9" {
		t.Errorf("cfg = %+v", cfg)
	}
	l := f.line(0)
	if !strings.Contains(l, "Reservations[0].Instances[0].PrivateIpAddress") ||
		strings.Contains(l, "PublicIpAddress") {
		t.Errorf("lookup = %s", l)
	}
}

func TestConnect_PublicIsExplicitDefault(t *testing.T) {
	f := &connFake{stdout: "203.0.113.7\tNone\n"}
	ctx := connectCtx(&poddomain.Placement{Connect: poddomain.ConnectPublic}, "web")
	if _, err := New(WithRunner(f)).Connect(ctx, "i-0abc"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.line(0), "[PublicIpAddress,PublicDnsName]") {
		t.Errorf("lookup = %s", f.line(0))
	}
}

func TestConnect_PrivateNoAddressIsError(t *testing.T) {
	f := &connFake{stdout: "None\n"}
	ctx := connectCtx(&poddomain.Placement{Connect: poddomain.ConnectPrivate}, "web")
	conn, err := New(WithRunner(f)).Connect(ctx, "i-0abc")
	if err == nil || conn != nil || !strings.Contains(err.Error(), "private") {
		t.Fatalf("conn=%v err=%v", conn, err)
	}
}

func TestConnect_BadPlacementRefused(t *testing.T) {
	f := &connFake{}
	ctx := connectCtx(&poddomain.Placement{Connect: "mesh"}, "web")
	if _, err := New(WithRunner(f)).Connect(ctx, "i-0abc"); err == nil {
		t.Fatal("bad mode accepted")
	}
	if len(f.calls) != 0 {
		t.Errorf("provider CLI ran: %v", f.calls)
	}
}

func TestConnect_HostTemplateNoAWSCall(t *testing.T) {
	f := &connFake{}
	ctx := connectCtx(&poddomain.Placement{Connect: poddomain.ConnectHost,
		ConnectHost: "pod-{name}.mesh"}, "web")
	conn, err := New(WithRunner(f)).Connect(ctx, "i-0abc")
	if err != nil {
		t.Fatal(err)
	}
	if cfg := conn.SSHConfig(); cfg.Host != "pod-web.mesh" {
		t.Errorf("cfg = %+v", cfg)
	}
	if len(f.calls) != 0 {
		t.Errorf("aws ran: %v", f.calls)
	}
}

func TestConnect_HostTemplateLabelFromInstanceTag(t *testing.T) {
	f := &connFake{stdout: "gpu-7\n"}
	ctx := connectCtx(&poddomain.Placement{Connect: poddomain.ConnectHost,
		ConnectHost: "{label:mesh-name}.{id}.mesh"}, "web")
	conn, err := New(WithRunner(f)).Connect(ctx, "i-0abc")
	if err != nil {
		t.Fatal(err)
	}
	if cfg := conn.SSHConfig(); cfg.Host != "gpu-7.i-0abc.mesh" {
		t.Errorf("cfg = %+v", cfg)
	}
	if len(f.calls) != 1 || !strings.Contains(f.line(0),
		"Tags[?Key==`mesh-name`].Value | [0]") {
		t.Errorf("calls = %v", f.calls)
	}
}

func TestConnect_HostTemplateMissingTagIsError(t *testing.T) {
	f := &connFake{stdout: "None\n"}
	ctx := connectCtx(&poddomain.Placement{Connect: poddomain.ConnectHost,
		ConnectHost: "{label:zone}.mesh"}, "web")
	if _, err := New(WithRunner(f)).Connect(ctx, "i-0abc"); err == nil ||
		!strings.Contains(err.Error(), "zone") {
		t.Fatalf("err = %v", err)
	}
}
