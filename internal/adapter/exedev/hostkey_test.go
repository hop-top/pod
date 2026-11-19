package exedev

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	poddomain "hop.top/pod/internal/domain"
)

func pinFile(t *testing.T) string {
	t.Helper()
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	return filepath.Join(state, "pod", "ssh", "known_hosts", "exedev-pad")
}

func TestConnectorForPinsPerVMName(t *testing.T) {
	file := pinFile(t)
	conn, err := connectorFor(vmInfo{VMName: "pad", SSHHost: "pad.exe.xyz"})
	if err != nil {
		t.Fatal(err)
	}
	cfg := conn.SSHConfig()
	if cfg.KnownHostsFile != file || cfg.HostKeyPolicy != "accept-new" ||
		cfg.HostKeyAlias != "exedev-pad" || cfg.Host != "pad.exe.xyz" {
		t.Errorf("cfg = %+v", cfg)
	}
	fi, err := os.Stat(file)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("pin file: %v %v", fi, err)
	}
	if _, err := connectorFor(vmInfo{VMName: "../x"}); err == nil {
		t.Error("path-escaping vm name accepted")
	}
}

func lax(joined string) bool {
	return strings.Contains(joined, "StrictHostKeyChecking=no") ||
		strings.Contains(joined, "/dev/null")
}

func TestEveryTransportCarriesThePin(t *testing.T) {
	file := pinFile(t)
	conn, err := connectorFor(vmInfo{VMName: "pad", SSHHost: "pad.exe.xyz"})
	if err != nil {
		t.Fatal(err)
	}
	sc := conn.(*sshConnector)
	f := &connFakeRunner{}
	sc.run = f
	var fwd []string
	sc.startForward = func(_ context.Context, a []string) (io.Closer, error) {
		fwd = a
		return io.NopCloser(nil), nil
	}
	ctx := context.Background()
	_, _, _ = conn.Exec(ctx, "true")
	exec := strings.Join(f.lastArgs, " ")
	_ = conn.Upload(ctx, "/l", "/r")
	up := strings.Join(f.lastArgs, " ")
	_ = conn.Download(ctx, "/r", "/l")
	down := strings.Join(f.lastArgs, " ")
	if _, err := conn.Forward(ctx, 1, 2); err != nil {
		t.Fatal(err)
	}
	for who, got := range map[string]string{
		"exec": exec, "upload": up, "download": down,
		"forward": strings.Join(fwd, " "),
	} {
		for _, w := range []string{
			"StrictHostKeyChecking=accept-new",
			"UserKnownHostsFile=" + file,
			"HostKeyAlias=exedev-pad",
		} {
			if !strings.Contains(got, w) {
				t.Errorf("%s lacks %q: %s", who, w, got)
			}
		}
		if lax(got) {
			t.Errorf("%s carries lax option: %s", who, got)
		}
	}
}

func TestHostKeyMismatchNamesPinFile(t *testing.T) {
	conn := newSSHConnector(connTestConfig())
	conn.(*sshConnector).run = &connFakeRunner{
		stderr: "@@@ WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED! @@@",
		err:    errors.New("exit status 255"),
	}
	ctx := context.Background()
	want := "/s/kh/exedev-myvm"
	if _, _, err := conn.Exec(ctx, "true"); err == nil ||
		!strings.Contains(err.Error(), want) {
		t.Errorf("exec err = %v", err)
	}
	if err := conn.Upload(ctx, "/l", "/r"); err == nil ||
		!strings.Contains(err.Error(), want) {
		t.Errorf("upload err = %v", err)
	}
	if err := conn.Download(ctx, "/r", "/l"); err == nil ||
		!strings.Contains(err.Error(), want) {
		t.Errorf("download err = %v", err)
	}
}

func seedPin(t *testing.T, file string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("exedev-pad ssh-ed25519 AAAA\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestDestroyForgetsPinOnlyWhenVMIsGone(t *testing.T) {
	const rmMissing = `{"deleted":[],"failed":["pad"]}`
	cases := []struct {
		name    string
		force   bool
		resp    map[string]string
		wantErr bool
		gone    bool
	}{
		{"deleted", false, map[string]string{"rm pad --json": cmdRMFixture}, false, true},
		{"rm failed, no force", false, map[string]string{"rm pad --json": rmMissing}, true, false},
		{"absent, forced", true, map[string]string{"rm pad --json": rmMissing, "ls --json": `{"vms":[]}`}, false, true},
		{"still alive, forced", true, map[string]string{"rm pad --json": rmMissing, "ls --json": cmdLSFixture}, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			file := pinFile(t)
			seedPin(t, file)
			a := newTestAdapter(t, &scriptClient{resp: tc.resp})
			err := a.Destroy(context.Background(), "pad", poddomain.DestroyOpts{Force: tc.force})
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			_, statErr := os.Stat(file)
			if tc.gone && !os.IsNotExist(statErr) {
				t.Errorf("pin survives destroy: %v", statErr)
			}
			if !tc.gone && statErr != nil {
				t.Errorf("pin dropped though VM may be alive: %v", statErr)
			}
		})
	}
}
