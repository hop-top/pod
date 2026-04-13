package ssh

import (
	"fmt"
	"net"
	"strings"
)

// DefaultForwardPorts lists ports forwarded by default.
var DefaultForwardPorts = []PortMapping{
	{Local: 8741, Remote: 8741}, // vLLM
	{Local: 8888, Remote: 8888}, // Jupyter
	{Local: 6006, Remote: 6006}, // TensorBoard
}

// PortConflictError reports a local port that is already
// in use.
type PortConflictError struct {
	Port int
	Err  error
}

func (e *PortConflictError) Error() string {
	return fmt.Sprintf(
		"port %d already in use: %v", e.Port, e.Err,
	)
}

func (e *PortConflictError) Unwrap() error { return e.Err }

// PortChecker tests whether local ports are available.
type PortChecker struct {
	// CheckFunc can be replaced in tests. Default uses
	// net.Listen.
	CheckFunc func(port int) error
}

// NewPortChecker returns a checker using net.Listen.
func NewPortChecker() *PortChecker {
	return &PortChecker{
		CheckFunc: defaultPortCheck,
	}
}

// CheckConflicts verifies all ports in the list are
// available locally. Returns nil if all are free.
func (pc *PortChecker) CheckConflicts(
	ports []PortMapping,
) error {
	for _, pm := range ports {
		if err := pc.CheckFunc(pm.Local); err != nil {
			return &PortConflictError{
				Port: pm.Local, Err: err,
			}
		}
	}
	return nil
}

// ForwardArgs builds SSH -L flags for port-forwarding.
func ForwardArgs(ports []PortMapping) []string {
	var args []string
	for _, pm := range ports {
		args = append(args, "-L", fmt.Sprintf(
			"%d:localhost:%d", pm.Local, pm.Remote,
		))
	}
	return args
}

// ForwardDescriptions returns human-readable descriptions
// of active port forwards.
func ForwardDescriptions(ports []PortMapping) []string {
	var descs []string
	for _, pm := range ports {
		descs = append(descs, fmt.Sprintf(
			"%d->%d", pm.Local, pm.Remote,
		))
	}
	return descs
}

// FormatForwards joins forward descriptions for display.
func FormatForwards(ports []PortMapping) string {
	return strings.Join(ForwardDescriptions(ports), ", ")
}

func defaultPortCheck(port int) error {
	ln, err := net.Listen(
		"tcp", fmt.Sprintf("127.0.0.1:%d", port),
	)
	if err != nil {
		return err
	}
	ln.Close()
	return nil
}
