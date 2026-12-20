package network_test

import (
	"testing"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network/dstar"
	"github.com/w1jar/nodespot/internal/dv/network/nxdn"
	"github.com/w1jar/nodespot/internal/dv/network/p25"
)

// Review 7 on fd47cdc: link sessions are numbered process-wide
// (network.NextSession), D-Star's with NXDN's and P25's, so a session of one
// network never has the number of another's. D-Star had its own counter:
// its first Net and the first NXDN or P25 Net both had session 1.
func TestSessionsProcessWide(t *testing.T) {
	id := ctl.Identity{Callsign: "N0CALL"}
	a, err := dstar.New(ctl.NetConfig{}, id)
	if err != nil {
		t.Fatal(err)
	}
	b, err := nxdn.New(ctl.NetConfig{}, id)
	if err != nil {
		t.Fatal(err)
	}
	c, err := p25.New(ctl.NetConfig{}, id)
	if err != nil {
		t.Fatal(err)
	}
	if a.Session() == b.Session() || a.Session() == c.Session() || b.Session() == c.Session() {
		t.Errorf("D-Star %d, NXDN %d, P25 %d", a.Session(), b.Session(), c.Session())
	}
}
