package dv

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// The status line names a BrandMeister or TGIF talkgroup from the lists, keeps
// the slot suffix after the name, and leaves other modes and unknown
// talkgroups as they were.
func TestStatusNamesTalkgroup(t *testing.T) {
	names := map[string]string{"bm/91": "World-wide", "tgif/91": "Worldwide"}
	for _, c := range []struct {
		name, tg string
		both     bool
		want     string
	}{
		{mode.BM, "91", false, "TG 91 World-wide"},
		{mode.BM, "91", true, "TG 91 World-wide · TS1"},
		{mode.TGIF, "91", false, "TG 91 Worldwide"},
		{mode.BM, "92", false, "TG 92"},
		{mode.DMR, "91", false, "TG 91"},
	} {
		n := newChanNet(network.CodecAMBE)
		s := mode.Settings{Values: base[c.name]}
		env := mode.Env{Callsign: "N0CALL", DMRID: 1234567, RFBothSlots: c.both,
			TGName: func(net, tg string) string { return names[net+"/"+tg] }}
		m, err := New(c.name, env, s, Options{
			NewNetwork: func(ctl.NetConfig, ctl.Identity) (network.Network, error) { return n, nil },
			AMBE:       noAMBE{t}, TxTimeout: time.Hour, RxSilence: time.Hour,
			TuneHold: -1, VoiceHold: -1, // no "hang 15 min" after the name
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := m.Start(context.Background()); err != nil {
			t.Fatal(err)
		}
		sink := recvT(t, n.ran, "network run")
		slot := 0
		if c.both {
			slot = 1
		}
		if err := m.Connect(context.Background(), mode.Target{ID: c.tg, Slot: slot}); err != nil {
			t.Fatal(err)
		}
		sink.Login(ctl.LoginOK, "")
		recvT(t, n.tunes, "tune")
		got := m.Status().Detail
		if !strings.HasSuffix(got, c.want) { // the BrandMeister mode may put its connection in front
			t.Errorf("%s TG %s both=%v: detail %q, want %q", c.name, c.tg, c.both, got, c.want)
		}
		_ = m.Stop()
	}
}
