package network

import (
	"context"
	"net"
	"testing"
)

func TestLocalPortReused(t *testing.T) {
	srv, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	var lp LocalPort
	ctx := context.Background()
	c1, err := lp.DialUDP(ctx, srv.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	p1 := c1.LocalAddr().(*net.UDPAddr).Port
	c1.Close()
	c2, err := lp.DialUDP(ctx, srv.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()
	if p2 := c2.LocalAddr().(*net.UDPAddr).Port; p2 != p1 {
		t.Fatalf("second dial from port %d, want %d", p2, p1)
	}
}

func TestLocalPortTakenFallsBack(t *testing.T) {
	srv, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	var lp LocalPort
	ctx := context.Background()
	c1, err := lp.DialUDP(ctx, srv.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c1.Close() // still open: the port is taken
	p1 := c1.LocalAddr().(*net.UDPAddr).Port
	c2, err := lp.DialUDP(ctx, srv.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()
	p2 := c2.LocalAddr().(*net.UDPAddr).Port
	if p2 == p1 {
		t.Fatalf("second dial reused the busy port %d", p1)
	}
	if lp.port != p2 {
		t.Fatalf("remembered port %d, want the new one %d", lp.port, p2)
	}
}

func TestLocalPortReset(t *testing.T) {
	var lp LocalPort
	lp.port = 12345
	lp.Reset()
	if lp.port != 0 {
		t.Fatal("Reset kept the port")
	}
}
