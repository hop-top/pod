package cli

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"hop.top/pod/internal/computeruse"
	"hop.top/pod/internal/config"
	"hop.top/pod/internal/domain"
	"hop.top/pod/internal/ssh"
)

// The display stack has exactly the lifetime of the pod (ADR-014), so
// the pod verbs own it: `pod start` brings it up, `pod stop` takes it
// down, `pod destroy` makes sure nothing survives the pod. There is no
// separate teardown verb to forget to run.
//
// Two rules govern every path in this file.
//
// The display never fails the pod verb. Starting a pod is the point of
// `pod start`; a framebuffer that would not come up is a degraded pod,
// not a failed one, and reporting failure after the adapter already
// started the pod would strand the user with a running pod and a
// non-zero exit. So display problems are reported on stderr and the
// verb keeps its own result. The same reasoning is stronger still on
// stop and destroy: refusing to stop a pod because its display would
// not tear down is precisely the orphaned-process outcome US-0123
// exists to prevent.
//
// A pod whose transport cannot forward ports has no display to manage.
// The mock adapter's SSHConfig() is nil and its Forward is a no-op, so
// there is no pod-side shell to run Xvnc on and no tunnel to reach it
// through. Those pods are noted and skipped, never failed: mock is
// documented as simulated, and it is what the CLI suite and the
// conformance cassettes run against.

// displayEffectKind is the plan effect Kind reported for the display
// stack in a --dry-run preview.
const displayEffectKind = "update"

// displayTarget names the display stack of a pod in plans and notes.
func displayTarget(podName string) string {
	return "display:" + podName
}

// displayDriver is the slice of computer-use behaviour the pod verbs
// need. It exists so tests substitute a recorder for the real SSH and
// tunnel machinery, and so start/stop/destroy state their intent in
// lifecycle terms rather than in provisioner calls.
type displayDriver interface {
	// Up brings the stack up and opens the local tunnel, returning
	// the recorded viewer session. Reused reports that a live stack
	// was found and left alone.
	Up(
		ctx context.Context, pod *domain.Pod, conn domain.Connector,
	) (sess computeruse.Session, reused bool, err error)
	// Down tears the stack down and clears local session state for
	// the pod.
	Down(
		ctx context.Context,
		pod *domain.Pod,
		conn domain.Connector,
		reason computeruse.StopReason,
	) error
}

// newDisplayDriver builds the driver a pod verb uses for one resolved
// pod, or reports why that pod gets no display stack.
//
// A non-empty skip is not a failure: it is a pod whose transport
// cannot carry a display, which is a fact about the adapter and not
// an error to raise. Returning it from the same call that builds the
// driver keeps "is there a stack to manage" and "what manages it" from
// drifting apart.
//
// It is a variable so tests replace the whole stack — SSH client,
// session store, and tunnel — with a recorder, without any of them
// reaching a network or the user's real state file.
var newDisplayDriver = func(
	r resolvedConnector,
) (drv displayDriver, skip string, err error) {
	if skip := computerUseSkipReason(r); skip != "" {
		return nil, skip, nil
	}
	client, cerr := ssh.NewDefaultClient(nil)
	if cerr != nil {
		return nil, "", fmt.Errorf(
			"computer-use: ssh client: %w", cerr)
	}
	store, serr := computeruse.NewSessionStore("")
	if serr != nil {
		return nil, "", serr
	}
	pub, perr := eventPublisher()
	if perr != nil {
		return nil, "", perr
	}
	return &sshDisplayDriver{
		prov:  computeruse.NewProvisioner(client),
		store: store,
		pub:   pub,
	}, "", nil
}

// sshDisplayDriver is the production driver: a real provisioner over
// SSH, a real local session store, and a real SSH local forward.
type sshDisplayDriver struct {
	prov  *computeruse.Provisioner
	store *computeruse.SessionStore
	// pub is the event bus. Nil is supported — cmd/pod wires a nil
	// publisher today — and computeruse.Publish absorbs it.
	pub computeruse.Publisher
	// tunnels holds the closers for forwards this driver opened,
	// which covers only the case where one command both opens and
	// closes a forward.
	//
	// A forward `pod start` leaves behind is NOT reclaimed when that
	// process exits — this comment used to claim it was, and the
	// observed behaviour is the opposite: the socat carrying it is
	// reparented to PID 1 and goes on holding the local port after
	// the pod is stopped and destroyed. So the session record carries
	// the forward's pid, and Down kills it when this map cannot.
	tunnels map[string]io.Closer
}

func (d *sshDisplayDriver) Up(
	ctx context.Context, pod *domain.Pod, conn domain.Connector,
) (computeruse.Session, bool, error) {
	// The tunnel is checked before the stack is touched. A view is
	// nothing but a tunnel, so a transport that cannot carry one has
	// no display worth starting — and starting it anyway would leave
	// an Xvnc running on the pod that nobody can ever reach.
	if !computeruse.CanTunnel(conn) {
		return computeruse.Session{}, false, fmt.Errorf(
			"%w: pod %q has no forwarding transport",
			computeruse.ErrNoTunnel, pod.Name)
	}

	// Ensure is health-check-first, so a repeat start re-forwards
	// onto the running stack instead of racing a second Xvnc onto
	// the same display (US-0123 scenario 2).
	stack, err := d.prov.Ensure(ctx, pod, conn)
	if err != nil {
		return computeruse.Session{}, false, err
	}

	// A reused stack keeps its recorded session, and with it the
	// local port the user already has open in a browser. Only a
	// missing record forces a fresh forward.
	if stack.Reused {
		if sess, getErr := d.store.Get(pod.ID); getErr == nil {
			if touchErr := d.store.Touch(
				pod.ID, time.Now().UTC(),
			); touchErr != nil {
				return computeruse.Session{}, false, touchErr
			}
			// A reused stack is still a viewer being opened, so
			// it is still worth an event. Emitting only on a
			// fresh start would make the log claim a viewer was
			// opened once when it was opened every time.
			_ = computeruse.Publish(
				ctx, d.pub, computeruse.TopicStarted,
				computeruse.StartedPayload(sess),
			)
			return sess, true, nil
		}
	}

	configured, err := config.GetInt(config.KeyComputerUsePort)
	if err != nil {
		// An unreadable port setting is not a reason to refuse a
		// display: fall back to an OS-assigned port.
		configured = 0
	}
	localPort, err := computeruse.FreeLocalPort(configured)
	if err != nil {
		return computeruse.Session{}, false, err
	}

	closer, err := computeruse.OpenTunnel(
		ctx, conn, pod.Name, localPort, stack,
	)
	if err != nil {
		return computeruse.Session{}, false, err
	}

	now := time.Now().UTC()
	sess := computeruse.Session{
		ID:         computeruse.NewSessionID(pod.ID, now),
		PodID:      pod.ID,
		PodName:    pod.Name,
		Mode:       computeruse.ModeGUI,
		LocalPort:  localPort,
		RemotePort: stack.WebPort,
		Display:    stack.Display,
		MachineID:  computeruse.MachineID(),
		Secret:     stack.Secret,
		ForwardPID: computeruse.ForwardPID(closer),
		StartedAt:  now,
		LastSeen:   now,
	}
	if err := d.store.Save(sess); err != nil {
		_ = closer.Close()
		return computeruse.Session{}, false, err
	}
	if d.tunnels == nil {
		d.tunnels = map[string]io.Closer{}
	}
	d.tunnels[pod.ID] = closer

	_ = computeruse.Publish(
		ctx, d.pub, computeruse.TopicStarted,
		computeruse.StartedPayload(sess),
	)
	return sess, stack.Reused, nil
}

func (d *sshDisplayDriver) Down(
	ctx context.Context,
	pod *domain.Pod,
	conn domain.Connector,
	reason computeruse.StopReason,
) error {
	// The recorded session is read before teardown: it carries the
	// id and start time the stopped event reports, and after
	// teardown there is nothing left to read them from.
	sess, sessErr := d.store.Get(pod.ID)

	if closer, ok := d.tunnels[pod.ID]; ok {
		_ = closer.Close()
		delete(d.tunnels, pod.ID)
	} else if sessErr == nil && sess.ForwardPID > 0 {
		// The common case: `pod start` opened the forward and
		// exited, so its closer is gone and the socat it left
		// behind was reparented rather than reaped. Killing it
		// here is what keeps the local port from being held by a
		// tunnel to a pod that is being torn down.
		// A forward that will not die is not a reason to fail the
		// teardown: the same rule that keeps a stuck display from
		// failing `pod stop` applies here, and the record is
		// cleared below either way.
		_ = computeruse.KillForward(sess.ForwardPID)
	}

	teardownErr := d.prov.Teardown(ctx, pod, conn)

	// Local state is cleared even when the remote teardown failed.
	// A record pointing at a stack that may or may not be there is
	// worse than no record: the next start re-probes the pod and
	// converges on the truth, while a stale row would hand the user
	// a URL for a tunnel that is gone.
	delErr := d.store.Delete(pod.ID)

	if sessErr == nil {
		_ = computeruse.Publish(
			ctx, d.pub, computeruse.TopicStopped,
			computeruse.StoppedPayload(
				sess, reason, time.Now().UTC()),
		)
	}

	if teardownErr != nil {
		return teardownErr
	}
	return delErr
}

// computerUseSkipReason explains why a pod with the capability gets no
// display stack, or "" when the stack should be managed.
//
// The check is the transport's, not the provider's: the connector
// declares whether it forwards, and gating on an adapter name list
// would silently miss any future adapter with the same shape.
func computerUseSkipReason(r resolvedConnector) string {
	if r.Pod == nil || !r.Pod.Spec.ComputerUse {
		return ""
	}
	if !r.CanTunnel() {
		return fmt.Sprintf(
			"pod %q runs on the %q provider, which cannot forward "+
				"the view to a local port",
			r.Pod.Name, r.Pod.Spec.Provider)
	}
	return ""
}

// --- idle reaping ----------------------------------------------------

// idleSweeper is the slice of reaping the pod verbs need. It exists
// for the same reason displayDriver does: a test substitutes a
// recorder for the real store-and-SSH machinery.
type idleSweeper interface {
	Reap(
		ctx context.Context, timeout time.Duration,
	) (computeruse.ReapResult, error)
}

// newIdleSweeper builds the reaper one verb invocation uses, or nil
// when there is no local session state to sweep.
//
// It is a variable for the same reason newDisplayDriver is: tests
// replace the whole thing rather than reaching a network.
var newIdleSweeper = func(a *App) (idleSweeper, error) {
	store, err := a.sessionStore()
	if err != nil {
		return nil, err
	}
	pub, perr := eventPublisher()
	if perr != nil {
		return nil, perr
	}
	return &computeruse.Reaper{
		Store:     store,
		Teardown:  a.reapTeardown,
		Publisher: pub,
	}, nil
}

// reapTeardown tears one idle session's stack down.
//
// It re-resolves the pod by name through the same path the verbs use,
// because a session record is local scratch and the pod behind it may
// since have been stopped, destroyed, or moved to an adapter with no
// transport. Every one of those is ErrSkipReap rather than a failure:
// the sweep is opportunistic, and a pod it cannot reach is a pod whose
// record is worth keeping until it can.
func (a *App) reapTeardown(
	ctx context.Context, sess computeruse.Session,
) error {
	r, err := resolveConnector(ctx, a.Comp, sess.PodName)
	if err != nil {
		return fmt.Errorf("%w: %v", computeruse.ErrSkipReap, err)
	}
	driver, skip, err := newDisplayDriver(r)
	if err != nil {
		return err
	}
	if skip != "" {
		return fmt.Errorf("%w: %s", computeruse.ErrSkipReap, skip)
	}
	return driver.Down(
		ctx, r.Pod, r.Conn, computeruse.ReasonIdleTimeout,
	)
}

// reapIdleDisplays sweeps viewer sessions idle past
// computer-use.idle-timeout and reports what it tore down on stderr.
//
// It returns nothing by design, for the same reason manageDisplay
// does: reaping someone else's stale viewer must never decide whether
// the verb the user actually ran succeeds.
func (a *App) reapIdleDisplays(cmd *cobra.Command) {
	secs, err := config.GetInt(config.KeyComputerUseIdleTimeout)
	if err != nil || secs <= 0 {
		// Unreadable or zero both mean "do not reap". Guessing a
		// timeout here would tear down viewers the user never
		// asked to lose.
		return
	}

	sweeper, err := newIdleSweeper(a)
	if err != nil {
		return
	}

	res, err := sweeper.Reap(cmd.Context(), time.Duration(secs)*time.Second)
	if err != nil {
		noteDisplay(cmd, "idle sweep failed: %v", err)
		return
	}
	for _, name := range res.Reaped {
		noteDisplay(cmd,
			"display stack for pod %q torn down (%s)",
			name, computeruse.ReasonIdleTimeout)
	}
	for _, name := range res.Skipped {
		noteDisplay(cmd,
			"idle viewer for pod %q could not be reached; "+
				"its record is kept for the next sweep", name)
	}
	for _, rerr := range res.Errs {
		noteDisplay(cmd, "idle sweep: %v", rerr)
	}
}

// noteDisplay writes an informational line about the display stack to
// stderr. Stdout carries the verb's own structured result, so a note
// must never land there: a JSON consumer parses stdout.
func noteDisplay(cmd *cobra.Command, format string, args ...any) {
	cmd.PrintErrf("computer-use: "+format+"\n", args...)
}

// manageDisplay is the one entry point start, stop, and destroy share.
//
// It resolves the pod's transport, decides whether there is a display
// to manage at all, runs the requested lifecycle step, and reports
// what happened on stderr. It returns no error by design: see the
// package note above — the display never decides the pod verb's fate.
func (a *App) manageDisplay(
	cmd *cobra.Command,
	pod *domain.Pod,
	up bool,
	reason computeruse.StopReason,
) {
	if pod == nil || !pod.Spec.ComputerUse {
		return
	}
	ctx := cmd.Context()

	r, err := resolveConnector(ctx, a.Comp, pod.Name)
	if err != nil {
		noteDisplay(cmd,
			"could not reach pod %q to manage the display: %v",
			pod.Name, err)
		return
	}
	driver, skip, err := newDisplayDriver(r)
	if err != nil {
		noteDisplay(cmd, "display stack unavailable: %v", err)
		return
	}
	if skip != "" {
		noteDisplay(cmd, "display stack skipped — %s", skip)
		return
	}

	if !up {
		if err := driver.Down(ctx, r.Pod, r.Conn, reason); err != nil {
			noteDisplay(cmd,
				"display stack teardown reported an error "+
					"(%s): %v", reason, err)
			return
		}
		noteDisplay(cmd, "display stack torn down (%s)", reason)
		return
	}

	sess, reused, err := driver.Up(ctx, r.Pod, r.Conn)
	if err != nil {
		noteDisplay(cmd,
			"display stack did not come up: %v — pod %q is "+
				"running; retry with `pod start %s`",
			err, pod.Name, pod.Name)
		return
	}
	verb := "up"
	if reused {
		verb = "reused"
	}
	if url := sess.ViewURL(); url != "" {
		noteDisplay(cmd, "display stack %s at %s", verb, url)
		return
	}
	noteDisplay(cmd, "display stack %s", verb)
}

// eventPublisher builds the publisher the display verbs emit through,
// or a nil one when no event log is configured.
//
// The viewer lifecycle events were implemented long before anything
// consumed them: cmd/pod handed the driver a nil publisher, and
// computeruse.Publish absorbs nil, so `pod.computer-use.*` reached
// nothing. This is the seam that makes them observable without
// requiring a message bus to exist first — a path turns the events on,
// no path leaves them exactly as inert as before.
//
// It is a variable so tests substitute a recorder rather than writing
// to the developer's real state directory.
var eventPublisher = func() (computeruse.Publisher, error) {
	path, err := config.Get(config.KeyComputerUseEventLog)
	if err != nil || strings.TrimSpace(path) == "" {
		// An unreadable setting is not a reason to refuse a
		// display: events are observation, never the point of
		// the operation that emits them.
		return nil, nil
	}
	return computeruse.KitPublisher{
		Publisher: &computeruse.FilePublisher{Path: path},
	}, nil
}
