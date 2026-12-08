package openshell

import (
	"context"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"

	"hop.top/pod/internal/computeruse"
	poddomain "hop.top/pod/internal/domain"
)

func TestConnector_ExecUploadDownload(t *testing.T) {
	r := &fakeRunner{
		fn: func(_ context.Context, _ string, args ...string) (string, string, error) {
			if containsSubcmd(args, "sandbox", "exec") {
				return "hello\n", "warn\n", nil
			}
			return "", "", nil
		},
	}
	c := &openshellConnector{
		sandbox: "sbx-1",
		gwFlags: []string{"--gateway", "gw-1"},
		run:     r,
	}
	ctx := context.Background()

	stdout, stderr, err := c.Exec(ctx, "echo hello && true")
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}
	if stdout != "hello\n" || stderr != "warn\n" {
		t.Errorf("Exec output = (%q, %q)", stdout, stderr)
	}
	wantExec := []string{
		"--gateway", "gw-1",
		"sandbox", "exec",
		"-n", "sbx-1",
		"--no-tty", "--no-login-shell",
		"--", "sh", "-c", "echo hello && true",
	}
	if !reflect.DeepEqual(r.calls[0].args, wantExec) {
		t.Errorf("exec args = %v, want %v", r.calls[0].args, wantExec)
	}

	if err := c.Upload(ctx, "/local/f", "/remote/f"); err != nil {
		t.Fatalf("Upload: %v", err)
	}
	wantUpload := []string{
		"--gateway", "gw-1",
		"sandbox", "upload", "sbx-1", "/local/f", "/remote/f", "--no-git-ignore",
	}
	if !reflect.DeepEqual(r.calls[1].args, wantUpload) {
		t.Errorf("upload args = %v, want %v", r.calls[1].args, wantUpload)
	}

	if err := c.Download(ctx, "/remote/f", "/local/f"); err != nil {
		t.Fatalf("Download: %v", err)
	}
	wantDownload := []string{
		"--gateway", "gw-1",
		"sandbox", "download", "sbx-1", "/remote/f", "/local/f",
	}
	if !reflect.DeepEqual(r.calls[2].args, wantDownload) {
		t.Errorf("download args = %v, want %v", r.calls[2].args, wantDownload)
	}
}

func TestConnector_ErrorPropagation(t *testing.T) {
	r := &fakeRunner{
		fn: func(_ context.Context, _ string, _ ...string) (string, string, error) {
			return "partial", "boom", errors.New("exit status 2")
		},
	}
	c := &openshellConnector{sandbox: "sbx-1", run: r}
	ctx := context.Background()

	stdout, stderr, err := c.Exec(ctx, "false")
	if err == nil || stdout != "partial" || stderr != "boom" {
		t.Errorf("Exec error case = (%q, %q, %v)", stdout, stderr, err)
	}
	if err := c.Upload(ctx, "/a", "/b"); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("Upload err = %v", err)
	}
	if err := c.Download(ctx, "/a", "/b"); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("Download err = %v", err)
	}
}

func TestConnector_ForwardLoopbackAndPortValidation(t *testing.T) {
	var gotName string
	var gotArgs []string
	c := &openshellConnector{
		sandbox: "sbx-1",
		gwFlags: []string{"--gateway", "gw-1"},
		startForward: func(_ context.Context, name string, args ...string) (io.Closer, error) {
			gotName = name
			gotArgs = append([]string(nil), args...)
			return io.NopCloser(nil), nil
		},
	}
	ctx := context.Background()

	closer, err := c.Forward(ctx, 16080, 6080)
	if err != nil {
		t.Fatalf("Forward: %v", err)
	}
	defer func() { _ = closer.Close() }()

	if gotName != "openshell" {
		t.Errorf("binary = %q, want openshell", gotName)
	}
	want := []string{
		"--gateway", "gw-1",
		"forward", "service", "sbx-1",
		"--target-port", "6080",
		"--local", "127.0.0.1:16080",
	}
	if !reflect.DeepEqual(gotArgs, want) {
		t.Errorf("forward args = %v, want %v", gotArgs, want)
	}

	for _, tc := range [][2]int{{0, 80}, {-1, 80}, {65536, 80}, {80, 0}, {80, -1}, {80, 65536}} {
		if _, err := c.Forward(ctx, tc[0], tc[1]); err == nil {
			t.Errorf("Forward(%d, %d): expected invalid port error", tc[0], tc[1])
		}
	}
}

func TestConnector_ForwardProcessCloserPIDAndClose(t *testing.T) {
	closer, err := startForwardProcess(context.Background(), "sleep", "30")
	if err != nil {
		t.Fatalf("startForwardProcess: %v", err)
	}
	pid := computeruse.ForwardPID(closer)
	if pid <= 0 {
		t.Fatalf("ForwardPID = %d, want > 0", pid)
	}
	// Close kills the sleep subprocess, so Wait returns a signal error.
	_ = closer.Close()

	// Nil safety on processCloser.
	var nilPC *processCloser
	if nilPC.ForwardPID() != 0 {
		t.Errorf("nil ForwardPID = %d, want 0", nilPC.ForwardPID())
	}
	if err := nilPC.Close(); err != nil {
		t.Errorf("nil Close = %v, want nil", err)
	}
}

func TestConnector_CanForwardTypedNilSafe(t *testing.T) {
	var typedNil *openshellConnector
	if !typedNil.CanForward() {
		t.Error("typed-nil CanForward() = false, want true")
	}
	if !poddomain.CanForward(typedNil) {
		t.Error("domain.CanForward(typed-nil) = false, want true")
	}
	if typedNil.SSHConfig() != nil {
		t.Error("typed-nil SSHConfig() != nil")
	}
}
