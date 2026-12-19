package dv

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// downAMBE is a vocoder that reports itself down.
type downAMBE struct{ fakeAMBE }

func (downAMBE) Stats() vocoder.Stats { return vocoder.Stats{Down: true} }

// startSlotsAMBE is startSlots with a working AMBE encoder, linked to TG 3100
// on TS1 and TG 91 on TS2.
func startSlotsAMBE(t *testing.T, ambe vocoder.AMBE) (*Mode, *slotNet) {
	t.Helper()
	n := &slotNet{chanNet: newChanNet(network.CodecAMBE), unlSlot: make(chan int, 4), fgtSlot: make(chan int, 4), fgt: make(chan struct{}, 4)}
	m, err := New(mode.DMR, mode.Env{Callsign: "N0CALL", DMRID: 1234567, RFBothSlots: true}, mode.Settings{Values: base[mode.DMR]}, Options{
		NewNetwork: func(ctl.NetConfig, ctl.Identity) (network.Network, error) { return n, nil },
		AMBE:       ambe, TxTimeout: time.Hour, RxSilence: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Stop() })
	sink := recvT(t, n.ran, "network run")
	sink.Login(ctl.LoginOK, "")
	waitFor(t, "ready", func() bool { return m.Status().State == mode.StateReady })
	for _, tg := range []mode.Target{{ID: "3100", Slot: 1}, {ID: "91", Slot: 2}} {
		if err := m.Connect(context.Background(), tg); err != nil {
			t.Fatal(err)
		}
		recvT(t, n.tunes, "tune")
	}
	return m, n
}

// SendSlot sends on the talkgroup of the slot asked for; EndSlotTx ends it.
func TestSendSlotUsesTheSlotsTalkgroup(t *testing.T) {
	m, n := startSlotsAMBE(t, fakeAMBE{})
	var f audio.Frame
	f[0] = 9
	for _, tc := range []struct {
		slot int
		tg   uint32
	}{{1, 3100}, {2, 91}} {
		m.SendSlot(tc.slot, f)
		m.SendSlot(tc.slot, f)
		m.EndSlotTx()
		h := recvT(t, n.starts, "start")
		if h.TG != tc.tg || h.Slot != tc.slot || h.Src != "N0CALL" {
			t.Fatalf("TS%d header %+v", tc.slot, h)
		}
		for i := 0; i < 2; i++ {
			if v := recvT(t, n.voice, "voice"); v.Call != h.Call {
				t.Fatalf("voice of call %d, want %d", v.Call, h.Call)
			}
		}
		if c := recvT(t, n.ends, "end"); c != h.Call {
			t.Fatalf("ended %d, want %d", c, h.Call)
		}
	}
	if m.VocoderDown() {
		t.Error("vocoder down with a working vocoder")
	}
}

// A browser frame never joins an RF call's transmission, and the end of the
// browser's does not cut it.
func TestSendSlotLeavesRFCallsAlone(t *testing.T) {
	m, n := startSlotsAMBE(t, fakeAMBE{})
	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 91, Slot: 2}); err != nil {
		t.Fatal(err)
	}
	h := recvT(t, n.starts, "rf start")
	m.SendSlot(1, audio.Frame{})
	m.EndSlotTx()
	time.Sleep(50 * time.Millisecond)
	select {
	case v := <-n.voice:
		t.Fatalf("browser frame sent in the RF call: %+v", v)
	case c := <-n.ends:
		t.Fatalf("RF call %d ended by the browser", c)
	default:
	}
	m.EndTx()
	if c := recvT(t, n.ends, "rf end"); c != h.Call {
		t.Fatalf("ended %d, want %d", c, h.Call)
	}
}

func TestVocoderDown(t *testing.T) {
	m, _ := startSlotsAMBE(t, downAMBE{})
	if !m.VocoderDown() {
		t.Error("vocoder not down")
	}
}

// slotAMBE is fakeAMBE recording the timeslot each frame was coded for
// (vocoder.SlotOf).
type slotAMBE struct {
	fakeAMBE
	mu    sync.Mutex
	slots []int
}

func (a *slotAMBE) Encode(ctx context.Context, p *[vocoder.PCMSamples]int16) ([vocoder.AMBEBytes]byte, error) {
	a.mu.Lock()
	a.slots = append(a.slots, vocoder.SlotOf(ctx))
	a.mu.Unlock()
	return a.fakeAMBE.Encode(ctx, p)
}

func (a *slotAMBE) take() []int {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.slots
	a.slots = nil
	return s
}

// On a mode with a talkgroup per slot, the browser's audio is coded for the
// slot its call goes out on (vocoder.WithSlot), so a chip pinned per
// timeslot holds it to that slot's pin.
func TestSendSlotCodesForItsSlot(t *testing.T) {
	a := &slotAMBE{}
	m, n := startSlotsAMBE(t, a)
	var f audio.Frame
	f[0] = 9
	for _, slot := range []int{1, 2, 1} {
		m.SendSlot(slot, f)
		m.SendSlot(slot, f)
		m.EndSlotTx()
		h := recvT(t, n.starts, "start")
		recvT(t, n.voice, "voice")
		recvT(t, n.voice, "voice")
		if c := recvT(t, n.ends, "end"); c != h.Call {
			t.Fatalf("ended %d, want %d", c, h.Call)
		}
		if got := a.take(); len(got) != 2 || got[0] != slot || got[1] != slot || h.Slot != slot {
			t.Fatalf("TS%d call (header on TS%d) coded for slots %v", slot, h.Slot, got)
		}
	}
}
