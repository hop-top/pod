package cli_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/cli"
	"hop.top/pod/internal/computeruse"
)

// recordingOpener stands in for the browser. It records every URL so
// a test can assert the read-only paths opened nothing.
type recordingOpener struct{ urls []string }

func (r *recordingOpener) Open(_ context.Context, url string) error {
	r.urls = append(r.urls, url)
	return nil
}

// viewApp returns an app whose viewer session store is redirected
// into the test's own temp dir and whose browser is a recorder, so no
// test reads real state or launches a browser.
func viewApp(t *testing.T) (*cli.App, *recordingOpener) {
	t.Helper()
	store, err := computeruse.NewSessionStore(
		t.TempDir() + "/sessions.json",
	)
	if err != nil {
		t.Fatalf("session store: %v", err)
	}
	app := testApp(t)
	app.Sessions = store
	opener := &recordingOpener{}
	app.Browser = opener
	return app, opener
}

// seedPod creates a pod and returns its minted id.
func seedPod(t *testing.T, app *cli.App, name string, computerUse bool) string {
	t.Helper()
	args := []string{"create", name, "--provider", "mock"}
	if computerUse {
		args = append(args, "--computer-use")
	}
	if _, err := run(t, app, args...); err != nil {
		t.Fatalf("create %s: %v", name, err)
	}
	pod, err := app.Comp.Repo.GetActive(context.Background())
	if err != nil {
		t.Fatalf("GetActive: %v", err)
	}
	return pod.ID
}

// seedSession records a live GUI viewer session for a pod.
func seedSession(t *testing.T, app *cli.App, podID, podName string, port int) {
	t.Helper()
	now := time.Now().UTC()
	if err := app.Sessions.Save(computeruse.Session{
		ID:         computeruse.NewSessionID(podID, now),
		PodID:      podID,
		PodName:    podName,
		Mode:       computeruse.ModeGUI,
		LocalPort:  port,
		RemotePort: computeruse.DefaultWebPort,
		Display:    computeruse.DefaultDisplay,
		StartedAt:  now,
		LastSeen:   now,
	}); err != nil {
		t.Fatalf("save session: %v", err)
	}
}

// --- show reports the capability -------------------------------------

func TestShowReportsComputerUseInTable(t *testing.T) {
	tests := []struct {
		name        string
		computerUse bool
		want        string
	}{
		{name: "declared", computerUse: true, want: "computer-use:  on"},
		{name: "not declared", computerUse: false, want: "computer-use:  off"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app, _ := viewApp(t)
			seedPod(t, app, "rig", tt.computerUse)

			out, err := run(t, app, "show", "rig")
			if err != nil {
				t.Fatalf("show: %v", err)
			}
			if !strings.Contains(out, tt.want) {
				t.Fatalf("show output missing %q:\n%s", tt.want, out)
			}
		})
	}
}

func TestShowReportsComputerUseInJSON(t *testing.T) {
	tests := []struct {
		name        string
		computerUse bool
		want        string
	}{
		{name: "declared", computerUse: true, want: "on"},
		{name: "not declared", computerUse: false, want: "off"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app, _ := viewApp(t)
			seedPod(t, app, "rig", tt.computerUse)

			out, err := run(t, app, "show", "rig", "--format", "json")
			if err != nil {
				t.Fatalf("show json: %v", err)
			}
			var doc struct {
				Name        string `json:"name"`
				ComputerUse string `json:"computer_use"`
				ViewURL     string `json:"view_url"`
			}
			if jsonErr := json.Unmarshal([]byte(out), &doc); jsonErr != nil {
				t.Fatalf("stdout not JSON: %v\n%s", jsonErr, out)
			}
			if doc.ComputerUse != tt.want {
				t.Errorf("computer_use = %q, want %q",
					doc.ComputerUse, tt.want)
			}
			// No session recorded, so no URL to report.
			if doc.ViewURL != "" {
				t.Errorf("view_url = %q, want empty with no session",
					doc.ViewURL)
			}
		})
	}
}

// The pre-existing detail fields must survive the addition — the
// conformance cassettes read them by name.
func TestShowJSONKeepsExistingFields(t *testing.T) {
	app, _ := viewApp(t)
	seedPod(t, app, "rig", true)

	out, err := run(t, app, "show", "rig", "--format", "json")
	if err != nil {
		t.Fatalf("show json: %v", err)
	}
	var doc map[string]any
	if jsonErr := json.Unmarshal([]byte(out), &doc); jsonErr != nil {
		t.Fatalf("stdout not JSON: %v\n%s", jsonErr, out)
	}
	for _, key := range []string{
		"name", "id", "provider", "status", "active",
		"image", "gpu", "gpu_count", "vllm_build",
		"created_at", "updated_at",
	} {
		if _, ok := doc[key]; !ok {
			t.Errorf("show json lost field %q", key)
		}
	}
}

// --- show reports the view URL ---------------------------------------

func TestShowReportsViewURLWhenSessionIsLive(t *testing.T) {
	app, opener := viewApp(t)
	podID := seedPod(t, app, "rig", true)
	seedSession(t, app, podID, "rig", 6081)

	out, err := run(t, app, "show", "rig")
	if err != nil {
		t.Fatalf("show: %v", err)
	}
	if !strings.Contains(out, "http://localhost:6081/vnc.html") {
		t.Fatalf("show must report the view URL:\n%s", out)
	}
	if len(opener.urls) != 0 {
		t.Fatalf("show must open nothing, opened %v", opener.urls)
	}
}

func TestShowReportsViewURLInJSON(t *testing.T) {
	app, opener := viewApp(t)
	podID := seedPod(t, app, "rig", true)
	seedSession(t, app, podID, "rig", 6082)

	out, err := run(t, app, "show", "rig", "--format", "json")
	if err != nil {
		t.Fatalf("show json: %v", err)
	}
	var doc struct {
		ComputerUse string `json:"computer_use"`
		ViewURL     string `json:"view_url"`
	}
	if jsonErr := json.Unmarshal([]byte(out), &doc); jsonErr != nil {
		t.Fatalf("stdout not JSON: %v\n%s", jsonErr, out)
	}
	if doc.ComputerUse != "on" {
		t.Errorf("computer_use = %q, want on", doc.ComputerUse)
	}
	if doc.ViewURL != "http://localhost:6082/vnc.html" {
		t.Errorf("view_url = %q, want the forwarded URL", doc.ViewURL)
	}
	if len(opener.urls) != 0 {
		t.Fatalf("show must open nothing, opened %v", opener.urls)
	}
}

func TestShowOmitsViewURLWithoutSession(t *testing.T) {
	app, _ := viewApp(t)
	seedPod(t, app, "rig", true)

	out, err := run(t, app, "show", "rig")
	if err != nil {
		t.Fatalf("show: %v", err)
	}
	if strings.Contains(out, "View URL:") {
		t.Fatalf("show must omit the URL with no session:\n%s", out)
	}
	if !strings.Contains(out, "computer-use:  on") {
		t.Fatalf("show must still report the capability:\n%s", out)
	}
}

// A session recorded against a pod that never declared the capability
// must not surface a URL — the two are reported together or not at all.
func TestShowWithoutCapabilityIsUnaffected(t *testing.T) {
	app, opener := viewApp(t)
	podID := seedPod(t, app, "plain", false)
	seedSession(t, app, podID, "plain", 6083)

	out, err := run(t, app, "show", "plain")
	if err != nil {
		t.Fatalf("show: %v", err)
	}
	if !strings.Contains(out, "computer-use:  off") {
		t.Fatalf("show must report the capability off:\n%s", out)
	}
	if strings.Contains(out, "View URL:") {
		t.Fatalf("a pod without the capability has no view:\n%s", out)
	}
	if len(opener.urls) != 0 {
		t.Fatalf("show must open nothing, opened %v", opener.urls)
	}
}

// --- launch viewer ----------------------------------------------------

func TestLaunchViewerWithoutCapability(t *testing.T) {
	app, opener := viewApp(t)
	seedPod(t, app, "plain", false)

	_, err := run(t, app, "launch", "viewer")
	env := envelope(t, err)
	if env.Code != output.CodeUsage || env.ExitCode != 2 {
		t.Fatalf("envelope = %+v, want USAGE/2", env)
	}
	if !strings.Contains(env.Message, "plain") {
		t.Errorf("message %q must echo the failing pod", env.Message)
	}
	if !strings.Contains(env.SuggestedFix, "--computer-use") {
		t.Errorf("fix %q must point at `pod create --computer-use`",
			env.SuggestedFix)
	}
	if len(opener.urls) != 0 {
		t.Fatalf("must open nothing on refusal, opened %v", opener.urls)
	}
}

func TestLaunchViewerWithoutStack(t *testing.T) {
	app, opener := viewApp(t)
	seedPod(t, app, "rig", true)

	_, err := run(t, app, "launch", "viewer")
	env := envelope(t, err)
	if env.Code != output.CodeNotFound || env.ExitCode != 3 {
		t.Fatalf("envelope = %+v, want NOT_FOUND/3", env)
	}
	if !strings.Contains(env.SuggestedFix, "pod start rig") {
		t.Errorf("fix %q must point at `pod start`", env.SuggestedFix)
	}
	if len(opener.urls) != 0 {
		t.Fatalf("must open nothing on refusal, opened %v", opener.urls)
	}
}

func TestLaunchViewerOpensBrowser(t *testing.T) {
	app, opener := viewApp(t)
	podID := seedPod(t, app, "rig", true)
	seedSession(t, app, podID, "rig", 6084)

	if _, err := run(t, app, "launch", "viewer"); err != nil {
		t.Fatalf("launch viewer: %v", err)
	}
	want := "http://localhost:6084/vnc.html"
	if len(opener.urls) != 1 || opener.urls[0] != want {
		t.Fatalf("opened %v, want [%s]", opener.urls, want)
	}
}

func TestLaunchViewerNoOpenPrintsURL(t *testing.T) {
	app, opener := viewApp(t)
	podID := seedPod(t, app, "rig", true)
	seedSession(t, app, podID, "rig", 6085)

	out, err := run(t, app, "launch", "viewer", "--no-open")
	if err != nil {
		t.Fatalf("launch viewer --no-open: %v", err)
	}
	if !strings.Contains(out, "http://localhost:6085/vnc.html") {
		t.Fatalf("--no-open must print the URL:\n%s", out)
	}
	if len(opener.urls) != 0 {
		t.Fatalf("--no-open must open nothing, opened %v", opener.urls)
	}
}

// The active pod resolves when no name is given (US-0121 scenario 6).
func TestLaunchViewerResolvesActivePod(t *testing.T) {
	app, opener := viewApp(t)
	podID := seedPod(t, app, "active-rig", true)
	seedSession(t, app, podID, "active-rig", 6086)

	if _, err := run(t, app, "launch", "viewer"); err != nil {
		t.Fatalf("launch viewer on active pod: %v", err)
	}
	if len(opener.urls) != 1 {
		t.Fatalf("opened %v, want the active pod's view", opener.urls)
	}
}

// The mock adapter's SSHConfig() is nil, so the terminal view has no
// transport to attach through. It must say so, never panic.
func TestLaunchViewerTerminalOnNonTunnelablePod(t *testing.T) {
	app, opener := viewApp(t)
	seedPod(t, app, "mocky", true)

	_, err := run(t, app, "launch", "viewer", "--terminal")
	env := envelope(t, err)
	if env.Code != output.CodeGeneric || env.ExitCode != 1 {
		t.Fatalf("envelope = %+v, want GENERIC/1", env)
	}
	if !strings.Contains(env.Message, "mocky") {
		t.Errorf("message %q must echo the failing pod", env.Message)
	}
	if env.SuggestedFix == "" {
		t.Error("envelope lacks a suggested fix")
	}
	if len(opener.urls) != 0 {
		t.Fatalf("must open nothing, opened %v", opener.urls)
	}
}

// `viewer` is a launch tool, not a verb.
func TestViewerIsListedAsALaunchTool(t *testing.T) {
	app, _ := viewApp(t)
	out, err := run(t, app, "launch")
	if err != nil {
		t.Fatalf("launch listing: %v", err)
	}
	if !strings.Contains(out, "viewer") {
		t.Fatalf("viewer missing from the tool listing:\n%s", out)
	}
}

func TestViewerIsNotATopLevelVerb(t *testing.T) {
	_, _, err := runS(t, "viewer")
	env := envelope(t, err)
	if env.Code != output.CodeUsage || env.ExitCode != 2 {
		t.Fatalf("envelope = %+v, want USAGE/2", env)
	}
}

// --- the viewer carries no --port -------------------------------------

// The forward the view rides is opened by `pod start`, and the viewer
// never provisions (ADR-014), so a viewer-time port could not bind
// anything — it would only relabel a URL pointing at a port nothing
// forwards. The flag is gone rather than inert, and an unknown flag is
// the honest way to say so (US-0121 scenario 7).
func TestLaunchViewerRejectsPortFlag(t *testing.T) {
	app, opener := viewApp(t)
	podID := seedPod(t, app, "rig", true)
	seedSession(t, app, podID, "rig", 6087)

	out, err := run(t, app, "launch", "viewer", "--port", "6090")
	if err == nil {
		t.Fatalf("--port was accepted and silently did nothing:\n%s", out)
	}
	if !strings.Contains(err.Error(), "port") {
		t.Errorf("error %v does not name the rejected flag", err)
	}
	if len(opener.urls) != 0 {
		t.Fatalf("must open nothing on an unknown flag, opened %v",
			opener.urls)
	}
}

// The flag is gone from the help too, so nobody learns about a knob
// that does not exist.
func TestLaunchHelpOffersNoViewerPort(t *testing.T) {
	app, _ := viewApp(t)
	out, err := run(t, app, "launch", "--help")
	if err != nil {
		t.Fatalf("launch --help: %v", err)
	}
	if strings.Contains(out, "--port") {
		t.Errorf("help still advertises a viewer --port:\n%s", out)
	}
	// The flags that do work are still there.
	for _, want := range []string{"--terminal", "--no-open"} {
		if !strings.Contains(out, want) {
			t.Errorf("help lost %q:\n%s", want, out)
		}
	}
}
