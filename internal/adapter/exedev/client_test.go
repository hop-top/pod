package exedev

import (
	"context"
	"errors"
	"strings"
	"testing"

	poddomain "hop.top/pod/internal/domain"
)

// Probe fixtures, shapes verbatim from the design doc's
// "Verified surface" table (live probe 2026-08-24).
const (
	cmdNewFixture = `{"vm_name":"pad",` +
		`"ssh_host":"pad.exe.xyz","ssh_port":22,` +
		`"https_url":"https://pad.exe.dev",` +
		`"proxy_port":8000}`
	cmdLSFixture = `{"vms":[{"vm_name":"pad",` +
		`"status":"running","ssh_host":"pad.exe.xyz",` +
		`"image":"boldsoftware/exeuntu","region":"us-east",` +
		`"allocated_cpus":2,` +
		`"memory_capacity_bytes":8589934592,` +
		`"disk_capacity_bytes":26843545600,` +
		`"created_at":"2026-08-24T10:00:00Z",` +
		`"updated_at":"2026-08-24T10:00:05Z"}]}`
	cmdRMFixture = `{"deleted":["pad"],"failed":[]}`
)

// cmdRecorder is a fake Client that records the command it was
// handed and answers a canned response.
type cmdRecorder struct {
	gotCmd string
	resp   []byte
	err    error
}

func (c *cmdRecorder) Exec(
	_ context.Context, cmd string,
) ([]byte, error) {
	c.gotCmd = cmd
	return c.resp, c.err
}

func TestBuildNewCmd_AllFields(t *testing.T) {
	spec := poddomain.PodSpec{
		Name:  "pad",
		CPU:   4,
		RAM:   16,
		Disk:  50,
		Image: "boldsoftware/exeuntu",
		// Unsorted on purpose: the builder must sort keys.
		EnvVars: map[string]string{"B": "2", "A": "1"},
		Tags:    []string{"prod", "ml"},
		Overrides: map[string]any{
			"exedev.setup_script": "https://exe.dev/setup.sh",
			"exedev.comment":      "ci-runner",
		},
	}
	got, err := buildNewCmd(spec)
	if err != nil {
		t.Fatalf("buildNewCmd() error: %v", err)
	}
	want := "new --name pad --cpu 4 --memory 16GB " +
		"--disk 50GB --image boldsoftware/exeuntu " +
		"--env A=1 --env B=2 --tag prod --tag ml " +
		"--setup-script https://exe.dev/setup.sh " +
		"--comment ci-runner --json"
	if got != want {
		t.Errorf("buildNewCmd()\n got %q\nwant %q", got, want)
	}
}

func TestBuildNewCmd_AllUnset(t *testing.T) {
	// Zero spec omits every flag so server defaults apply.
	got, err := buildNewCmd(poddomain.PodSpec{})
	if err != nil {
		t.Fatalf("buildNewCmd() error: %v", err)
	}
	if got != "new --json" {
		t.Errorf(
			"buildNewCmd() = %q, want %q", got, "new --json",
		)
	}
}

func TestBuildNewCmd_EmptyEnvValue(t *testing.T) {
	// An empty env value is representable as a single K=
	// token; only the key needs validation.
	got, err := buildNewCmd(poddomain.PodSpec{
		EnvVars: map[string]string{"EMPTY": ""},
	})
	if err != nil {
		t.Fatalf("buildNewCmd() error: %v", err)
	}
	if got != "new --env EMPTY= --json" {
		t.Errorf("buildNewCmd() = %q", got)
	}
}

func TestBuildNewCmd_Rejections(t *testing.T) {
	cases := []struct {
		name string
		spec poddomain.PodSpec
		// wantIn must appear in the error so the user can
		// tell which field was rejected.
		wantIn string
	}{
		{"name with space", poddomain.PodSpec{
			Name: "a b",
		}, "name"},
		{"name with semicolon", poddomain.PodSpec{
			Name: "a;b",
		}, "name"},
		{"name with backtick", poddomain.PodSpec{
			Name: "a`b",
		}, "name"},
		{"negative cpu", poddomain.PodSpec{
			CPU: -1,
		}, "cpu"},
		{"negative ram", poddomain.PodSpec{
			RAM: -1,
		}, "ram"},
		{"negative disk", poddomain.PodSpec{
			Disk: -1,
		}, "disk"},
		{"image with substitution", poddomain.PodSpec{
			Image: "img$(id)",
		}, "image"},
		{"env key with space", poddomain.PodSpec{
			EnvVars: map[string]string{"A B": "1"},
		}, "env key"},
		{"env key empty", poddomain.PodSpec{
			EnvVars: map[string]string{"": "1"},
		}, "env key"},
		{"env key with equals", poddomain.PodSpec{
			EnvVars: map[string]string{"A=B": "1"},
		}, "env key"},
		{"env value with space", poddomain.PodSpec{
			EnvVars: map[string]string{"A": "1 2"},
		}, "env value for A"},
		{"env value with pipe", poddomain.PodSpec{
			EnvVars: map[string]string{"A": "1|2"},
		}, "env value for A"},
		{"tag with space", poddomain.PodSpec{
			Tags: []string{"a b"},
		}, "tag"},
		{"tag with ampersand", poddomain.PodSpec{
			Tags: []string{"a&b"},
		}, "tag"},
		{"empty tag", poddomain.PodSpec{
			Tags: []string{""},
		}, "tag"},
		{"setup script with newline", poddomain.PodSpec{
			Overrides: map[string]any{
				"exedev.setup_script": "a\nb",
			},
		}, "exedev.setup_script"},
		{"setup script with space", poddomain.PodSpec{
			Overrides: map[string]any{
				"exedev.setup_script": "a b",
			},
		}, "exedev.setup_script"},
		{"setup script wrong type", poddomain.PodSpec{
			Overrides: map[string]any{
				"exedev.setup_script": 7,
			},
		}, "exedev.setup_script"},
		{"comment with space", poddomain.PodSpec{
			Overrides: map[string]any{
				"exedev.comment": "two words",
			},
		}, "exedev.comment"},
		{"comment with quote", poddomain.PodSpec{
			Overrides: map[string]any{
				"exedev.comment": `a"b`,
			},
		}, "exedev.comment"},
		{"comment wrong type", poddomain.PodSpec{
			Overrides: map[string]any{
				"exedev.comment": true,
			},
		}, "exedev.comment"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := buildNewCmd(tc.spec)
			if err == nil {
				t.Fatalf(
					"buildNewCmd() = %q, want error", got,
				)
			}
			if !strings.Contains(err.Error(), tc.wantIn) {
				t.Errorf(
					"error %q does not name %q",
					err, tc.wantIn,
				)
			}
		})
	}
}

func TestNewVM_DecodesProbeFixture(t *testing.T) {
	rec := &cmdRecorder{resp: []byte(cmdNewFixture)}
	info, err := newVM(
		context.Background(), rec,
		poddomain.PodSpec{Name: "pad"},
	)
	if err != nil {
		t.Fatalf("newVM() error: %v", err)
	}
	if rec.gotCmd != "new --name pad --json" {
		t.Errorf("sent command %q", rec.gotCmd)
	}
	if info.VMName != "pad" {
		t.Errorf("VMName = %q, want %q", info.VMName, "pad")
	}
	if info.SSHHost != "pad.exe.xyz" {
		t.Errorf(
			"SSHHost = %q, want %q",
			info.SSHHost, "pad.exe.xyz",
		)
	}
	if info.SSHPort != 22 {
		t.Errorf("SSHPort = %d, want 22", info.SSHPort)
	}
}

func TestNewVM_BuildErrorNeverSent(t *testing.T) {
	rec := &cmdRecorder{resp: []byte(cmdNewFixture)}
	_, err := newVM(
		context.Background(), rec,
		poddomain.PodSpec{Name: "a b"},
	)
	if err == nil {
		t.Fatal("expected build error")
	}
	if rec.gotCmd != "" {
		t.Errorf(
			"unsafe command reached the client: %q",
			rec.gotCmd,
		)
	}
}

func TestNewVM_ExecError(t *testing.T) {
	boom := errors.New("boom")
	rec := &cmdRecorder{err: boom}
	_, err := newVM(
		context.Background(), rec, poddomain.PodSpec{},
	)
	if !errors.Is(err, boom) {
		t.Fatalf("newVM() error = %v, want %v", err, boom)
	}
}

func TestNewVM_BadJSON(t *testing.T) {
	rec := &cmdRecorder{resp: []byte("not json")}
	_, err := newVM(
		context.Background(), rec, poddomain.PodSpec{},
	)
	if err == nil || !strings.Contains(
		err.Error(), "decoding new response",
	) {
		t.Fatalf("newVM() error = %v", err)
	}
}

func TestNewVM_MissingVMName(t *testing.T) {
	rec := &cmdRecorder{
		resp: []byte(`{"ssh_host":"x.exe.xyz"}`),
	}
	_, err := newVM(
		context.Background(), rec, poddomain.PodSpec{},
	)
	if err == nil || !strings.Contains(
		err.Error(), "missing vm_name",
	) {
		t.Fatalf("newVM() error = %v", err)
	}
}

func TestListVMs_DecodesProbeFixture(t *testing.T) {
	rec := &cmdRecorder{resp: []byte(cmdLSFixture)}
	vms, err := listVMs(context.Background(), rec)
	if err != nil {
		t.Fatalf("listVMs() error: %v", err)
	}
	if rec.gotCmd != "ls --json" {
		t.Errorf("sent command %q", rec.gotCmd)
	}
	if len(vms) != 1 {
		t.Fatalf("got %d vms, want 1", len(vms))
	}
	vm := vms[0]
	if vm.VMName != "pad" {
		t.Errorf("VMName = %q, want %q", vm.VMName, "pad")
	}
	if vm.Status != "running" {
		t.Errorf(
			"Status = %q, want %q", vm.Status, "running",
		)
	}
	if vm.SSHHost != "pad.exe.xyz" {
		t.Errorf(
			"SSHHost = %q, want %q",
			vm.SSHHost, "pad.exe.xyz",
		)
	}
	// `ls` rows carry no ssh_port; the zero value is the
	// documented shape, not an error.
	if vm.SSHPort != 0 {
		t.Errorf("SSHPort = %d, want 0", vm.SSHPort)
	}
}

func TestListVMs_ExecError(t *testing.T) {
	boom := errors.New("boom")
	rec := &cmdRecorder{err: boom}
	_, err := listVMs(context.Background(), rec)
	if !errors.Is(err, boom) {
		t.Fatalf("listVMs() error = %v, want %v", err, boom)
	}
}

func TestListVMs_BadJSON(t *testing.T) {
	rec := &cmdRecorder{resp: []byte("not json")}
	_, err := listVMs(context.Background(), rec)
	if err == nil || !strings.Contains(
		err.Error(), "decoding ls response",
	) {
		t.Fatalf("listVMs() error = %v", err)
	}
}

func TestRemoveVM(t *testing.T) {
	cases := []struct {
		name    string
		resp    string
		wantErr string // empty = success
	}{
		{"deleted", cmdRMFixture, ""},
		{
			"failed non-empty",
			`{"deleted":[],"failed":["pad"]}`,
			"rm failed for pad",
		},
		{
			"missing from deleted",
			`{"deleted":[],"failed":[]}`,
			"not in deleted set",
		},
		{
			"different vm deleted",
			`{"deleted":["other"],"failed":[]}`,
			"not in deleted set",
		},
		{
			"bad json",
			"not json",
			"decoding rm response",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := &cmdRecorder{resp: []byte(tc.resp)}
			err := removeVM(context.Background(), rec, "pad")
			if rec.gotCmd != "rm pad --json" {
				t.Errorf("sent command %q", rec.gotCmd)
			}
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("removeVM() error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(
				err.Error(), tc.wantErr,
			) {
				t.Fatalf(
					"removeVM() error = %v, want it to "+
						"contain %q", err, tc.wantErr,
				)
			}
		})
	}
}

func TestRemoveVM_UnsafeNameNeverSent(t *testing.T) {
	rec := &cmdRecorder{resp: []byte(cmdRMFixture)}
	err := removeVM(context.Background(), rec, "pad;ls")
	if err == nil {
		t.Fatal("expected error for unsafe name")
	}
	if rec.gotCmd != "" {
		t.Errorf(
			"unsafe command reached the client: %q",
			rec.gotCmd,
		)
	}
}

func TestRemoveVM_ExecError(t *testing.T) {
	boom := errors.New("boom")
	rec := &cmdRecorder{err: boom}
	err := removeVM(context.Background(), rec, "pad")
	if !errors.Is(err, boom) {
		t.Fatalf("removeVM() error = %v, want %v", err, boom)
	}
}
