package dv

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/tgifapi"
)

// arbNet is chanNet with a call hang and ReleaseSlot, as the Homebrew
// client has them.
type arbNet struct {
	*chanNet
	mu       sync.Mutex
	hang     uint32
	hangSlot int
	left     time.Duration
	released chan int
	aired    []airedCall
	speech   func(slot int, tg uint32) // network.SpeechTeller
	sink     network.Sink              // set by startArb
}

func (n *arbNet) OnSpeechCall(f func(slot int, tg uint32)) {
	n.mu.Lock()
	n.speech = f
	n.mu.Unlock()
}

// heard tells the mode a call with speech to tg on slot ended.
func (n *arbNet) heard(slot int, tg uint32) {
	n.mu.Lock()
	f := n.speech
	n.mu.Unlock()
	f(slot, tg)
}

type airedCall struct {
	call uint64
	at   time.Time
}

func (n *arbNet) HangAired(call uint64, at time.Time) {
	n.mu.Lock()
	n.aired = append(n.aired, airedCall{call, at})
	n.mu.Unlock()
}

func (n *arbNet) HangTG(int) (uint32, int, time.Duration) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.hang, n.hangSlot, n.left
}

func (n *arbNet) ReleaseSlot(_ context.Context, slot int) error {
	n.released <- slot
	return nil
}

// StartHang implements network.HangStarter.
func (n *arbNet) StartHang(slot int, tg uint32) bool {
	n.setHang(tg, slot, 10*time.Second)
	return true
}

func (n *arbNet) setHang(tg uint32, slot int, left time.Duration) {
	n.mu.Lock()
	n.hang, n.hangSlot, n.left = tg, slot, left
	n.mu.Unlock()
}

// fakeClock is a settable mode.Env.Now.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
func (c *fakeClock) add(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

// startArb starts mode name on an arbNet, logged in and tuned to target
// (none when target.ID is "").
func startArb(t *testing.T, name string, target mode.Target) (*Mode, *arbNet, *fakeClock) {
	return startArbWith(t, name, target, arbSetup{})
}

// arbSetup changes startArb's mode: values added to its settings, its
// environment, and the network built (wrap: from the arbNet).
type arbSetup struct {
	values map[string]string
	env    func(*mode.Env)
	wrap   func(*arbNet) network.Network
}

func startArbWith(t *testing.T, name string, target mode.Target, a arbSetup) (*Mode, *arbNet, *fakeClock) {
	t.Helper()
	n := &arbNet{chanNet: newChanNet(network.CodecAMBE), released: make(chan int, 4)}
	var nn network.Network = n
	if a.wrap != nil {
		nn = a.wrap(n)
	}
	clk := &fakeClock{now: time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)}
	vals := map[string]string{}
	for k, v := range base[name] {
		vals[k] = v
	}
	for k, v := range a.values {
		vals[k] = v
	}
	s := mode.Settings{Values: vals, Reflectors: reflectors}
	env := mode.Env{Callsign: "N0CALL", Now: clk.Now}
	if a.env != nil {
		a.env(&env)
	}
	m, err := New(name, env, s, Options{
		NewNetwork: func(ctl.NetConfig, ctl.Identity) (network.Network, error) { return nn, nil },
		AMBE:       fakeAMBE{}, TxTimeout: time.Hour, RxSilence: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Stop() })
	sink := recvT(t, n.ran, "network run")
	n.sink = sink
	sink.Login(ctl.LoginOK, "")
	waitFor(t, "login", func() bool { m.mu.Lock(); defer m.mu.Unlock(); return m.loggedIn })
	if target.ID != "" {
		if err := m.Connect(context.Background(), target); err != nil {
			t.Fatal(err)
		}
		recvT(t, n.tunes, "tune")
	}
	return m, n, clk
}

// A tune with no keyup for 15 minutes ends quietly: the network releases
// it (no unlink), the mode is Ready and the node is told. A keyup holds it
// for another 15 minutes.
func TestTuneLapses(t *testing.T) {
	for _, name := range []string{mode.DMR} {
		t.Run(name, func(t *testing.T) {
			m, n, clk := startArb(t, name, mode.Target{ID: "3100"})
			if m.StartsOpen() != (name == mode.DMR) {
				t.Errorf("StartsOpen %v", m.StartsOpen())
			}
			var mu sync.Mutex
			var told []*mode.Target
			m.OnRetune(func(tg *mode.Target) { mu.Lock(); told = append(told, tg); mu.Unlock() })
			if d := m.Status().Detail; d != "TG 3100 · hang 15 min" {
				t.Errorf("detail %q", d)
			}

			clk.add(14 * time.Minute)
			if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 3100, Slot: 2}); err != nil {
				t.Fatal(err)
			}
			recvT(t, n.starts, "StartTX")
			_ = m.EndFrames()
			recvT(t, n.ends, "EndTX")
			clk.add(14 * time.Minute)
			quiet(t, n.released, "release after a keyup")
			if d := m.Status().Detail; d != "TG 3100 · hang 1 min" {
				t.Errorf("detail %q", d)
			}

			clk.add(time.Minute + time.Second)
			if s := recvT(t, n.released, "release"); s != 0 {
				t.Errorf("released slot %d", s)
			}
			waitFor(t, "ready", func() bool { return m.Status().State == mode.StateReady && m.Status().Target == nil })
			waitFor(t, "told", func() bool { mu.Lock(); defer mu.Unlock(); return len(told) == 1 && told[0] == nil })
			quiet(t, n.unl, "unlink")
			quiet(t, n.released, "a second release")
		})
	}
}

// A TGIF tune is not timed: TGIF keeps the link, so the tune stays until it
// is changed, released or unlinked, whatever is heard. It still comes back
// on activation (it does not start Open).
func TestTGIFTuneKept(t *testing.T) {
	m, n, clk := startArb(t, mode.TGIF, mode.Target{ID: "3100"})
	if m.StartsOpen() {
		t.Error("TGIF starts Open")
	}
	if d := m.Status().Detail; d != "TG 3100" {
		t.Errorf("detail %q", d)
	}
	n.heard(2, 91)
	clk.add(48 * time.Hour)
	quiet(t, n.released, "release")
	quiet(t, n.unl, "unlink")
	if tg := m.Status().Target; tg == nil || tg.ID != "3100" {
		t.Fatalf("tune %v", tg)
	}
}

// A tune hold of 0 keeps a tuned static until it is changed.
func TestTuneHoldZeroKeeps(t *testing.T) {
	m, n, clk := startArbWith(t, mode.DMR, mode.Target{ID: "3100"}, arbSetup{values: map[string]string{
		KeyTuneHold: "0", KeyStatics: FormatStatics([]Static{{Slot: 2, TG: 3100}}),
	}})
	if d := m.Status().Detail; d != "TG 3100" {
		t.Errorf("detail %q", d)
	}
	clk.add(48 * time.Hour)
	quiet(t, n.released, "release")
	if m.Status().Target == nil {
		t.Fatal("tune ended")
	}
}

// The tune hold setting: minutes, 15 when unset or not a number, forever
// at 0, a day at most.
func TestTuneHoldOf(t *testing.T) {
	for v, want := range map[string]time.Duration{
		"": 15 * time.Minute, "x": 15 * time.Minute, "-3": 15 * time.Minute,
		"0": -1, "45": 45 * time.Minute, "99999": 24 * time.Hour,
	} {
		if got := TuneHoldOf(mode.Settings{Values: map[string]string{KeyTuneHold: v}}); got != want {
			t.Errorf("%q: %v, want %v", v, got, want)
		}
	}
	for _, name := range []string{mode.BM, mode.TGIF, mode.DMR} {
		d, _ := lookupDef(name)
		found, has := false, false
		for _, f := range d.fields {
			if f.Key == KeyTuneHold {
				has = true
				found = f.Advanced && f.Default == "15" && f.HatOnly == (name == mode.BM)
			}
		}
		if name == mode.TGIF {
			if has {
				t.Error("TGIF has a tune hold field")
			}
		} else if !found {
			t.Errorf("%s: no tune hold field as expected", name)
		}
	}
}

// On DMR+ a tuned static is held by voice (the tune hold), a tuned dynamic
// by keyups only: a call with speech keeps the static and not the dynamic.
// Neither is unlinked when it lapses: the master keeps the static and drops
// the dynamic itself.
func TestStaticTuneHeldByVoice(t *testing.T) {
	statics := map[string]string{KeyStatics: FormatStatics([]Static{{Slot: 2, TG: 3100}})}
	t.Run("static", func(t *testing.T) {
		m, n, clk := startArbWith(t, mode.DMR, mode.Target{ID: "3100"}, arbSetup{values: statics})
		for i := 0; i < 4; i++ {
			clk.add(14 * time.Minute)
			n.heard(2, 3100)
		}
		clk.add(14 * time.Minute)
		quiet(t, n.released, "release with voice")
		if d := m.Status().Detail; d != "TG 3100 · hang 1 min" {
			t.Errorf("detail %q", d)
		}
		n.heard(2, 91) // another talkgroup
		clk.add(time.Minute + time.Second)
		if s := recvT(t, n.released, "release"); s != 0 {
			t.Errorf("released slot %d", s)
		}
		waitFor(t, "ready", func() bool { return m.Status().Target == nil })
		quiet(t, n.unl, "unlink")
	})
	t.Run("dynamic", func(t *testing.T) {
		m, n, clk := startArbWith(t, mode.DMR, mode.Target{ID: "3101"}, arbSetup{values: statics})
		clk.add(14 * time.Minute)
		n.heard(2, 3101)
		clk.add(time.Minute + time.Second)
		recvT(t, n.released, "release of the dynamic")
		waitFor(t, "ready", func() bool { return m.Status().Target == nil })
		quiet(t, n.unl, "unlink")
	})
	t.Run("setting", func(t *testing.T) {
		vals := map[string]string{KeyTuneHold: "60"}
		for k, v := range statics {
			vals[k] = v
		}
		m, n, clk := startArbWith(t, mode.DMR, mode.Target{ID: "3100"}, arbSetup{values: vals})
		if d := m.Status().Detail; d != "TG 3100 · hang 60 min" {
			t.Errorf("detail %q", d)
		}
		clk.add(59 * time.Minute)
		quiet(t, n.released, "release before the hour")
		clk.add(time.Minute + time.Second)
		recvT(t, n.released, "release after the hour")
	})
}

// slotArbNet is an arbNet that keeps a target per slot (network.SlotUnlinker).
type slotArbNet struct {
	*arbNet
	unlinked chan int
}

func (n *slotArbNet) UnlinkSlot(_ context.Context, slot int) error { n.unlinked <- slot; return nil }
func (n *slotArbNet) ForgetSlot(context.Context, int) error        { return nil }

// With a tune per slot, neither TGIF tune lapses.
func TestTGIFSlotTunesKept(t *testing.T) {
	m, n, clk := startArbWith(t, mode.TGIF, mode.Target{ID: "3100", Slot: 1}, arbSetup{
		env: func(e *mode.Env) { e.RFBothSlots = true },
		wrap: func(a *arbNet) network.Network {
			return &slotArbNet{arbNet: a, unlinked: make(chan int, 4)}
		},
	})
	if err := m.Connect(context.Background(), mode.Target{ID: "91", Slot: 2}); err != nil {
		t.Fatal(err)
	}
	recvT(t, n.tunes, "tune TS2")
	clk.add(48 * time.Hour)
	quiet(t, n.released, "release")
	quiet(t, n.unl, "unlink")
	if tg := m.Status().Target; tg == nil || tg.ID != "91" {
		t.Fatalf("tune %v", tg)
	}
}

// to that static and tunes it; with two it is refused as before.
func TestKeyUpGoesToOnlyStatic(t *testing.T) {
	one := map[string]string{KeyStatics: FormatStatics([]Static{{Slot: 2, TG: 3100}})}
	t.Run("DMR+ RF", func(t *testing.T) {
		m, n, _ := startArbWith(t, mode.DMR, mode.Target{}, arbSetup{values: one})
		if err := m.SendHeader(network.CallHeader{SrcID: 1234567, Slot: 2}); err != nil {
			t.Fatal(err)
		}
		if tu := recvT(t, n.tunes, "retune"); tu.TG != 3100 {
			t.Errorf("tune %+v", tu)
		}
		if h := recvT(t, n.starts, "StartTX"); h.TG != 3100 {
			t.Errorf("StartTX %+v", h)
		}
	})
	t.Run("DMR+ two statics", func(t *testing.T) {
		two := map[string]string{KeyStatics: FormatStatics([]Static{{Slot: 2, TG: 3100}, {Slot: 1, TG: 91}})}
		m, n, _ := startArbWith(t, mode.DMR, mode.Target{}, arbSetup{values: two})
		if ht := m.HangTarget(0); ht != nil {
			t.Errorf("HangTarget %+v", ht)
		}
		if m.TxLinked() {
			t.Error("TxLinked with two statics and nothing tuned")
		}
		m.Send(audio.Frame{})
		if note := m.Status().Note; note != NoTuneNote {
			t.Errorf("note %q", note)
		}
		quiet(t, n.tunes, "tune")
	})
	t.Run("call hang first", func(t *testing.T) {
		m, n, _ := startArbWith(t, mode.DMR, mode.Target{}, arbSetup{values: one})
		n.setHang(91, 2, 7*time.Second)
		if ht := m.HangTarget(0); ht == nil || ht.ID != "91" {
			t.Errorf("HangTarget %+v", ht)
		}
		if !m.TxLinked() {
			t.Error("not TxLinked during the call hang")
		}
	})
	t.Run("TGIF", func(t *testing.T) {
		m, n, _ := startArb(t, mode.TGIF, mode.Target{})
		if ht := m.HangTarget(0); ht != nil {
			t.Fatalf("statics unknown: %+v", ht)
		}
		m.TGIFStatics([]tgifapi.Membership{{Slot: 2, Talkgroup: 31665}})
		if ht := m.HangTarget(0); ht == nil || ht.ID != "31665" {
			t.Fatalf("HangTarget %+v", ht)
		}
		m.Send(audio.Frame{})
		if tu := recvT(t, n.tunes, "tune the static"); tu.TG != 31665 || tu.Private {
			t.Errorf("tune %+v", tu)
		}
		waitFor(t, "tuned", func() bool { return targetID(m) == "31665" })
	})
	t.Run("per slot", func(t *testing.T) {
		both := map[string]string{KeyStatics: FormatStatics([]Static{{Slot: 1, TG: 91}, {Slot: 2, TG: 3100}})}
		m, _, _ := startArbWith(t, mode.DMR, mode.Target{}, arbSetup{values: both,
			env: func(e *mode.Env) { e.RFBothSlots = true }})
		if ht := m.HangTarget(1); ht == nil || ht.ID != "91" || ht.Slot != 1 {
			t.Errorf("TS1: %+v", ht)
		}
		if ht := m.HangTarget(2); ht == nil || ht.ID != "3100" || ht.Slot != 2 {
			t.Errorf("TS2: %+v", ht)
		}
		if ht := m.HangTarget(0); ht != nil {
			t.Errorf("no slot, two statics: %+v", ht)
		}
	})
}

// BrandMeister over Rewind does not arbitrate: its tune never lapses.
func TestRewindTuneDoesNotLapse(t *testing.T) {
	m, n, clk := startArb(t, mode.BM, mode.Target{ID: "3100"})
	if m.arbitrates() || m.StartsOpen() {
		t.Fatal("BrandMeister over Rewind arbitrates")
	}
	clk.add(time.Hour)
	quiet(t, n.released, "release")
	if m.Status().Target == nil {
		t.Fatal("tune ended")
	}
}

// Audio with nothing tuned: during the call hang it tunes the talkgroup
// heard last; without one it is told to tune a talkgroup.
func TestUntunedKeyUp(t *testing.T) {
	m, n, _ := startArb(t, mode.TGIF, mode.Target{})
	m.Send(audio.Frame{})
	if note := m.Status().Note; note != NoTuneNote {
		t.Errorf("note %q", note)
	}
	quiet(t, n.tunes, "tune")
	m.EndTx()

	n.setHang(3100, 2, 7*time.Second)
	st := m.Status()
	if st.Detail != "TG 3100 · hang 7 s" {
		t.Errorf("detail %q", st.Detail)
	}
	// The status carries the hang for the tile's countdown.
	if h := st.Hang; h == nil || h.TG != 3100 || h.Slot != 2 || h.Until.Sub(m.Now()) != 7*time.Second {
		t.Errorf("hang %+v", h)
	}
	// A call playing hides the hang: it starts again when the call ends.
	if h := m.hangInfo(mode.Status{State: mode.StateReady, Talker: &mode.Talker{Callsign: "N1CALL"}}, 0); h != nil {
		t.Errorf("hang during a call: %+v", h)
	}
	m.Send(audio.Frame{})
	if tu := recvT(t, n.tunes, "tune to the hang"); tu.TG != 3100 || tu.Private {
		t.Errorf("tune %+v", tu)
	}
	waitFor(t, "tuned", func() bool { return targetID(m) == "3100" })
	if h := m.Status().Hang; h != nil {
		t.Errorf("hang while tuned: %+v", h)
	}
	m.Send(audio.Frame{})
	if h := recvT(t, n.starts, "StartTX"); h.TG != 3100 {
		t.Errorf("StartTX %+v", h)
	}
}

// HangTarget names the call hang's talkgroup while nothing is tuned (the
// browser's push-to-talk asks it), and nil without a hang; the browser's
// audio then tunes it as a radio keyup does.
func TestHangTarget(t *testing.T) {
	m, n, _ := startArb(t, mode.TGIF, mode.Target{})
	if ht := m.HangTarget(0); ht != nil {
		t.Fatalf("no hang: %+v", ht)
	}
	n.setHang(3100, 2, 7*time.Second)
	if ht := m.HangTarget(0); ht == nil || ht.ID != "3100" {
		t.Fatalf("hang: %+v", ht)
	}
	m.SendSlot(0, audio.Frame{})
	if tu := recvT(t, n.tunes, "tune to the hang"); tu.TG != 3100 || tu.Private {
		t.Errorf("tune %+v", tu)
	}
	waitFor(t, "tuned", func() bool { return targetID(m) == "3100" })
	if !m.TxLinked() {
		t.Error("not TxLinked with a talkgroup tuned")
	}
	m.mu.Lock()
	m.pending = true
	m.mu.Unlock()
	if m.TxLinked() {
		t.Error("TxLinked while the login is pending")
	}
}

// An RF call without a talkgroup during the call hang tunes it and goes to
// it.
func TestRFKeyUpDuringHang(t *testing.T) {
	m, n, _ := startArb(t, mode.DMR, mode.Target{})
	n.setHang(3100, 2, 7*time.Second)
	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, Slot: 2}); err != nil {
		t.Fatal(err)
	}
	if tu := recvT(t, n.tunes, "retune"); tu.TG != 3100 {
		t.Errorf("tune %+v", tu)
	}
	if h := recvT(t, n.starts, "StartTX"); h.TG != 3100 {
		t.Errorf("StartTX %+v", h)
	}
}

// Tuning the talkgroup that is playing (a static's favorite) keeps its call:
// a cut call is never picked up again, so it went silent until the next
// one. Tuning another talkgroup still cuts it.
func TestTuneKeepsCallOnItsTalkgroup(t *testing.T) {
	m, n, sink := startFrames(t, mode.DMR, mode.Target{ID: "3100"}, network.CodecAMBE)
	m.SetFrames(true)
	sink.Header(network.CallHeader{Call: 50, SrcID: 2345678, TG: 91, Slot: 2})
	if ev := recvT(t, m.RecvFrames(), "header"); ev.Kind != mode.FrameHeader {
		t.Fatalf("event %+v", ev)
	}
	if err := m.Connect(context.Background(), mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	recvT(t, n.tunes, "tune 91")
	if !m.Talking() {
		t.Fatal("call on TG 91 cut by the tune to TG 91")
	}
	sink.Voice(network.VoiceFrame{Call: 50, Data: ambeFrame(1)})
	if ev := recvT(t, m.RecvFrames(), "voice"); ev.Kind != mode.FrameVoice {
		t.Fatalf("after the tune: event %+v", ev)
	}
	if err := m.Connect(context.Background(), mode.Target{ID: "93"}); err != nil {
		t.Fatal(err)
	}
	recvT(t, n.tunes, "tune 93")
	if ev := recvT(t, m.RecvFrames(), "end"); ev.Kind != mode.FrameEnd {
		t.Fatalf("event %+v", ev)
	}
	if m.Talking() {
		t.Error("call on TG 91 not cut by the tune to TG 93")
	}
}

// CallAired passes the end of a call on the radio to the network under the
// network's call id, and asks for the status again.
func TestCallAired(t *testing.T) {
	m, n, clk := startArb(t, mode.TGIF, mode.Target{})
	n.sink.Header(network.CallHeader{Call: 77, SrcID: 1234567, TG: 91, Slot: 2})
	var id uint64
	waitFor(t, "call", func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		for _, r := range m.rx {
			if r.on {
				id = r.id
			}
		}
		return id != 0
	})
	for len(m.Events()) > 0 {
		<-m.Events()
	}
	m.CallAired(id+100, clk.Now()) // not a call of the mode
	at := clk.Now().Add(3 * time.Second)
	m.CallAired(id, at)
	n.mu.Lock()
	got := append([]airedCall(nil), n.aired...)
	n.mu.Unlock()
	if len(got) != 1 || got[0].call != 77 || !got[0].at.Equal(at) {
		t.Fatalf("HangAired %+v, want call 77 at %s", got, at)
	}
	for {
		select {
		case ev := <-m.Events():
			if ev.Kind == mode.EventState {
				return
			}
		case <-time.After(time.Second):
			t.Fatal("no state event for the status to be read again")
		}
	}
}

// The talkgroup heard last is named while nothing is tuned, and its hang is
// offered once for each call.
func TestLastHeardOffer(t *testing.T) {
	m, n, clk := startArb(t, mode.TGIF, mode.Target{})
	if m.LastHeard() != nil {
		t.Fatal("a talkgroup before any call")
	}
	n.heard(2, 3100)
	last := m.LastHeard()
	if last == nil || last.ID != "3100" {
		t.Fatalf("last heard %+v", last)
	}
	m.OfferHang(mode.Target{ID: "91"})
	if tg, _, _ := n.HangTG(2); tg != 0 {
		t.Fatal("offered a talkgroup that was not the last")
	}
	m.OfferHang(*last)
	if tg, slot, _ := n.HangTG(2); tg != 3100 || slot != 2 {
		t.Fatalf("hang TG %d slot %d", tg, slot)
	}
	if m.LastHeard() != nil {
		t.Fatal("offered twice for one call")
	}
	n.heard(2, 91)
	if l := m.LastHeard(); l == nil || l.ID != "91" {
		t.Fatalf("last heard %+v", l)
	}
	clk.add(mode.LastHeardFor)
	if m.LastHeard() != nil {
		t.Fatal("remembered for too long")
	}
	m.SetMuted(true)
	n.heard(2, 3100)
	if m.LastHeard() != nil {
		t.Fatal("a call nobody heard is remembered")
	}
	m.SetMuted(false)
	n.heard(2, 3100)
	if err := m.Connect(context.Background(), mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	if m.LastHeard() != nil {
		t.Fatal("a last talkgroup while one is tuned")
	}
}
