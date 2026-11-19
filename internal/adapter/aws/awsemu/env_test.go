package awsemu

import (
	"slices"
	"strings"
	"testing"
)

func has(env []string, kv string) bool { return slices.Contains(env, kv) }

func TestServerArgsTelemetryOff(t *testing.T) {
	got := strings.Join(ServerArgs(9297), " ")
	if got != "-p 9297 --telemetry off" {
		t.Fatalf("args = %q", got)
	}
	if !has(ServerEnv("/h"), "EMULATOR_TELEMETRY=off") {
		t.Fatal("server env lacks EMULATOR_TELEMETRY=off")
	}
}

func TestDockerfileTelemetryOffAndPinned(t *testing.T) {
	d := string(dockerfile)
	for _, w := range []string{
		"EMULATOR_TELEMETRY=off",
		`"--telemetry", "off"`,
		"${EMULATOR_VERSION}",
		"awscli-2",
	} {
		if !strings.Contains(d, w) {
			t.Errorf("Dockerfile missing %q", w)
		}
	}
	if !strings.HasSuffix(ImageTag, ":"+Version) || !strings.HasPrefix(ImageTag, NamePrefix) {
		t.Errorf("ImageTag = %q", ImageTag)
	}
}

func TestClientEnvDropsRealAWSVariables(t *testing.T) {
	inherited := []string{
		"PATH=/usr/bin",
		"HOME=/real/home",
		"AWS_ACCESS_KEY_ID=AKIAREAL",
		"AWS_SECRET_ACCESS_KEY=realsecret",
		"AWS_SESSION_TOKEN=realtoken",
		"AWS_PROFILE=prod",
		"AWS_ENDPOINT_URL=https://elsewhere",
		"AWS_CA_BUNDLE=/real/ca.pem",
		"AWS_ROLE_ARN=arn:aws:iam::1:role/x",
	}
	f := FilesFor("/h", 9297)
	env := ClientEnv(inherited, []string{"PATH"}, "https://127.0.0.1:9297", f)

	for _, kv := range env {
		for _, bad := range []string{"AKIAREAL", "realsecret", "realtoken", "prod", "elsewhere", "/real/", "role/x"} {
			if strings.Contains(kv, bad) {
				t.Errorf("env leaks %q via %q", bad, kv)
			}
		}
	}
	for _, name := range []string{"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN", "AWS_PROFILE", "AWS_ROLE_ARN"} {
		for _, kv := range env {
			if strings.HasPrefix(kv, name+"=") {
				t.Errorf("env carries %s", name)
			}
		}
	}
	for _, want := range []string{
		"PATH=/usr/bin",
		"AWS_ENDPOINT_URL=https://127.0.0.1:9297",
		"AWS_SHARED_CREDENTIALS_FILE=/h/.aws/emulator/9297/emulator_credentials",
		"AWS_CONFIG_FILE=/h/.aws/emulator/9297/config",
		"AWS_CA_BUNDLE=/h/.aws/emulator/9297/ca.pem",
		"AWS_EC2_METADATA_DISABLED=true",
		"AWS_DISABLE_HOST_PREFIX_INJECTION=true",
		"AWS_REGION=us-east-1",
		"AWS_DEFAULT_REGION=us-east-1",
	} {
		if !has(env, want) {
			t.Errorf("env lacks %q", want)
		}
	}
}

func TestScrubNeverKeepsAWSEvenIfAsked(t *testing.T) {
	got := Scrub([]string{"AWS_PROFILE=x", "PATH=/b"}, []string{"AWS_PROFILE", "PATH"})
	if len(got) != 1 || got[0] != "PATH=/b" {
		t.Fatalf("got %v", got)
	}
}

func TestRemoveContainerRefusesForeignNames(t *testing.T) {
	// Must return without invoking docker; a foreign name is a no-op.
	removeContainer("some-other-container")
	removeContainer(NamePrefix) // prefix alone, no suffix
}
