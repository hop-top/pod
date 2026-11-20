package runtime_test

import (
	"context"
	"strings"
	"testing"

	"hop.top/pod/internal/runtime"
	"hop.top/pod/internal/runtime/runtimetest"
)

const (
	idOld = "sha256:1111111111111111"
	idNew = "sha256:2222222222222222"
)

func inspectConn(container runtimetest.Reply, image runtimetest.Reply) *supConn {
	return newSupConn(
		runtimetest.Rule{Match: "docker container inspect", Reply: container},
		runtimetest.Rule{Match: "docker image inspect", Reply: image},
	)
}

func TestSupervisorStatusOutdatedWhenImageDiffers(t *testing.T) {
	e := newSupEnv(t)
	c := inspectConn(
		runtimetest.Reply{Stdout: "true " + idOld + "\n"},
		runtimetest.Reply{Stdout: idNew + "\n"})
	st, err := e.svc.Status(context.Background(), dcSup(), c, supSpec())
	if err != nil {
		t.Fatal(err)
	}
	if !st.Exists || !st.Running || st.Image != idOld || st.ConfiguredImage != idNew {
		t.Fatalf("status = %+v", st)
	}
	if st.Outdated == nil || !*st.Outdated {
		t.Errorf("Outdated = %v, want true", st.Outdated)
	}
	if st.Instance != "alpha/devcontainer" || st.Runtime != "devcontainer" {
		t.Errorf("instance/runtime = %q %q", st.Instance, st.Runtime)
	}
}

func TestSupervisorStatusCurrentImage(t *testing.T) {
	e := newSupEnv(t)
	c := inspectConn(
		runtimetest.Reply{Stdout: "false " + idNew + "\n"},
		runtimetest.Reply{Stdout: idNew + "\n"})
	st, err := e.svc.Status(context.Background(), dcSup(), c, supSpec())
	if err != nil {
		t.Fatal(err)
	}
	if !st.Exists || st.Running {
		t.Errorf("stopped container: %+v", st)
	}
	if st.Outdated == nil || *st.Outdated {
		t.Errorf("Outdated = %v, want false", st.Outdated)
	}
}

func TestSupervisorStatusUnknownWhenConfiguredImageAbsent(t *testing.T) {
	e := newSupEnv(t)
	c := inspectConn(
		runtimetest.Reply{Stdout: "true " + idOld + "\n"},
		runtimetest.Reply{Stderr: "Error: No such image", Err: errExit})
	st, err := e.svc.Status(context.Background(), dcSup(), c, supSpec())
	if err != nil {
		t.Fatal(err)
	}
	if st.Outdated != nil || st.ConfiguredImage != "" {
		t.Errorf("a missing configured image must not be guessed: %+v", st)
	}
}

func TestSupervisorStatusAbsentContainer(t *testing.T) {
	e := newSupEnv(t)
	c := inspectConn(
		runtimetest.Reply{Stderr: "Error: No such container: pod-alpha-hsd", Err: errExit},
		runtimetest.Reply{Stdout: idNew + "\n"})
	st, err := e.svc.Status(context.Background(), dcSup(), c, supSpec())
	if err != nil {
		t.Fatalf("absent container is a state, not an error: %v", err)
	}
	if st.Exists || st.Running || st.Outdated != nil {
		t.Errorf("status = %+v", st)
	}
}

func TestSupervisorStatusInspectFailureIsAnError(t *testing.T) {
	e := newSupEnv(t)
	c := inspectConn(
		runtimetest.Reply{Stderr: "Cannot connect to the Docker daemon", Err: errExit},
		runtimetest.Reply{Stdout: idNew + "\n"})
	if _, err := e.svc.Status(context.Background(), dcSup(), c, supSpec()); err == nil {
		t.Fatal("a daemon failure was reported as an absent container")
	}
}

func TestSupervisorStatusReadsRegistryAndBridge(t *testing.T) {
	e := newSupEnv(t)
	c := newSupConn()
	info, err := e.svc.Start(context.Background(), dcSup(), c, supSpec())
	if err != nil {
		t.Fatal(err)
	}
	c2 := inspectConn(
		runtimetest.Reply{Stdout: "true " + idNew + "\n"},
		runtimetest.Reply{Stdout: idNew + "\n"})
	st, err := e.svc.Status(context.Background(), dcSup(), c2, supSpec())
	if err != nil {
		t.Fatal(err)
	}
	if !st.Registry || st.Endpoint != info.Socket || st.BridgePID != 4242 {
		t.Errorf("status = %+v, want registry entry at %s pid 4242", st, info.Socket)
	}
	if err := e.svc.Stop(context.Background(), dcSup(), c, supSpec()); err != nil {
		t.Fatal(err)
	}
	st, err = e.svc.Status(context.Background(), dcSup(), c2, supSpec())
	if err != nil {
		t.Fatal(err)
	}
	if st.Registry || st.Endpoint != "" || st.BridgePID != 0 {
		t.Errorf("after stop: %+v", st)
	}
}

func TestSupervisorStatusIsReadOnly(t *testing.T) {
	e := newSupEnv(t)
	c := inspectConn(
		runtimetest.Reply{Stdout: "true " + idOld + "\n"},
		runtimetest.Reply{Stdout: idNew + "\n"})
	if _, err := e.svc.Status(context.Background(), dcSup(), c, supSpec()); err != nil {
		t.Fatal(err)
	}
	for _, call := range c.Calls {
		if !strings.Contains(call, "inspect") {
			t.Errorf("status ran a non-inspect command: %s", call)
		}
	}
	if len(e.fwd.started)+len(e.fwd.stopped) != 0 {
		t.Error("status touched the bridge")
	}
}

func TestSupervisorStatusUnsupportedRuntime(t *testing.T) {
	e := newSupEnv(t)
	rt, err := runtime.Default().Get(runtime.DevvmName)
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.svc.Status(context.Background(), rt, newSupConn(), supSpec())
	if err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Errorf("err = %v", err)
	}
}
