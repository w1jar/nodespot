package network

import (
	"context"
	"net"
)

// LocalPort keeps the local UDP port of a network's login sessions, so a
// login retried after no answer comes from the same port, as MMDVMHost and
// Pi-Star do. A new port for every try looks like a new client to a NAT
// router or a master's rate limiter. After a session the master did answer,
// call Reset: a late packet of that session must not reach the next login.
// The zero value is ready to use; it is meant for one goroutine (the
// network's Run loop).
type LocalPort struct{ port int }

// DialUDP opens a connected UDP socket to addr ("host:port"). The first call
// lets the system pick the local port and remembers it; later calls bind that
// port again. The socket is dialed afresh each time, so the host name is
// resolved again and the source address follows a network change (a new
// DHCP lease). If the remembered port is taken, it falls back to a new port
// and remembers that one.
func (lp *LocalPort) DialUDP(ctx context.Context, addr string) (*net.UDPConn, error) {
	if lp.port != 0 {
		d := net.Dialer{LocalAddr: &net.UDPAddr{Port: lp.port}}
		if c, err := d.DialContext(ctx, "udp", addr); err == nil {
			return c.(*net.UDPConn), nil
		} else if ctx.Err() != nil {
			return nil, err
		}
	}
	var d net.Dialer
	c, err := d.DialContext(ctx, "udp", addr)
	if err != nil {
		return nil, err
	}
	if a, ok := c.LocalAddr().(*net.UDPAddr); ok {
		lp.port = a.Port
	}
	return c.(*net.UDPConn), nil
}

// Reset forgets the port: the next DialUDP takes a new one.
func (lp *LocalPort) Reset() { lp.port = 0 }
