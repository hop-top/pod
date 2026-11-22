package cli

import (
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"hop.top/kit/go/console/cli"
	"hop.top/kit/go/console/output"
	"hop.top/pod/internal/domain"
)

func (a *App) newForwardCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "forward <name> <local-port>:<remote-port>",
		Short: "Forward a local loopback port to a pod port",
		Long: `Open a loopback-only local port forward to a port on a running pod
and keep it open until interrupted (SIGINT/SIGTERM).`,
		Args: cobra.ExactArgs(2),
		RunE: a.runForward,
	}

	cli.SetSideEffect(cmd, cli.SideEffectInteractive)
	cli.SetIdempotency(cmd, cli.IdempotencyYes)
	cli.SetTopLevelVerb(cmd)
	return cmd
}

func (a *App) runForward(cmd *cobra.Command, args []string) error {
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	podName := args[0]
	localPort, remotePort, err := parsePortMapping(args[1])
	if err != nil {
		return err
	}

	r, err := resolveConnector(ctx, a.Comp, podName)
	if err != nil {
		return err
	}
	if r.Pod.Status != domain.StatusRunning {
		return &output.Error{
			Code:         output.CodeConflict,
			Message:      fmt.Sprintf("pod %q is %s (must be running to forward)", r.Pod.Name, r.Pod.Status),
			SuggestedFix: fmt.Sprintf("run `pod start %s` first", r.Pod.Name),
			ExitCode:     4,
		}
	}
	if !domain.CanForward(r.Conn) {
		return &output.Error{
			Code:         output.CodeGeneric,
			Message:      fmt.Sprintf("provider %q for pod %q does not support port forwarding", r.Pod.Spec.Provider, r.Pod.Name),
			SuggestedFix: "use an adapter that supports port forwarding (for example docker or ssh)",
			ExitCode:     1,
		}
	}

	closer, err := r.Conn.Forward(ctx, localPort, remotePort)
	if err != nil {
		return &output.Error{
			Code:     output.CodeGeneric,
			Message:  fmt.Sprintf("forward 127.0.0.1:%d -> %s:%d: %v", localPort, r.Pod.Name, remotePort, err),
			ExitCode: 1,
		}
	}
	defer func() { _ = closer.Close() }()

	cmd.Printf("Forwarding 127.0.0.1:%d -> %s:%d\n", localPort, r.Pod.Name, remotePort)
	<-ctx.Done()
	return nil
}

func parsePortMapping(spec string) (localPort, remotePort int, err error) {
	lStr, rStr, ok := strings.Cut(spec, ":")
	if !ok {
		return 0, 0, &output.Error{
			Code:         output.CodeUsage,
			Message:      fmt.Sprintf("invalid port mapping %q (want <local>:<remote>)", spec),
			SuggestedFix: "pass port mapping as <local>:<remote>, e.g. 8080:8080",
			ExitCode:     2,
		}
	}
	lp, lerr := strconv.Atoi(lStr)
	rp, rerr := strconv.Atoi(rStr)
	if lerr != nil || rerr != nil || lp < 1 || lp > 65535 || rp < 1 || rp > 65535 {
		return 0, 0, &output.Error{
			Code:         output.CodeUsage,
			Message:      fmt.Sprintf("invalid port numbers in %q (must be 1–65535)", spec),
			SuggestedFix: "pass valid TCP ports 1–65535 as <local>:<remote>",
			ExitCode:     2,
		}
	}
	return lp, rp, nil
}
