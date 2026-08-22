package modal

import (
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	poddomain "hop.top/pod/internal/domain"
)

func testConnector(fc *fakeClient) *modalConnector {
	return &modalConnector{sandboxID: "sb-1", client: fc}
}

func TestExec_Success(t *testing.T) {
	fc := newFakeClient()
	fc.execRes = ExecResult{
		Stdout: "out", Stderr: "warn", ExitCode: 0,
	}
	c := testConnector(fc)

	stdout, stderr, err := c.Exec(
		context.Background(), "echo hi",
	)
	if err != nil {
		t.Fatalf("Exec: %v", err)
	}
	if stdout != "out" || stderr != "warn" {
		t.Errorf("got (%q, %q)", stdout, stderr)
	}
	if len(fc.execCmds) != 1 || fc.execCmds[0] != "echo hi" {
		t.Errorf("execCmds = %v", fc.execCmds)
	}
}

// TestExec_NonZeroExit pins the native-exit-code contract: a
// failing command surfaces the code as an error while output
// still comes back for diagnosis.
func TestExec_NonZeroExit(t *testing.T) {
	fc := newFakeClient()
	fc.execRes = ExecResult{
		Stdout: "partial", Stderr: "boom", ExitCode: 3,
	}
	c := testConnector(fc)

	stdout, stderr, err := c.Exec(
		context.Background(), "false",
	)
	if err == nil ||
		!strings.Contains(err.Error(), "exit status 3") {
		t.Fatalf("err = %v, want exit status 3", err)
	}
	if stdout != "partial" || stderr != "boom" {
		t.Errorf(
			"output dropped on failure: (%q, %q)",
			stdout, stderr,
		)
	}
}

func TestExec_TransportError(t *testing.T) {
	fc := newFakeClient()
	fc.execErr = fmt.Errorf("conn reset")
	c := testConnector(fc)

	_, _, err := c.Exec(context.Background(), "ls")
	if err == nil ||
		!strings.Contains(err.Error(), "conn reset") {
		t.Fatalf("err = %v", err)
	}
}

func TestUploadDownload(t *testing.T) {
	fc := newFakeClient()
	c := testConnector(fc)

	if err := c.Upload(
		context.Background(), "/tmp/a", "/srv/a",
	); err != nil {
		t.Fatalf("Upload: %v", err)
	}
	if fc.uploads[0] != [2]string{"/tmp/a", "/srv/a"} {
		t.Errorf("uploads = %v", fc.uploads)
	}

	if err := c.Download(
		context.Background(), "/srv/b", "/tmp/b",
	); err != nil {
		t.Fatalf("Download: %v", err)
	}
	if fc.downloads[0] != [2]string{"/srv/b", "/tmp/b"} {
		t.Errorf("downloads = %v", fc.downloads)
	}
}

func TestUploadDownload_Errors(t *testing.T) {
	fc := newFakeClient()
	fc.uploadErr = fmt.Errorf("no space")
	fc.downloadErr = fmt.Errorf("no file")
	c := testConnector(fc)

	if err := c.Upload(
		context.Background(), "a", "b",
	); err == nil ||
		!strings.Contains(err.Error(), "no space") {
		t.Errorf("Upload err = %v", err)
	}
	if err := c.Download(
		context.Background(), "a", "b",
	); err == nil ||
		!strings.Contains(err.Error(), "no file") {
		t.Errorf("Download err = %v", err)
	}
}

func TestSSHConfig_Nil(t *testing.T) {
	if cfg := testConnector(newFakeClient()).SSHConfig(); cfg != nil {
		t.Errorf("SSHConfig = %v, want nil", cfg)
	}
}

// TestCanForward_TypedNil pins the PortForwarder contract: a
// typed nil reaches CanForward, so it must answer from a
// constant without touching receiver state.
func TestCanForward_TypedNil(t *testing.T) {
	var c *modalConnector
	if !poddomain.CanForward(c) {
		t.Error("CanForward(typed nil) = false, want true")
	}
}

// TestListenAddr_BindsLoopback mirrors the docker adapter's
// forward test: the local end of a Modal forward must bind
// loopback, never the LAN. The far end of the relay is already
// a public endpoint; the local end must not add a second one.
func TestListenAddr_BindsLoopback(t *testing.T) {
	if got := listenAddr(6080); got != "127.0.0.1:6080" {
		t.Errorf(
			"listenAddr = %q does not bind loopback", got,
		)
	}
}

// freePort grabs an ephemeral port and releases it for the
// forward to claim. The tiny race window is acceptable in a
// unit test.
func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("freePort: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

// TestForward_RelaysTraffic proves Forward carries real bytes:
// a local TCP echo server plays the tunnel's public socket, and
// data written into the loopback end must round-trip through
// the relay.
func TestForward_RelaysTraffic(t *testing.T) {
	echo, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("echo listen: %v", err)
	}
	defer echo.Close()
	go func() {
		for {
			conn, err := echo.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				buf := make([]byte, 64)
				n, _ := c.Read(buf)
				_, _ = c.Write(buf[:n])
				_ = c.Close()
			}(conn)
		}
	}()

	fc := newFakeClient()
	addr := echo.Addr().(*net.TCPAddr)
	fc.tunnelHost = "127.0.0.1"
	fc.tunnelPort = addr.Port
	c := testConnector(fc)

	localPort := freePort(t)
	closer, err := c.Forward(
		context.Background(), localPort, 6080,
	)
	if err != nil {
		t.Fatalf("Forward: %v", err)
	}
	defer closer.Close()

	conn, err := net.DialTimeout(
		"tcp",
		fmt.Sprintf("127.0.0.1:%d", localPort),
		2*time.Second,
	)
	if err != nil {
		t.Fatalf("dial forward: %v", err)
	}
	defer conn.Close()

	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatalf("write: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 4)
	if _, err := readFull(conn, buf); err != nil {
		t.Fatalf("read echo: %v", err)
	}
	if string(buf) != "ping" {
		t.Errorf("echoed %q, want ping", buf)
	}
}

func readFull(conn net.Conn, buf []byte) (int, error) {
	total := 0
	for total < len(buf) {
		n, err := conn.Read(buf[total:])
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

// TestForward_CloseStopsListener pins Close semantics: after
// Close, the local port refuses new connections.
func TestForward_CloseStopsListener(t *testing.T) {
	fc := newFakeClient()
	fc.tunnelHost = "127.0.0.1"
	fc.tunnelPort = 9 // discard; never dialed here
	c := testConnector(fc)

	localPort := freePort(t)
	closer, err := c.Forward(
		context.Background(), localPort, 6080,
	)
	if err != nil {
		t.Fatalf("Forward: %v", err)
	}
	if err := closer.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	if conn, err := net.DialTimeout(
		"tcp",
		fmt.Sprintf("127.0.0.1:%d", localPort),
		200*time.Millisecond,
	); err == nil {
		_ = conn.Close()
		t.Error("listener still accepting after Close")
	}
}

// TestForward_UndeclaredPortRefusesEarly pins the opt-in gate:
// no tunnel means Forward errors with the override remedy, and
// no local listener is left behind.
func TestForward_UndeclaredPortRefusesEarly(t *testing.T) {
	fc := newFakeClient()
	fc.tunnelErr = fmt.Errorf("no tunnel for container port")
	c := testConnector(fc)

	localPort := freePort(t)
	_, err := c.Forward(
		context.Background(), localPort, 6080,
	)
	if err == nil {
		t.Fatal("Forward did not error")
	}
	if !strings.Contains(
		err.Error(), "modal.unencrypted_ports",
	) {
		t.Errorf("error %q does not name the remedy", err)
	}
	if conn, err := net.DialTimeout(
		"tcp",
		fmt.Sprintf("127.0.0.1:%d", localPort),
		200*time.Millisecond,
	); err == nil {
		_ = conn.Close()
		t.Error("refused Forward left a listener behind")
	}
}
