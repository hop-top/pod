package runtime_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/runtime"
	"hop.top/pod/internal/runtime/runtimetest"
)

func exitOf(err error) int {
	var oe *output.Error
	if errors.As(err, &oe) {
		return oe.ExitCode
	}
	return 1
}

// removals lists the commands that remove anything.
func removals(c *supConn) []string {
	var out []string
	for _, call := range c.Calls {
		if strings.Contains(call, "docker rm") || strings.Contains(call, "docker volume") ||
			strings.Contains(call, "docker rmi") || strings.Contains(call, "prune") {
			out = append(out, call)
		}
	}
	return out
}

func TestRecreateRemovesOnlyTheStoppedContainer(t *testing.T) {
	e := newSupEnv(t)
	c := inspectConn(
		runtimetest.Reply{Stdout: "false " + idOld + "\n"},
		runtimetest.Reply{Stdout: idNew + "\n"})
	res, err := e.svc.Recreate(context.Background(), dcSup(), c, supSpec())
	if err != nil {
		t.Fatal(err)
	}
	if !res.Existed || res.Container != "pod-alpha-hsd" || res.Image != idOld ||
		res.ConfiguredImage != idNew || res.Outdated == nil || !*res.Outdated {
		t.Errorf("result = %+v", res)
	}
	got := removals(c)
	if len(got) != 1 || got[0] != "docker rm pod-alpha-hsd" {
		t.Errorf("removal commands = %q, want exactly `docker rm pod-alpha-hsd`", got)
	}
}

func TestRecreateAbsentContainerRemovesNothing(t *testing.T) {
	e := newSupEnv(t)
	c := inspectConn(
		runtimetest.Reply{Stderr: "Error: No such container: pod-alpha-hsd", Err: errExit},
		runtimetest.Reply{Stdout: idNew + "\n"})
	res, err := e.svc.Recreate(context.Background(), dcSup(), c, supSpec())
	if err != nil {
		t.Fatal(err)
	}
	if res.Existed {
		t.Errorf("result = %+v", res)
	}
	if got := removals(c); len(got) != 0 {
		t.Errorf("removed %q although nothing exists", got)
	}
}

func TestRecreateRefusesRunningContainer(t *testing.T) {
	e := newSupEnv(t)
	c := inspectConn(
		runtimetest.Reply{Stdout: "true " + idOld + "\n"},
		runtimetest.Reply{Stdout: idNew + "\n"})
	_, err := e.svc.Recreate(context.Background(), dcSup(), c, supSpec())
	if err == nil {
		t.Fatal("recreate accepted a running supervisor")
	}
	if exitOf(err) != 4 {
		t.Errorf("exit = %d, want 4 (conflict): %v", exitOf(err), err)
	}
	var oe *output.Error
	if !errors.As(err, &oe) || oe.Code != output.CodeConflict ||
		!strings.Contains(oe.SuggestedFix, "pod supervisor down") ||
		!strings.Contains(oe.SuggestedFix, "pod stop") {
		t.Errorf("error = %+v, want a conflict suggesting down / stop", oe)
	}
	if got := removals(c); len(got) != 0 {
		t.Errorf("a running supervisor was touched: %q", got)
	}
}

func TestRecreateCurrentImageStillRemoves(t *testing.T) {
	e := newSupEnv(t)
	c := inspectConn(
		runtimetest.Reply{Stdout: "false " + idNew + "\n"},
		runtimetest.Reply{Stdout: idNew + "\n"})
	res, err := e.svc.Recreate(context.Background(), dcSup(), c, supSpec())
	if err != nil {
		t.Fatal(err)
	}
	if res.Outdated == nil || *res.Outdated {
		t.Errorf("Outdated = %v, want false", res.Outdated)
	}
	if got := removals(c); len(got) != 1 {
		t.Errorf("explicit request not honoured: %q", got)
	}
}

func TestRecreateRemoveFailureIsAnError(t *testing.T) {
	e := newSupEnv(t)
	c := inspectConn(
		runtimetest.Reply{Stdout: "false " + idOld + "\n"},
		runtimetest.Reply{Stdout: idNew + "\n"})
	c.Rules = append([]runtimetest.Rule{{Match: "docker rm",
		Reply: runtimetest.Reply{Stderr: "Error: removal in progress", Err: errExit}}}, c.Rules...)
	if _, err := e.svc.Recreate(context.Background(), dcSup(), c, supSpec()); err == nil {
		t.Fatal("a failed removal was reported as success")
	}
}

func TestRecreateUnsupportedRuntimes(t *testing.T) {
	for _, name := range []string{"host", "devvm"} {
		rt, err := runtime.Default().Get(name)
		if err != nil {
			t.Fatal(err)
		}
		e := newSupEnv(t)
		c := newSupConn()
		_, err = e.svc.Recreate(context.Background(), rt, c, supSpec())
		if err == nil {
			t.Errorf("%s: recreate accepted", name)
			continue
		}
		if exitOf(err) != 2 || !strings.Contains(err.Error(), "not supported") {
			t.Errorf("%s: exit %d err %v, want usage / not supported", name, exitOf(err), err)
		}
		if len(c.Calls) != 0 {
			t.Errorf("%s: touched the host: %v", name, c.Calls)
		}
	}
}

func startOutdated(t *testing.T, container runtimetest.Reply, image runtimetest.Reply) *bool {
	t.Helper()
	e := newSupEnv(t)
	c := inspectConn(container, image)
	info, err := e.svc.Start(context.Background(), dcSup(), c, supSpec())
	if err != nil {
		t.Fatal(err)
	}
	return info.Outdated
}

func TestStartReportsImageDriftOfReusedContainer(t *testing.T) {
	if o := startOutdated(t, runtimetest.Reply{Stdout: "false " + idOld + "\n"},
		runtimetest.Reply{Stdout: idNew + "\n"}); o == nil || !*o {
		t.Errorf("Outdated = %v, want true", o)
	}
	if o := startOutdated(t, runtimetest.Reply{Stdout: "false " + idNew + "\n"},
		runtimetest.Reply{Stdout: idNew + "\n"}); o == nil || *o {
		t.Errorf("Outdated = %v, want false", o)
	}
	if o := startOutdated(t, runtimetest.Reply{Stderr: "No such container", Err: errExit},
		runtimetest.Reply{Stdout: idNew + "\n"}); o != nil {
		t.Errorf("Outdated = %v, want nil (no container to compare)", o)
	}
}
