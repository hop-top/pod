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

func createArgv(t *testing.T, ov map[string]any, spec poddomain.PodSpec) []string {
	t.Helper()
	f := &connFake{stdout: runOut}
	spec.Name = "web"
	spec.Overrides = ov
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
	got := createArgv(t, nil, poddomain.PodSpec{CPU: 2, RAM: 4})
	wantArgv(t, got,
		"ec2", "run-instances",
		"--image-id", "ami-xxxxxxxx",
		"--instance-type", "t2.medium",
		"--count", "1", "--output", "json",
		"--tag-specifications", podTags,
	)
}

func TestCreate_TemplateOnlyOverridesNothing(t *testing.T) {
	// No image, no instance type: the template owns both. CPU/RAM
	// must not trigger the t2 default either.
	got := createArgv(t, map[string]any{"aws.launch_template": "site-gpu"},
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
		ov := map[string]any{
			"aws.launch_template":         tc.id,
			"aws.launch_template_version": tc.ver,
		}
		got := createArgv(t, ov, poddomain.PodSpec{})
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
		"aws.launch_template": "site-gpu",
		"aws.instance_type":   "g5.xlarge",
		"aws.image_id":        "ami-0123",
		"aws.key_name":        "ops",
		"aws.region":          "ca-central-1",
	}
	got := createArgv(t, ov, poddomain.PodSpec{})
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
	got := createArgv(t, map[string]any{"aws.launch_template": "t1x"},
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
	ov := map[string]any{
		"aws.launch_template":         "site-gpu",
		"aws.subnet_id":               "subnet-0a1",
		"aws.security_group_ids":      []any{"sg-1", "sg-2"},
		"aws.instance_profile":        "pod-role",
		"aws.no_public_ip":            true,
		"aws.launch_template_version": "$Default",
	}
	got := createArgv(t, ov, poddomain.PodSpec{})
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

func TestCreate_SecurityGroupsAsCommaString(t *testing.T) {
	got := createArgv(t, map[string]any{"aws.security_group_ids": "sg-1, sg-2"},
		poddomain.PodSpec{Image: "ami-1"})
	if !strings.Contains(strings.Join(got, " "), "--security-group-ids sg-1 sg-2 ") {
		t.Errorf("argv = %q", got)
	}
}

func TestCreate_InstanceProfileARN(t *testing.T) {
	arn := "arn:aws:iam::123456789012:instance-profile/pod-role"
	got := createArgv(t, map[string]any{"aws.instance_profile": arn},
		poddomain.PodSpec{Image: "ami-1"})
	if !strings.Contains(strings.Join(got, " "), "--iam-instance-profile Arn="+arn+" ") {
		t.Errorf("argv = %q", got)
	}
}

func TestCreate_NoTemplatePlacementFlags(t *testing.T) {
	ov := map[string]any{
		"aws.subnet_id": "subnet-0a1", "aws.no_public_ip": true,
	}
	got := createArgv(t, ov, poddomain.PodSpec{Image: "ami-1", CPU: 1, RAM: 1})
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

func TestCreate_TagsMergeWithPodTags(t *testing.T) {
	ov := map[string]any{
		"aws.launch_template": "site-gpu",
		"aws.tags": map[string]any{
			"team": "ml", "env": "stag",
		},
	}
	got := createArgv(t, ov, poddomain.PodSpec{})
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

func TestCreate_TagsAsKeyValueList(t *testing.T) {
	ov := map[string]any{"aws.tags": []any{"team=ml", "note=a=b,c"}}
	got := strings.Join(createArgv(t, ov, poddomain.PodSpec{Image: "ami-1"}), " ")
	for _, w := range []string{
		`{"Key":"team","Value":"ml"}`, `{"Key":"note","Value":"a=b,c"}`,
		`{"Key":"pod:managed","Value":"true"}`,
	} {
		if !strings.Contains(got, w) {
			t.Errorf("argv lacks %s: %s", w, got)
		}
	}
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
		ov   map[string]any
		want string
	}{
		{"version without template",
			map[string]any{"aws.launch_template_version": "$Latest"},
			"aws.launch_template_version requires aws.launch_template"},
		{"bad version",
			map[string]any{"aws.launch_template": "t1x", "aws.launch_template_version": "latest"},
			"aws.launch_template_version"},
		{"template not a string",
			map[string]any{"aws.launch_template": 5},
			"aws.launch_template must be a string"},
		{"template with comma",
			map[string]any{"aws.launch_template": "a,Version=1"},
			"invalid launch template"},
		{"bad subnet",
			map[string]any{"aws.subnet_id": "vpc-1"},
			"aws.subnet_id"},
		{"bad sg",
			map[string]any{"aws.security_group_ids": []any{"sg-1", "nope"}},
			"aws.security_group_ids"},
		{"no_public_ip not bool",
			map[string]any{"aws.no_public_ip": "yes"},
			"aws.no_public_ip must be a bool"},
		{"tag without equals",
			map[string]any{"aws.tags": []any{"team"}},
			"aws.tags"},
		{"reserved tag",
			map[string]any{"aws.tags": map[string]any{"pod:managed": "false"}},
			"reserved"},
		{"empty tag key",
			map[string]any{"aws.tags": map[string]any{"": "x"}},
			"aws.tags"},
		{"bad connect address",
			map[string]any{"aws.connect_address": "mesh"},
			"aws.connect_address"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &connFake{stdout: runOut}
			_, _, err := New(WithRunner(f)).Create(context.Background(),
				poddomain.PodSpec{Name: "web", Overrides: tc.ov})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v; want containing %q", err, tc.want)
			}
			if len(f.calls) != 0 {
				t.Errorf("aws ran despite invalid config: %v", f.calls)
			}
		})
	}
}

func TestConnect_PrivateAddress(t *testing.T) {
	f := &connFake{stdout: "10.0.3.9\n"}
	ctx := poddomain.WithOverrides(context.Background(),
		map[string]any{"aws.connect_address": "private"})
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
	ctx := poddomain.WithOverrides(context.Background(),
		map[string]any{"aws.connect_address": "public"})
	if _, err := New(WithRunner(f)).Connect(ctx, "i-0abc"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(f.line(0), "[PublicIpAddress,PublicDnsName]") {
		t.Errorf("lookup = %s", f.line(0))
	}
}

func TestConnect_PrivateNoAddressIsError(t *testing.T) {
	f := &connFake{stdout: "None\n"}
	ctx := poddomain.WithOverrides(context.Background(),
		map[string]any{"aws.connect_address": "private"})
	conn, err := New(WithRunner(f)).Connect(ctx, "i-0abc")
	if err == nil || conn != nil {
		t.Fatalf("conn=%v err=%v", conn, err)
	}
	if !strings.Contains(err.Error(), "private") {
		t.Errorf("err = %v", err)
	}
}

func TestConnect_BadAddressModeRefused(t *testing.T) {
	f := &connFake{}
	ctx := poddomain.WithOverrides(context.Background(),
		map[string]any{"aws.connect_address": "mesh"})
	if _, err := New(WithRunner(f)).Connect(ctx, "i-0abc"); err == nil {
		t.Fatal("bad mode accepted")
	}
	if len(f.calls) != 0 {
		t.Errorf("provider CLI ran: %v", f.calls)
	}
}
