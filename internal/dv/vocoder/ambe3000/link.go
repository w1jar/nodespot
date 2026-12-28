package ambe3000

import (
	"errors"
	"net"
	"time"
)

// link is the way to the chip: a serial port or an AMBEserver's UDP port.
// read blocks until data comes, its short poll ends (serial: 0 bytes) or the
// link is closed (an error).
type link interface {
	write(p []byte) error
	read(buf []byte) (int, error)
	close() error
}

// udpLink talks to an AMBEserver: one packet per datagram.
type udpLink struct {
	c  *net.UDPConn
	to *net.UDPAddr
}

// lookUp finds the address of an AMBEserver; tests replace it.
var lookUp = func(addr string) (*net.UDPAddr, error) { return net.ResolveUDPAddr("udp", addr) }

// dialUDP opens the link to addr, whose address is at if that is not nil.
func dialUDP(addr string, at *net.UDPAddr) (link, error) {
	if at == nil {
		var err error
		if at, err = lookUp(addr); err != nil {
			return nil, err
		}
	}
	c, err := net.DialUDP("udp", nil, at)
	if err != nil {
		return nil, err
	}
	return &udpLink{c: c, to: at}, nil
}

func (u *udpLink) write(p []byte) error { _, err := u.c.Write(p); return err }

func (u *udpLink) read(buf []byte) (int, error) {
	_ = u.c.SetReadDeadline(time.Now().Add(250 * time.Millisecond))
	n, err := u.c.Read(buf)
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return 0, nil
	}
	// A refused datagram (nothing listening yet) is not the end of the link:
	// the request that sent it times out instead.
	if err != nil && isRefused(err) {
		return 0, nil
	}
	return n, err
}

func (u *udpLink) close() error { return u.c.Close() }
