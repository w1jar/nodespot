package node

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/dv/vocoder/fake"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// dvNet is an in-process DMR master: it logs in at once and records what
// the node sends it (nothing leaves the machine).
type dvNet struct {
	mu     sync.Mutex
	tunes  []ctl.Target
	starts []network.CallHeader
	voice  []network.VoiceFrame
	ends   []uint64
}

func (n *dvNet) Mode() string          { return "FAKE" }
func (n *dvNet) Codec() network.Codec  { return network.CodecAMBE }
func (n *dvNet) Status() ctl.NetStatus { return ctl.NetStatus{} }
func (n *dvNet) Run(ctx context.Context, s network.Sink) error {
	s.Login(ctl.LoginOK, "")
	<-ctx.Done()
	return nil
}
func (n *dvNet) Tune(_ context.Context, t ctl.Target) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.tunes = append(n.tunes, t)
	return nil
}
func (n *dvNet) Unlink(context.Context) error { return nil }
func (n *dvNet) StartTX(h network.CallHeader) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.starts = append(n.starts, h)
	return nil
}
func (n *dvNet) WriteVoice(f network.VoiceFrame) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.voice = append(n.voice, f)
	return nil
}
func (n *dvNet) EndTX(c uint64) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.ends = append(n.ends, c)
	return nil
}

// sent is what the master got: the headers, the voice frames and the ends.
func (n *dvNet) sent() ([]network.CallHeader, []network.VoiceFrame, []uint64) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]network.CallHeader(nil), n.starts...), append([]network.VoiceFrame(nil), n.voice...), append([]uint64(nil), n.ends...)
}

func (n *dvNet) tunedTo(tg uint32) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return len(n.tunes) > 0 && n.tunes[len(n.tunes)-1].TG == tg
}

// dvWebRig is an analog node whose DMR mode is the real dv.Mode, on dvNet,
// with the real software vocoder client talking to an in-process stand-in
// for md380-emu, linked to TG 91.
func dvWebRig(t *testing.T) (*rig, *dvNet, *fake.Server, *dv.Mode) {
	t.Helper()
	srv, err := fake.New("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	// a timeout a prompt reply meets even on a loaded runner
	voc := vocoder.NewMD380(srv.Addr(), 50*time.Millisecond)
	t.Cleanup(func() { voc.Close() })
	cfg := quietConfig()
	cfg.Modes[mode.DMR] = mode.Settings{Values: map[string]string{dv.KeyDMRID: "1234567", dv.KeyAddress: "192.0.2.4"}}
	net := &dvNet{}
	var mu sync.Mutex
	var dm *dv.Mode
	g := &rig{t: t, r: radio.NewFake(), now: t0}
	e, err := New(cfg, Options{Radio: g.r, Now: g.clock,
		Build: func(n string, env mode.Env, s mode.Settings) (mode.Mode, error) {
			m, err := dv.New(n, env, s, dv.Options{
				NewNetwork: func(ctl.NetConfig, ctl.Identity) (network.Network, error) { return net, nil },
				AMBE:       voc, TxTimeout: time.Hour, RxSilence: time.Hour,
			})
			mu.Lock()
			dm = m
			mu.Unlock()
			return m, err
		}})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	g.e = e
	if err := e.Select(context.Background(), mode.DMR, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	waitDV(t, "linked to TG 91", func() bool { return net.tunedTo(91) })
	mu.Lock()
	defer mu.Unlock()
	return g, net, srv, dm
}

func waitDV(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// talkUntil sends frames from o, which transmits, a step each, until done
// or the deadline, with a little real time for the mode's encoder between
// steps. It returns the browser's last state.
func (g *rig) talkUntil(t *testing.T, o *WebOwner, what string, done func(WebState) bool) WebState {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	st := WebState{PTT: WebTX}
	for time.Now().Before(deadline) {
		g.e.WebFrame(o, 0, frame(1234))
		g.step(1)
		if s := lastWeb(o); s.PTT != "" {
			st = s
		}
		if done(st) {
			return st
		}
		time.Sleep(3 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s (last %+v)", what, st)
	return st
}

// The browser keyed up on TG 91 and its first frames wait in the prebuffer
// when the mode is retuned to TG 3100: none of them goes to TG 3100, and the
// transmission ends (mode).
func TestWebTxRetunedBeforeTheAudioGoes(t *testing.T) {
	g, net, _, _ := dvWebRig(t)
	o := NewWebOwner()
	if st := g.e.WebKey(o, 0); st.PTT != WebTX {
		t.Fatalf("key: %+v", st)
	}
	for range webPrebuf {
		g.e.WebFrame(o, 0, frame(1234))
	}
	if err := g.e.Select(context.Background(), mode.DMR, &mode.Target{ID: "3100"}); err != nil {
		t.Fatal(err)
	}
	waitDV(t, "retuned to TG 3100", func() bool { return net.tunedTo(3100) })
	g.step(webPrebuf + 2)
	time.Sleep(100 * time.Millisecond)
	starts, voice, _ := net.sent()
	if len(starts) != 0 || len(voice) != 0 {
		t.Fatalf("sent after the retune: headers %+v, %d frames", starts, len(voice))
	}
	wantWeb(t, lastWeb(o), WebEnded, WebWhyMode)
	// A key-up on the new talkgroup goes there.
	if st := g.e.WebKey(o, 0); st.PTT != WebTX {
		t.Fatalf("key on TG 3100: %+v", st)
	}
	g.talkUntil(t, o, "the call on TG 3100", func(WebState) bool { s, _, _ := net.sent(); return len(s) > 0 })
	if s, _, _ := net.sent(); s[0].TG != 3100 {
		t.Fatalf("header %+v", s[0])
	}
	g.e.WebUnkey(o)
}

// Retuned in the middle of the transmission: the rest of the browser's
// audio is dropped with the transmission, and the call on TG 91 ends.
func TestWebTxRetunedInTheCall(t *testing.T) {
	g, net, _, _ := dvWebRig(t)
	o := NewWebOwner()
	g.e.WebKey(o, 0)
	g.talkUntil(t, o, "the call on TG 91", func(WebState) bool { _, v, _ := net.sent(); return len(v) >= 3 })
	for range webPrebuf + 2 {
		g.e.WebFrame(o, 0, frame(1234))
	}
	if err := g.e.Select(context.Background(), mode.DMR, &mode.Target{ID: "3100"}); err != nil {
		t.Fatal(err)
	}
	waitDV(t, "retuned to TG 3100", func() bool { return net.tunedTo(3100) })
	g.step(1)
	wantWeb(t, lastWeb(o), WebEnded, WebWhyMode)
	waitDV(t, "the end of the call", func() bool { _, _, e := net.sent(); return len(e) == 1 })
	starts, _, ends := net.sent()
	if len(starts) != 1 || starts[0].TG != 91 || ends[0] != starts[0].Call {
		t.Fatalf("headers %+v, ends %v", starts, ends)
	}
}

// A vocoder that never answers: the browser's transmission sends no header
// and no silence, ends (vocoder) once the vocoder is down, and a key-up is
// refused until it answers again, which it is found to do without one.
func TestWebTxVocoderNeverAnswers(t *testing.T) {
	g, net, srv, dm := dvWebRig(t)
	srv.SetDrop(func(uint64) bool { return true })
	o := NewWebOwner()
	if st := g.e.WebKey(o, 0); st.PTT != WebTX {
		t.Fatalf("key: %+v", st)
	}
	st := g.talkUntil(t, o, "the end", func(s WebState) bool { return s.PTT != WebTX })
	wantWeb(t, st, WebEnded, WebWhyVocoder)
	time.Sleep(100 * time.Millisecond)
	starts, voice, ends := net.sent()
	if len(starts) != 0 || len(voice) != 0 || len(ends) != 0 {
		t.Fatalf("with no frame coded: headers %+v, %d frames, ends %v", starts, len(voice), ends)
	}
	wantWeb(t, g.e.WebKey(o, 0), WebDenied, WebWhyVocoder)
	srv.SetDrop(nil)
	waitDV(t, "the vocoder back", func() bool { return !dm.VocoderDown() })
	if st := g.e.WebKey(o, 0); st.PTT != WebTX {
		t.Fatalf("key with the vocoder back: %+v", st)
	}
	g.talkUntil(t, o, "a coded call", func(WebState) bool { _, v, _ := net.sent(); return len(v) > 0 })
	if s, v, _ := net.sent(); len(s) != 1 || v[0].Data[0] != 0xA5 {
		t.Fatalf("headers %+v, first frame % x", s, v[0].Data)
	}
	g.e.WebUnkey(o)
}

// A vocoder that stops answering in the call: the call ends at the network
// once it is down, and the browser is told (vocoder).
func TestWebTxVocoderStopsInTheCall(t *testing.T) {
	g, net, srv, _ := dvWebRig(t)
	o := NewWebOwner()
	g.e.WebKey(o, 0)
	g.talkUntil(t, o, "the call", func(WebState) bool { _, v, _ := net.sent(); return len(v) >= 8 })
	srv.SetDrop(func(uint64) bool { return true })
	st := g.talkUntil(t, o, "the end", func(s WebState) bool { return s.PTT != WebTX })
	wantWeb(t, st, WebEnded, WebWhyVocoder)
	waitDV(t, "the end of the call", func() bool { _, _, e := net.sent(); return len(e) > 0 })
	starts, voice, ends := net.sent()
	if len(starts) != 1 || len(ends) != 1 || ends[0] != starts[0].Call {
		t.Fatalf("headers %+v, ends %v", starts, ends)
	}
	silent := 0
	for _, v := range voice {
		if [vocoder.AMBEBytes]byte(v.Data) == vocoder.SilenceAMBE {
			silent++
		}
	}
	if silent >= vocoder.DownAfter {
		t.Fatalf("%d silent frames before the end", silent)
	}
}

// destDV is webDV that, like dv.Mode, sends a slot's audio only while the
// slot is on the target the transmission keyed up on (webDestSender).
type destDV struct {
	*webDV
	dests []mode.Target // the target of each frame sent
}

func (d *destDV) SendSlotTo(slot int, dest mode.Target, f audio.Frame) bool {
	d.wmu.Lock()
	cur, ok := d.slots[slot]
	d.wmu.Unlock()
	if !ok || cur.ID != dest.ID || cur.Private != dest.Private || dest.Slot != slot {
		return false
	}
	d.wmu.Lock()
	d.dests = append(d.dests, dest)
	d.wmu.Unlock()
	d.SendSlot(slot, f)
	return true
}

// On a duplex hat, the browser keyed up on TS2's TG 91 sends there, with
// TS2's target; a retune of TS2 to TG 3100 while its first frames wait in the
// prebuffer ends the transmission (mode), and none of them is sent.
func TestWebTxPerSlotRetuned(t *testing.T) {
	h := newHatRigDest(t, false, true)
	if err := h.e.Select(context.Background(), mode.BM, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	d := h.dv(mode.BM)
	d.wmu.Lock()
	d.slots[1], d.slots[2] = mode.Target{ID: "3100"}, mode.Target{ID: "91"}
	d.wmu.Unlock()
	d.per.Store(true)
	o := NewWebOwner()
	if st := h.e.WebKey(o, 2); st.PTT != WebTX {
		t.Fatalf("key on TS2: %+v", st)
	}
	h.talk(o, 2, 10)
	dd := h.e.instanceNamed(mode.BM).m.(*destDV)
	dd.wmu.Lock()
	dests := append([]mode.Target(nil), dd.dests...)
	dd.wmu.Unlock()
	if len(dests) == 0 || dests[0].ID != "91" || dests[0].Slot != 2 {
		t.Fatalf("sent to %+v, want TG 91 on TS2", dests)
	}
	h.e.WebUnkey(o)
	sends, _ := d.sent()

	if st := h.e.WebKey(o, 2); st.PTT != WebTX {
		t.Fatalf("key on TS2 again: %+v", st)
	}
	for range webPrebuf {
		h.e.WebFrame(o, 2, frame(1234))
	}
	d.wmu.Lock()
	d.slots[2] = mode.Target{ID: "3100"}
	d.wmu.Unlock()
	h.step(webPrebuf + 2)
	wantWeb(t, lastWeb(o), WebEnded, WebWhyMode)
	if now, _ := d.sent(); len(now) != len(sends) {
		t.Fatalf("%d frames sent after the retune", len(now)-len(sends))
	}
}
