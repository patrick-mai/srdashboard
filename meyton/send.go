package meyton

import (
	"fmt"
	"net"
	"strings"
)

// SplitTargets parses a comma-separated host:port list.
func SplitTargets(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

// Dial opens one UDP socket per target. A broadcast address
// (255.255.255.255:5000) reaches every dashboard listening on that port.
func Dial(targets []string) ([]*net.UDPConn, error) {
	var out []*net.UDPConn
	for _, raw := range targets {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		addr, err := net.ResolveUDPAddr("udp4", raw)
		if err != nil {
			closeAll(out)
			return nil, fmt.Errorf("udp %s: %w", raw, err)
		}
		conn, err := net.DialUDP("udp4", nil, addr)
		if err != nil {
			closeAll(out)
			return nil, fmt.Errorf("udp %s: %w", raw, err)
		}
		out = append(out, conn)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no udp target")
	}
	return out, nil
}

// Write sends one datagram to every target.
func Write(conns []*net.UDPConn, body []byte) error {
	var first error
	for _, c := range conns {
		if _, err := c.Write(body); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// Close closes the sockets.
func Close(conns []*net.UDPConn) {
	closeAll(conns)
}

func closeAll(conns []*net.UDPConn) {
	for _, c := range conns {
		if c != nil {
			_ = c.Close()
		}
	}
}
