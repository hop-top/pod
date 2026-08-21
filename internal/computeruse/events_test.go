package computeruse

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

type recordingPublisher struct {
	topics   []string
	payloads []any
	err      error
}

func (p *recordingPublisher) Publish(
	_ context.Context, topic string, payload any,
) error {
	p.topics = append(p.topics, topic)
	p.payloads = append(p.payloads, payload)
	return p.err
}

// TestPublishTolerantOfNilPublisher: cmd/pod wires a nil publisher
// into domain.Bootstrap today, so every publish path in this package
// runs against nil in production. It must be a no-op, not a panic.
func TestPublishTolerantOfNilPublisher(t *testing.T) {
	var pub Publisher // nil interface
	if err := Publish(
		context.Background(), pub, TopicStarted,
		StartedEvent{Mode: ModeGUI},
	); err != nil {
		t.Errorf("Publish with a nil publisher: %v", err)
	}
}

// A typed nil is the other shape a nil publisher arrives in.
func TestPublishTolerantOfTypedNilPublisher(t *testing.T) {
	var concrete *recordingPublisher
	var pub Publisher = concrete
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("Publish panicked on a typed nil: %v", r)
		}
	}()
	// A typed nil is not == nil, so it reaches the method; the
	// method itself must survive a nil receiver.
	_ = Publish(
		context.Background(), pub, TopicStarted, StartedEvent{})
}

func TestPublishDelivers(t *testing.T) {
	pub := &recordingPublisher{}
	payload := StartedEvent{
		Mode: ModeGUI, SessionID: "ses_1", LocalPort: 16080,
	}

	if err := Publish(
		context.Background(), pub, TopicStarted, payload,
	); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if len(pub.topics) != 1 || pub.topics[0] != TopicStarted {
		t.Errorf("topics = %v, want [%s]", pub.topics, TopicStarted)
	}
	if got := pub.payloads[0]; got != any(payload) {
		t.Errorf("payload = %+v, want %+v", got, payload)
	}
}

// A publish failure is reported, never swallowed — the caller logs it
// — but it does not unwind the work that emitted it.
func TestPublishReportsFailure(t *testing.T) {
	pub := &recordingPublisher{err: errors.New("bus closed")}
	err := Publish(
		context.Background(), pub, TopicStopped, StoppedEvent{})
	if err == nil {
		t.Fatal("Publish swallowed a bus failure")
	}
	if !strings.Contains(err.Error(), TopicStopped) {
		t.Errorf("err does not name the topic: %v", err)
	}
	if !strings.Contains(err.Error(), "bus closed") {
		t.Errorf("err does not wrap the cause: %v", err)
	}
}

func TestStartedPayload(t *testing.T) {
	tests := []struct {
		name      string
		sess      Session
		wantPort  int
		wantInRaw bool
	}{
		{
			name: "gui carries the local port",
			sess: Session{
				ID: "ses_1", Mode: ModeGUI, LocalPort: 16080,
			},
			wantPort:  16080,
			wantInRaw: true,
		},
		{
			// Terminal views have no forward, so local_port
			// stays zero and drops off the wire entirely.
			name: "terminal omits the local port",
			sess: Session{
				ID: "ses_2", Mode: ModeTerminal, LocalPort: 16080,
			},
			wantPort:  0,
			wantInRaw: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ev := StartedPayload(tt.sess)
			if ev.SessionID != tt.sess.ID {
				t.Errorf("SessionID = %q, want %q",
					ev.SessionID, tt.sess.ID)
			}
			if ev.Mode != tt.sess.Mode {
				t.Errorf("Mode = %q, want %q",
					ev.Mode, tt.sess.Mode)
			}
			if ev.LocalPort != tt.wantPort {
				t.Errorf("LocalPort = %d, want %d",
					ev.LocalPort, tt.wantPort)
			}

			raw, err := json.Marshal(ev)
			if err != nil {
				t.Fatal(err)
			}
			has := strings.Contains(string(raw), "local_port")
			if has != tt.wantInRaw {
				t.Errorf("local_port on the wire = %v, want %v: %s",
					has, tt.wantInRaw, raw)
			}
		})
	}
}

func TestStoppedPayload(t *testing.T) {
	started := baseTime
	tests := []struct {
		name      string
		stoppedAt time.Time
		reason    StopReason
		wantSecs  int
	}{
		{
			"idle teardown",
			started.Add(90 * time.Second),
			ReasonIdleTimeout,
			90,
		},
		{
			"stopped with the pod",
			started.Add(time.Hour),
			ReasonPodStopped,
			3600,
		},
		{
			// A clock that moved backwards reports zero, not a
			// negative duration.
			"clock went backwards",
			started.Add(-time.Hour),
			ReasonPodDestroyed,
			0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sess := Session{
				ID: "ses_1", Mode: ModeGUI, StartedAt: started,
			}
			ev := StoppedPayload(sess, tt.reason, tt.stoppedAt)
			if ev.Reason != tt.reason {
				t.Errorf("Reason = %q, want %q",
					ev.Reason, tt.reason)
			}
			if ev.DurationSeconds != tt.wantSecs {
				t.Errorf("DurationSeconds = %d, want %d",
					ev.DurationSeconds, tt.wantSecs)
			}
			if ev.SessionID != "ses_1" {
				t.Errorf("SessionID = %q", ev.SessionID)
			}
		})
	}
}

func TestParseMode(t *testing.T) {
	tests := []struct {
		in      string
		want    Mode
		wantErr bool
	}{
		{"gui", ModeGUI, false},
		{"terminal", ModeTerminal, false},
		{"GUI", "", true},
		{"", "", true},
		{"vnc", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got, err := ParseMode(tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("mode = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestStackDisplayEnv(t *testing.T) {
	if got := (Stack{Display: 3}).DisplayEnv(); got != ":3" {
		t.Errorf("DisplayEnv = %q, want :3", got)
	}
}
