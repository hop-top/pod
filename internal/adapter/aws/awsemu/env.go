// Package awsemu starts the aws-emulator for integration tests of
// the aws adapter and hands back the environment and command runner
// that point the real aws CLI at it. Nothing here talks to AWS.
//
// Two backends, chosen automatically (override with AWSEMU_MODE):
//
//   - native: aws-emulator and aws on PATH (Linux packages in CI),
//     emulator bound to a free 127.0.0.1 port, CLI run on the host.
//   - docker: a self-built image of the pinned release; the aws CLI
//     runs inside the container through docker exec, so the container
//     needs no network (--network none) and publishes no port.
//
// Telemetry is always off: both the flag and the environment variable.
package awsemu

import (
	"fmt"
	"path"
	"strings"
)

// Version is the pinned emulator release.
const Version = "1.0.523"

// NamePrefix prefixes every Docker object the harness creates; teardown
// refuses names without it.
const NamePrefix = "pod-emu-test"

// ImageTag is the locally built image.
const ImageTag = NamePrefix + ":" + Version

// ContainerPort is the port the emulator listens on inside the
// container.
const ContainerPort = 9297

// Region is the only region the emulator serves.
const Region = "us-east-1"

// ServerArgs returns the aws-emulator argv (without the binary name).
func ServerArgs(port int) []string {
	return []string{"-p", fmt.Sprint(port), "--telemetry", "off"}
}

// ServerEnv returns the environment the emulator process runs with.
func ServerEnv(home string) []string {
	return []string{
		"HOME=" + home,
		"EMULATOR_TELEMETRY=off",
	}
}

// Files locates the files the emulator writes at start.
type Files struct {
	Dir string // <home>/.aws/emulator/<port>
}

// FilesFor returns the emulator's file layout for a home and port.
func FilesFor(home string, port int) Files {
	return Files{Dir: path.Join(home, ".aws", "emulator", fmt.Sprint(port))}
}

func (f Files) CA() string          { return path.Join(f.Dir, "ca.pem") }
func (f Files) Credentials() string { return path.Join(f.Dir, "emulator_credentials") }
func (f Files) Config() string      { return path.Join(f.Dir, "config") }

// ClientEnv returns the environment for the aws CLI: the emulator's
// endpoint, credentials, config and CA, and nothing inherited from the
// caller beyond keep (typically PATH). Every AWS_* variable of the
// caller is dropped, so real credentials, profiles and tokens cannot
// reach the CLI.
func ClientEnv(inherited []string, keep []string, endpoint string, f Files) []string {
	out := Scrub(inherited, keep)
	return append(out,
		"AWS_ENDPOINT_URL="+endpoint,
		"AWS_SHARED_CREDENTIALS_FILE="+f.Credentials(),
		"AWS_CONFIG_FILE="+f.Config(),
		"AWS_CA_BUNDLE="+f.CA(),
		"AWS_EC2_METADATA_DISABLED=true",
		"AWS_DISABLE_HOST_PREFIX_INJECTION=true",
		"AWS_REGION="+Region,
		"AWS_DEFAULT_REGION="+Region,
		"AWS_PAGER=",
	)
}

// Scrub returns the inherited variables whose names are in keep,
// dropping everything else (so also every AWS_* variable).
func Scrub(inherited, keep []string) []string {
	want := make(map[string]bool, len(keep))
	for _, k := range keep {
		want[k] = true
	}
	var out []string
	for _, kv := range inherited {
		name, _, ok := strings.Cut(kv, "=")
		if ok && want[name] && !strings.HasPrefix(name, "AWS_") {
			out = append(out, kv)
		}
	}
	return out
}
