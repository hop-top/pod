package forward

// PortMapping maps a local port to a remote port.
type PortMapping struct {
	Local  int
	Remote int
}

// DetectedPort is a remote listening port matched to a
// known service.
type DetectedPort struct {
	Port    int
	Service string
}

// ActiveForward describes a running port-forward tunnel.
type ActiveForward struct {
	Local   int
	Remote  int
	Service string
	PID     int
}
