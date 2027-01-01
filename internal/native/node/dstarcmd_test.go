package node

import (
	"context"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/dstar"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// A D-Star radio links and unlinks with the UR commands: only the station's
// callsign may, a link that is up is not made again, and the Parrot gives way.
func TestDStarCommandLinks(t *testing.T) {
	e, rfl, ds := dstarHatEngine(t, HatDStar, []int{2}, false, true)
	if rfl.dstar == nil {
		t.Fatal("no hook set on a D-Star hat")
	}
	e.o.Reflectors = func(m, ref string) (mode.Target, bool) {
		return mode.Target{ID: "REF001", Name: "Test", Host: "ref001.example.net", Port: 20001}, m == mode.DStar && ref == "REF001 C"
	}
	e.mu.Lock()
	e.cfg.Station.Callsign = "N0CALL"
	e.mu.Unlock()
	send := func(from, ur string) {
		t.Helper()
		c, ok := dstar.ParseCommand(ur)
		if !ok {
			t.Fatalf("%q is no command", ur)
		}
		rfl.dstar(from, c)
	}
	target := func() string {
		if tg := ds.Status().Target; tg != nil {
			return tg.ID
		}
		return ""
	}
	if err := e.Select(context.Background(), mode.EchoTest, nil); err != nil {
		t.Fatal(err)
	}
	send("N1CALL", "REF001CL")
	time.Sleep(50 * time.Millisecond)
	if n := len(ds.Connects()); n != 0 || e.activeModeName() != mode.EchoTest {
		t.Fatalf("another callsign linked: %d connects, mode %s", n, e.activeModeName())
	}
	send("N0CALL", "REF001CL")
	waitFor(t, func() bool { return e.activeModeName() == mode.DStar && target() == "REF001 C" })
	if c := ds.Connects(); len(c) != 1 || c[0].Host != "ref001.example.net" || c[0].Port != 20001 {
		t.Fatalf("connects %+v", c)
	}
	send("N0CALL", "REF001CL")
	send("N1CALL", "       U")
	time.Sleep(50 * time.Millisecond)
	if n := len(ds.Connects()); n != 1 || target() != "REF001 C" {
		t.Fatalf("%d connects, target %q", n, target())
	}
	send("N0CALL", "       U")
	waitFor(t, func() bool { return target() == "" })
	if e.activeModeName() != mode.DStar {
		t.Errorf("mode %s after the unlink", e.activeModeName())
	}
}

func TestDStarCommandOnlyOnDStarHat(t *testing.T) {
	if _, rfl, _ := dstarHatEngine(t, HatYSF, []int{2}, false, true); rfl.dstar != nil {
		t.Error("hook set on a YSF hat")
	}
}
