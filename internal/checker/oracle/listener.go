package oracle

import (
	"context"
	"fmt"
	"net"
)

// TCPListenerProbe checks only TCP reachability. It does not send an Oracle
// protocol mutation and is safe to use for Test Connection.
type TCPListenerProbe struct {
	DialContext func(context.Context, string, string) (net.Conn, error)
}

func (p TCPListenerProbe) Probe(ctx context.Context, host string, port int) error {
	dial := p.DialContext
	if dial == nil {
		dialer := net.Dialer{}
		dial = dialer.DialContext
	}
	connection, err := dial(ctx, "tcp", net.JoinHostPort(host, fmt.Sprint(port)))
	if err != nil {
		return ProbeError{Kind: ErrorListener, Err: err}
	}
	if err := connection.Close(); err != nil {
		return ProbeError{Kind: ErrorListener, Err: err}
	}
	return nil
}
