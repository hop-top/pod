package launch

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"hop.top/pod/internal/computeruse"
	"hop.top/pod/internal/domain"
)

// The pod's framebuffer lives on the pod. A local agent runs on the
// user's machine and cannot draw on it, so `pod launch <agent>` must
// say so on a computer-use pod rather than let the user infer that the
// agent it just spawned is the thing the viewer will show
// (US-0121 scenario 5, ADR-014).

// localAgentTool is the shape every built-in local agent has.
func localAgentTool(name string) ToolConfig {
	return ToolConfig{
		Name:   name,
		Type:   LocalAgent,
		Binary: name,
		Ports:  []int{8741},
		EnvVars: map[string]string{
			"OPENAI_BASE_URL": "http://localhost:{{port}}/v1",
			"OPENAI_API_KEY":  "{{api_key}}",
		},
	}
}

func agentPod(name string, computerUse bool) *domain.Pod {
	return &domain.Pod{
		Name: name,
		ID:   name + "-id",
		Spec: domain.PodSpec{ComputerUse: computerUse},
	}
}

// launchAgent runs a local-agent launch and returns everything the
// user would have been told plus the env the process was given.
func launchAgent(
	t *testing.T, pod *domain.Pod, tool ToolConfig,
) (note string, env []string) {
	t.Helper()
	runner := &fakeRunner{}
	var notes strings.Builder
	l := &LocalAgentLauncher{
		Runner:    runner,
		Forwarder: &fakeForwarder{},
		Out: func(format string, args ...any) {
			fmt.Fprintf(&notes, format, args...)
		},
	}
	err := l.Launch(
		context.Background(), pod,
		ResolvedTarget{PodName: pod.Name, Port: 8741, APIKey: "k"},
		tool, LaunchOptions{},
	)
	if err != nil {
		t.Fatalf("Launch %s: %v", tool.Name, err)
	}
	return notes.String(), runner.lastEnv
}

// The note fires on a computer-use pod, names the tool, and names the
// DISPLAY only a pod-side process would get.
func TestLocalAgentNotesItCannotDriveTheDisplay(t *testing.T) {
	note, _ := launchAgent(
		t, agentPod("rig", true), localAgentTool("claude"),
	)
	if note == "" {
		t.Fatal("no display-scope note on a computer-use pod")
	}
	if !strings.Contains(note, "claude") {
		t.Errorf("note %q does not name the tool", note)
	}
	want := computeruse.Stack{
		Display: computeruse.DefaultDisplay,
	}.DisplayEnv()
	if !strings.Contains(note, want) {
		t.Errorf("note %q does not name the pod display %q", note, want)
	}
	if !strings.Contains(note, "pod launch viewer") {
		t.Errorf("note %q offers no way to see the display", note)
	}
}

// Setting the pod's DISPLAY on a locally spawned process would be
// worse than doing nothing: `:1` here names the user's own X server.
// The env must carry the model wiring and no DISPLAY at all.
func TestLocalAgentEnvCarriesNoDisplay(t *testing.T) {
	for _, computerUse := range []bool{true, false} {
		_, env := launchAgent(
			t, agentPod("rig", computerUse), localAgentTool("claude"),
		)
		for _, kv := range env {
			if strings.HasPrefix(kv, "DISPLAY=") {
				t.Errorf("computer-use=%v: env exports %q to a "+
					"locally spawned agent", computerUse, kv)
			}
		}
		if len(env) == 0 {
			t.Errorf("computer-use=%v: env lost the model wiring",
				computerUse)
		}
	}
}

// A pod with no display has nothing to be confused about, so the note
// would be noise.
func TestLocalAgentSaysNothingOnAPlainPod(t *testing.T) {
	note, _ := launchAgent(
		t, agentPod("plain", false), localAgentTool("claude"),
	)
	if note != "" {
		t.Errorf("noted %q on a pod with no display", note)
	}
}

// Every built-in local agent gets the same treatment: the limitation
// is the launcher's, not one tool's.
func TestEveryLocalAgentGetsTheDisplayNote(t *testing.T) {
	reg := NewRegistry()
	for _, tc := range reg.List() {
		if tc.Type != LocalAgent {
			continue
		}
		t.Run(tc.Name, func(t *testing.T) {
			note, _ := launchAgent(t, agentPod("rig", true), tc)
			if !strings.Contains(note, tc.Name) {
				t.Errorf("note %q does not name %q", note, tc.Name)
			}
		})
	}
}

// A launcher wired with no note sink stays silent rather than
// panicking — the note is advisory, never load-bearing.
func TestLocalAgentWithoutNoteSinkStillLaunches(t *testing.T) {
	l := &LocalAgentLauncher{
		Runner:    &fakeRunner{},
		Forwarder: &fakeForwarder{},
	}
	if err := l.Launch(
		context.Background(), agentPod("rig", true),
		ResolvedTarget{PodName: "rig", Port: 8741},
		localAgentTool("claude"), LaunchOptions{},
	); err != nil {
		t.Fatalf("Launch without a note sink: %v", err)
	}
}

// A nil pod reaches the launcher on paths that never resolved one. The
// note must not dereference it.
func TestLocalAgentNilPodDoesNotPanic(t *testing.T) {
	var notes strings.Builder
	l := &LocalAgentLauncher{
		Runner:    &fakeRunner{},
		Forwarder: &fakeForwarder{},
		Out: func(format string, args ...any) {
			fmt.Fprintf(&notes, format, args...)
		},
	}
	if err := l.Launch(
		context.Background(), nil,
		ResolvedTarget{PodName: "rig", Port: 8741},
		localAgentTool("claude"), LaunchOptions{},
	); err != nil {
		t.Fatalf("Launch with a nil pod: %v", err)
	}
	if notes.String() != "" {
		t.Errorf("noted %q for a pod that was never resolved",
			notes.String())
	}
}
