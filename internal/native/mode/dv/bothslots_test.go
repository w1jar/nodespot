package dv

import (
	"context"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// A DMR network on both slots of a duplex hat logs in with rf_slots=3 and
// sends each RF call on the slot it came in on; otherwise the slot is the
// network's own.
func TestRFBothSlots(t *testing.T) {
	for _, both := range []bool{false, true} {
		n := newChanNet(network.CodecAMBE)
		var cfg ctl.NetConfig
		s := mode.Settings{Values: base[mode.TGIF]}
		m, err := New(mode.TGIF, mode.Env{Callsign: "N0CALL", DMRID: 1234567, RFBothSlots: both}, s, Options{
			NewNetwork: func(c ctl.NetConfig, _ ctl.Identity) (network.Network, error) { cfg = c; return n, nil },
			AMBE:       noAMBE{t}, TxTimeout: time.Hour, RxSilence: time.Hour,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := m.Start(context.Background()); err != nil {
			t.Fatal(err)
		}
		sink := recvT(t, n.ran, "network run")
		if got := cfg.Options["rf_slots"]; (got == "3") != both {
			t.Errorf("both=%v: rf_slots %q", both, got)
		}
		if err := m.Connect(context.Background(), mode.Target{ID: "1997"}); err != nil {
			t.Fatal(err)
		}
		sink.Login(ctl.LoginOK, "")
		recvT(t, n.tunes, "tune")
		waitFor(t, "the target to be linked", func() bool { return m.TuneReady(1) }) // see startFrames
		m.SetFrames(true)
		if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 1997, Slot: 1}); err != nil {
			t.Fatal(err)
		}
		h := recvT(t, n.starts, "start")
		want := 0 // the network's own slot
		if both {
			want = 1
		}
		if h.Slot != want {
			t.Errorf("both=%v: slot %d, want %d", both, h.Slot, want)
		}
		_ = m.Stop()
	}
}
