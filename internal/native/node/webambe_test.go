package node

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/vocoder/ambe3000/emu"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// The browser talks on the real modes (dv.Mode), which code with the vocoder
// the engine itself gives them (modeAMBE), as on every node. The key-up and
// each step ask that vocoder whether it is down while they hold the engine's
// lock: 1.9.0 froze there.

// webAMBENode is a node with the modes and what each sends to its network,
// and with an encoder for each timeslot in Split, else one.
type webAMBENode struct {
	*rig
	nets  map[string]*dvNet
	chips [2]*emu.Chip // of the only encoder, or of TS1 and TS2
}

// inTime runs f, which would never return if the node froze.
func inTime(t *testing.T, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("the node froze: %s", what)
	}
}

func newWebAMBENode(t *testing.T, split bool, modes ...string) *webAMBENode {
	t.Helper()
	n := &webAMBENode{nets: map[string]*dvNet{}}
	cfg := quietConfig()
	refl := []mode.Target{{ID: "Alpha", Name: "Alpha room", Host: "192.0.2.7", Port: 42000}, {ID: "65000", Name: "TG 65000", Host: "192.0.2.9", Port: 41400}}
	for i, m := range modes {
		cfg.Modes[m] = mode.Settings{Values: map[string]string{dv.KeyDMRID: "1234567", dv.KeyAddress: fmt.Sprintf("192.0.2.%d", 4+i), dv.KeyNXDNID: "12345"}}
	}
	chip, port := serveChip(t)
	n.chips[0] = chip
	adv := &cfg.Station.Advanced
	adv.Vocoder, adv.AMBEServer = VocoderServer, fmt.Sprintf("127.0.0.1:%d", port)
	if split {
		n.chips[1], adv.AMBEPort2 = serveChip(t)
	}
	var mu sync.Mutex
	o := Options{Build: func(name string, env mode.Env, s mode.Settings) (mode.Mode, error) {
		s.Reflectors = refl
		mu.Lock()
		defer mu.Unlock()
		nw := &dvNet{}
		n.nets[name] = nw
		return dv.New(name, env, s, dv.Options{
			NewNetwork: func(ctl.NetConfig, ctl.Identity) (network.Network, error) { return nw, nil },
			TxTimeout:  time.Hour, RxSilence: time.Hour,
		})
	}}
	n.rig = &rig{t: t, r: radio.NewFake(), now: t0}
	o.Radio, o.Now = n.r, n.clock
	if split {
		mc := &MMDVMConfig{Split: true, RXFreqHz: 441000000, TXFreqHz: 446000000}
		cfg.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: mc}
		iface, _ := radio.Resolve(radio.PresetMMDVM, radio.Overrides{}, false)
		o.RadioInfo = radio.Info{Interface: iface}
		o.Modem, o.ModemConfig = &testModem{st: radio.ModemStatus{Open: true}}, mc.ResolvedFor(cfg.Station)
		o.RF = &tapRF{slotRF: slotRF{slots: []int{1, 2}}}
	}
	e, err := New(cfg, o)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	n.e = e
	waitEncoders(t, e)
	if e.hatLvl != nil {
		e.hatLvl.reprobe()
		waitFor(t, func() bool { return !e.hatLvl.vocMissing.Load() })
	}
	return n
}

// link selects mode m on slot and links it to target id.
func (n *webAMBENode) link(t *testing.T, slot int, m, id string) {
	t.Helper()
	if err := n.e.SelectSlot(context.Background(), slot, m, &mode.Target{ID: id}); err != nil {
		t.Fatal(err)
	}
	nw := n.nets[m]
	waitDV(t, m+" linked", func() bool { nw.mu.Lock(); defer nw.mu.Unlock(); return len(nw.tunes) > 0 })
}

// talk keys up on slot and talks until a call of m has 8 coded frames.
func (n *webAMBENode) talk(t *testing.T, o *WebOwner, slot int, m string) {
	t.Helper()
	inTime(t, m+": key-up", func() { wantWeb(t, n.e.WebKey(o, slot), WebTX, "") })
	inTime(t, m+": talking", func() {
		for i := 0; i < 1500; i++ {
			if _, v, _ := n.nets[m].sent(); len(v) >= 8 {
				return
			}
			n.e.WebFrame(o, slot, frame(1234))
			n.step(1)
			time.Sleep(3 * time.Millisecond)
		}
	})
	if h, v, _ := n.nets[m].sent(); len(h) != 1 || len(v) < 8 {
		t.Fatalf("%s: %d headers and %d voice frames at the network", m, len(h), len(v))
	}
}

func (n *webAMBENode) close(t *testing.T) {
	t.Helper()
	inTime(t, "close", func() { n.e.Close() })
}

func TestWebTxOwnVocoder(t *testing.T) {
	for m, id := range map[string]string{mode.DMR: "91", mode.YSF: "Alpha", mode.NXDN: "65000"} {
		t.Run(m, func(t *testing.T) {
			n := newWebAMBENode(t, false, m)
			n.link(t, 0, m, id)
			o := NewWebOwner()
			n.talk(t, o, 0, m)
			if n.chips[0].Encodes.Load() == 0 {
				t.Fatal("the encoder coded nothing")
			}
			inTime(t, "letting go", func() { n.e.WebUnkey(o) })
			waitDV(t, "the end of the call", func() bool { _, _, ends := n.nets[m].sent(); return len(ends) == 1 })
			n.close(t)
		})
	}
}

// The stick or server stops answering in the call: the call ends, the browser
// is told, a new key-up is refused, and the node runs on. Once the encoder
// answers the browser can talk again.
func TestWebTxOwnVocoderDropsOut(t *testing.T) {
	n := newWebAMBENode(t, false, mode.DMR)
	n.link(t, 0, mode.DMR, "91")
	o := NewWebOwner()
	n.talk(t, o, 0, mode.DMR)
	n.chips[0].Silent.Store(true)
	inTime(t, "the encoder dropping out", func() {
		st := n.talkUntil(t, o, "the end", func(s WebState) bool { return s.PTT != WebTX })
		wantWeb(t, st, WebEnded, WebWhyVocoder)
	})
	waitDV(t, "the end of the call", func() bool { _, _, ends := n.nets[mode.DMR].sent(); return len(ends) == 1 })
	inTime(t, "a key-up without an encoder", func() {
		wantWeb(t, n.e.WebKey(o, 0), WebDenied, WebWhyVocoder)
		n.e.WebUnkey(o)
		n.e.Status()
	})
	n.chips[0].Silent.Store(false)
	inTime(t, "the encoder back", func() {
		waitFor(t, func() bool { st := n.e.WebKey(o, 0); return st.PTT == WebTX })
	})
	n.close(t)
}

// In Split each timeslot asks after its own encoder: the one of TS1 dropping
// out refuses the browser there and not on TS2.
func TestWebTxOwnVocoderSplit(t *testing.T) {
	n := newWebAMBENode(t, true, mode.DMR, mode.TGIF)
	n.link(t, 1, mode.DMR, "91")
	n.link(t, 2, mode.TGIF, "3100")
	o := NewWebOwner()
	for slot, m := range map[int]string{1: mode.DMR, 2: mode.TGIF} {
		n.talk(t, o, slot, m)
		inTime(t, "letting go", func() { n.e.WebUnkey(o) })
	}
	for i, c := range n.chips {
		if c.Encodes.Load() == 0 {
			t.Fatalf("timeslot %d did not use its own encoder", i+1)
		}
	}
	n.chips[0].Silent.Store(true)
	inTime(t, "TS1's encoder dropping out", func() {
		waitFor(t, func() bool {
			_ = chipDecode(n.e, 1)
			st := n.e.WebKey(o, 1)
			n.e.WebUnkey(o)
			return st.PTT == WebDenied && st.Why == WebWhyVocoder
		})
		wantWeb(t, n.e.WebKey(o, 2), WebTX, "")
		n.e.WebUnkey(o)
	})
	n.close(t)
}
