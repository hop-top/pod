package cli_test

import (
	"context"
	"path/filepath"
	"testing"

	kitbus "hop.top/kit/go/runtime/bus"
	"hop.top/kit/go/runtime/policy"

	"hop.top/pod/internal/adapter/mock"
	"hop.top/pod/internal/cli"
	"hop.top/pod/internal/domain"
)

// busPublisher adapts kit/runtime/bus.Bus to domain.EventPublisher
// for tests so we can attach a pre_validated recorder.
type busPublisher struct{ b kitbus.Bus }

func (p *busPublisher) Publish(ctx context.Context, topic, source string, payload any) error {
	if p == nil || p.b == nil {
		return nil
	}
	return p.b.Publish(ctx, kitbus.NewEvent(kitbus.Topic(topic), source, payload))
}

// noteRecordingApp returns a CLI App wired to a kit bus and a
// pre_validated handler that records the latest --note value.
// The handler reads ContextAttrsKey from ctx so the test asserts
// the same path the policy engine takes.
func noteRecordingApp(t *testing.T) (*cli.App, *string) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	b := kitbus.New()
	pub := &busPublisher{b: b}
	adapter := mock.New(nil, nil)
	comp, err := domain.Bootstrap(dbPath, pub, adapter)
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}

	var lastNote string
	b.Subscribe("kit.runtime.entity.pre_validated", func(ctx context.Context, _ kitbus.Event) error {
		v, _ := ctx.Value(policy.ContextAttrsKey).(map[string]any)
		if v != nil {
			if n, ok := v["note"].(string); ok {
				lastNote = n
			}
		}
		return nil
	})

	return cli.New(comp), &lastNote
}

func TestNoteFlag_Create(t *testing.T) {
	app, last := noteRecordingApp(t)

	if _, err := run(t, app,
		"create", "n-pod",
		"--provider", "mock",
		"--note", "rolling out test",
	); err != nil {
		t.Fatalf("create: %v", err)
	}
	if got, want := *last, "rolling out test"; got != want {
		t.Fatalf("create note via ctx: got %q want %q", got, want)
	}
}

func TestNoteFlag_Destroy(t *testing.T) {
	app, last := noteRecordingApp(t)

	if _, err := run(t, app,
		"create", "doomed-n",
		"--provider", "mock",
	); err != nil {
		t.Fatalf("create: %v", err)
	}
	*last = ""
	if _, err := run(t, app,
		"destroy", "doomed-n",
		"--force",
		"-n", "decom",
	); err != nil {
		t.Fatalf("destroy: %v", err)
	}
	if got, want := *last, "decom"; got != want {
		t.Fatalf("destroy note via ctx: got %q want %q", got, want)
	}
}

func TestNoteFlag_StopStart_PlumbedToCtx(t *testing.T) {
	// Stop/Start currently route through Service.Update so the
	// pre_validated handler sees the note. T-1305 keeps the
	// plumbing identical when Update is widened to dispatch
	// adapter Stop/Start; this guard makes the flag wiring an
	// explicit invariant of the CLI surface.
	app, last := noteRecordingApp(t)

	if _, err := run(t, app,
		"create", "ss-pod",
		"--provider", "mock",
	); err != nil {
		t.Fatalf("create: %v", err)
	}

	*last = ""
	if _, err := run(t, app, "stop", "ss-pod", "--note", "pause"); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if got, want := *last, "pause"; got != want {
		t.Fatalf("stop note via ctx: got %q want %q", got, want)
	}

	*last = ""
	if _, err := run(t, app, "start", "ss-pod", "-n", "resume"); err != nil {
		t.Fatalf("start: %v", err)
	}
	if got, want := *last, "resume"; got != want {
		t.Fatalf("start note via ctx: got %q want %q", got, want)
	}
}
