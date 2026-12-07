package node

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/prompts"
	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// annTestAMBE and annTestLog replace the vocoder and the logger announceEngine
// uses; a test sets them before it and clears them after.
var (
	annTestAMBE vocoder.AMBE
	annTestLog  *slog.Logger
)

// timeoutAMBE answers like the MD380 client on a timeout.
type timeoutAMBE struct{ numberAMBE }

func (timeoutAMBE) Encode(context.Context, *[vocoder.PCMSamples]int16) ([vocoder.AMBEBytes]byte, error) {
	return vocoder.SilenceAMBE, nil
}

// annRF is a switchRF that can also announce, as rf.Endpoint does.
type annRF struct {
	switchRF
	amu  sync.Mutex
	anns []rf.Announcement
	busy int // Announce reports busy this many times; -1 always
	hits int // Announce calls, busy or not
}

func (r *annRF) Announce(_ context.Context, a rf.Announcement) error {
	r.amu.Lock()
	defer r.amu.Unlock()
	r.hits++
	if r.busy != 0 {
		if r.busy > 0 {
			r.busy--
		}
		return rf.ErrNoticeBusy
	}
	r.anns = append(r.anns, a)
	return nil
}

func (r *annRF) played() []rf.Announcement {
	r.amu.Lock()
	defer r.amu.Unlock()
	return append([]rf.Announcement(nil), r.anns...)
}

// announceEngine is a DMR hat engine with the announcement on (unless set
// says otherwise) and a vocoder whose frames carry the first sample.
func announceEngine(t *testing.T, set func(*Config)) (*Engine, *annRF) {
	t.Helper()
	annAMBE, annLog := vocoder.AMBE(numberAMBE{}), (*slog.Logger)(nil)
	if annTestAMBE != nil {
		annAMBE = annTestAMBE
	}
	if annTestLog != nil {
		annLog = annTestLog
	}
	cfg := quietConfig()
	cfg.DialPlan = mode.DialPlan{}
	cfg.Station.DMRID = 1234567
	cfg.Modes[mode.TGIF] = mode.Settings{Values: map[string]string{"dmr_id": "1234567"}}
	if set != nil {
		set(cfg)
	}
	mc := &MMDVMConfig{RXFreqHz: 441000000}
	cfg.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: mc}
	iface, _ := radio.Resolve(radio.PresetMMDVM, radio.Overrides{}, false)
	rfl := &annRF{}
	rfl.slots = []int{1, 2}
	e, err := New(cfg, Options{Radio: radio.NewFake(), RadioInfo: radio.Info{Interface: iface},
		Modem: &testModem{st: radio.ModemStatus{Open: true}}, ModemConfig: mc.ResolvedFor(cfg.Station), RF: rfl, Now: time.Now,
		AMBE: annAMBE, Log: annLog,
		Build: func(n string, env mode.Env, _ mode.Settings) (mode.Mode, error) {
			if n == "nosuchmode" {
				return nil, errors.New("no such mode")
			}
			f := modetest.New(n)
			if n == mode.BM || n == mode.TGIF || n == mode.YSF || n == mode.NXDN {
				return &frameFake{Fake: f, ch: make(chan mode.FrameEvent, 4)}, nil
			}
			return f, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	return e, rfl
}

// counter records what the hook sees.
type counter struct {
	mu   sync.Mutex
	got  []string
	repl []*radioReply
}

func (c *counter) hook(e *Engine) {
	e.annHook = func(name string, r *radioReply) {
		c.mu.Lock()
		c.got = append(c.got, name)
		c.repl = append(c.repl, r)
		c.mu.Unlock()
	}
}

func (c *counter) names() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.got...)
}

func sameNames(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// A schedule switch (SelectAnnounced) announces once, a web app or API switch
// (Select) never does, and a switch from the radio is unchanged.
func TestAnnounceOncePerSwitch(t *testing.T) {
	e, rfl := announceEngine(t, nil)
	var c counter
	c.hook(e)
	ctx := context.Background()

	// A web app or API switch: no announcement.
	if err := e.Select(ctx, mode.BM, nil); err != nil {
		t.Fatal(err)
	}
	if err := e.Select(ctx, mode.EchoTest, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	if got := c.names(); len(got) != 0 {
		t.Fatalf("web switch announced: %v", got)
	}
	// A schedule switch announces once.
	if err := e.SelectAnnounced(ctx, mode.BM, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	if got := c.names(); !sameNames(got, []string{mode.BM}) {
		t.Fatalf("schedule switch: %v", got)
	}
	// The mode did not change: a retune, a reconnect or the same schedule again.
	if err := e.SelectAnnounced(ctx, mode.BM, &mode.Target{ID: "92"}); err != nil {
		t.Fatal(err)
	}
	if err := e.SelectAnnounced(ctx, mode.BM, nil); err != nil {
		t.Fatal(err)
	}
	if got := c.names(); len(got) != 1 {
		t.Fatalf("unchanged mode announced: %v", got)
	}
	if err := e.SelectAnnounced(ctx, mode.TGIF, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	if got := c.names(); !sameNames(got, []string{mode.BM, mode.TGIF}) {
		t.Fatalf("second schedule switch: %v", got)
	}
	// From the radio: the announcement is the answer, no silent notice.
	if !rfl.call(network.CallHeader{Private: true, SrcID: 1234567, TG: 9004, Slot: 2}) {
		t.Fatal("call not swallowed")
	}
	waitFor(t, func() bool { return len(c.names()) == 3 })
	if got := c.names(); got[2] != mode.YSF {
		t.Errorf("radio switch: %v", got)
	}
	if r := c.repl[2]; r == nil || *r != (radioReply{slot: 2, code: 9004, id: 1234567}) {
		t.Errorf("radio reply %+v", r)
	}
	time.Sleep(50 * time.Millisecond)
	if n := rfl.got(); len(n) != 0 {
		t.Errorf("silent notices %v", n)
	}
	// Already active: only the silent confirmation.
	if !rfl.call(network.CallHeader{Private: true, SrcID: 1234567, TG: 9004, Slot: 2}) {
		t.Fatal("call not swallowed")
	}
	waitFor(t, func() bool { return len(rfl.got()) == 1 })
	if got := c.names(); len(got) != 3 {
		t.Errorf("already active announced: %v", got)
	}
}

func TestAnnounceOffAndFailedSwitch(t *testing.T) {
	e, rfl := announceEngine(t, func(c *Config) { c.DialPlan = mode.DialPlan{Announce: off()} })
	var c counter
	c.hook(e)
	if err := e.SelectAnnounced(context.Background(), mode.BM, nil); err != nil {
		t.Fatal(err)
	}
	if !rfl.call(network.CallHeader{Private: true, SrcID: 1234567, TG: 9004, Slot: 2}) {
		t.Fatal("call not swallowed")
	}
	waitFor(t, func() bool { return len(rfl.got()) == 1 }) // the silent notice
	if got := c.names(); len(got) != 0 {
		t.Errorf("announced with the setting off: %v", got)
	}

	// On again, but the switch fails: nothing changes, nothing is said.
	e2, _ := announceEngine(t, nil)
	var c2 counter
	c2.hook(e2)
	if err := e2.SelectAnnounced(context.Background(), "nosuchmode", nil); err == nil {
		t.Fatal("select of an unknown mode succeeded")
	}
	if got := c2.names(); len(got) != 0 {
		t.Errorf("failed switch announced: %v", got)
	}
	// Switching to idle says nothing either.
	if err := e2.SelectAnnounced(context.Background(), mode.BM, nil); err != nil {
		t.Fatal(err)
	}
	if err := e2.SelectAnnounced(context.Background(), "", nil); err != nil {
		t.Fatal(err)
	}
	if got := c2.names(); !sameNames(got, []string{mode.BM}) {
		t.Errorf("idle announced: %v", got)
	}
}

// On a DMR hat the clip goes through the vocoder as a call: a group call to
// the mode's talkgroup for a UI or schedule switch, a private call from the
// code to the caller for a radio switch.
func TestAnnounceOnTheHat(t *testing.T) {
	e, rfl := announceEngine(t, nil)
	n := len(prompts.Frames(mode.BM))
	if err := e.SelectAnnounced(context.Background(), mode.BM, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return len(rfl.played()) == 1 })
	a := rfl.played()[0]
	if a.Private || a.Dst != 91 || a.Src != 1234567 || a.Slot != 2 || len(a.Frames) != n+announceLeadIn {
		t.Errorf("UI announcement %+v (%d frames)", a, len(a.Frames))
	}
	for i := 0; i < announceLeadIn && i < len(a.Frames); i++ {
		if [vocoder.AMBEBytes]byte(a.Frames[i]) != vocoder.SilenceAMBE {
			t.Errorf("frame %d is not the lead-in silence", i)
			break
		}
	}
	if int(a.Frames[announceLeadIn+3][0]) != int(prompts.Frames(mode.BM)[3][0]&0xff) {
		t.Error("the frames are not the clip's")
	}

	if !rfl.call(network.CallHeader{Private: true, SrcID: 1234567, TG: 9004, Slot: 1}) {
		t.Fatal("call not swallowed")
	}
	waitFor(t, func() bool { return len(rfl.played()) == 2 })
	b := rfl.played()[1]
	if !b.Private || b.Src != 9004 || b.Dst != 1234567 || b.Slot != 1 || len(b.Frames) != announceLeadIn+len(prompts.Frames(mode.YSF)) {
		t.Errorf("radio announcement %+v", b)
	}
	if got := rfl.got(); len(got) != 0 {
		t.Errorf("silent notices %v", got)
	}
}

// A busy channel: the announcement waits, then gives up without a word, and
// the radio's answer is not retried as a notice.
func TestAnnounceBusyGivesUp(t *testing.T) {
	old := announceWait
	announceWait = 250 * time.Millisecond
	t.Cleanup(func() { announceWait = old })
	e, rfl := announceEngine(t, func(c *Config) { c.Station.Advanced.HangMS = 1 })
	rfl.busy = -1
	start := time.Now()
	if err := e.SelectAnnounced(context.Background(), mode.TGIF, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 200*time.Millisecond {
		t.Errorf("Select waited %v: the announcement must not block it", d)
	}
	waitFor(t, func() bool {
		rfl.amu.Lock()
		defer rfl.amu.Unlock()
		return rfl.hits >= 3
	})
	time.Sleep(announceWait + rf.NoticeGuard + 150*time.Millisecond)
	rfl.amu.Lock()
	hits := rfl.hits
	rfl.amu.Unlock()
	time.Sleep(150 * time.Millisecond)
	rfl.amu.Lock()
	defer rfl.amu.Unlock()
	if rfl.hits != hits || len(rfl.anns) != 0 {
		t.Errorf("kept trying: %d then %d, sent %d", hits, rfl.hits, len(rfl.anns))
	}
}

// A busy slot that frees up in time is used.
func TestAnnounceWaitsForTheSlot(t *testing.T) {
	e, rfl := announceEngine(t, nil)
	rfl.busy = 3
	if err := e.SelectAnnounced(context.Background(), mode.TGIF, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return len(rfl.played()) == 1 })
}

// A sound-chip radio plays the clip to the transmitter, keys PTT and counts
// as use for the station ID. Nothing plays at startup or when the mode is
// the same.
func TestAnnounceSoundChip(t *testing.T) {
	cfg := quietConfig()
	cfg.DialPlan = mode.DialPlan{}
	cfg.Station.Active = &Selection{Mode: mode.AllStar}
	g := newRig(t, cfg)
	g.run(2 * time.Second)
	if n := len(g.r.Played()); n != 0 || len(g.r.PTTLog()) != 0 {
		t.Fatalf("startup played %d frames, PTT %v", n, g.r.PTTLog())
	}
	g.sel(mode.AllStar, nil) // unchanged
	g.run(time.Second)
	if len(g.r.Played()) != 0 {
		t.Fatal("an unchanged mode was announced")
	}
	g.sel(mode.TGIF, nil) // a web app switch says nothing
	g.run(time.Second)
	if len(g.r.Played()) != 0 {
		t.Fatal("a web app switch was announced")
	}
	if err := g.e.SelectAnnounced(context.Background(), mode.BM, nil); err != nil {
		t.Fatal(err)
	}
	want := prompts.Frames(mode.BM)
	g.run(time.Duration(len(want)+10) * audio.FrameDuration)
	played := g.r.Played()
	if len(played) < len(want) {
		t.Fatalf("played %d frames, want at least %d", len(played), len(want))
	}
	if !g.r.PTT() && keyings(g.r.PTTLog()) != 1 {
		t.Errorf("PTT log %v", g.r.PTTLog())
	}
	var peak int16
	for _, f := range played {
		for _, s := range f {
			peak = max(peak, s, -s)
		}
	}
	if peak < 500 {
		t.Errorf("peak %d: the clip is not on the air", peak)
	}
	g.e.mu.Lock()
	owed := g.e.sx.idT.owed
	g.e.mu.Unlock()
	if !owed {
		t.Error("the announcement did not count as use of the transmitter")
	}
	// Once only.
	n := len(g.r.Played())
	g.run(time.Second)
	for _, f := range g.r.Played()[n:] {
		if f != (audio.Frame{}) {
			t.Fatal("the clip played twice")
		}
	}
}

func TestAnnounceSoundChipBusyAndOff(t *testing.T) {
	cfg := quietConfig()
	cfg.DialPlan = mode.DialPlan{}
	g := newRig(t, cfg)
	g.r.SetCarrier(true) // a local station is on the channel
	g.run(500 * time.Millisecond)
	g.sel(mode.BM, nil)
	g.run(announceWait + time.Second)
	g.e.mu.Lock()
	pending := g.e.sx.ann != nil
	g.e.mu.Unlock()
	if pending || keyings(g.r.PTTLog()) != 0 {
		t.Errorf("busy channel: pending %v, PTT %v", pending, g.r.PTTLog())
	}
	g.r.SetCarrier(false)
	g.run(time.Second)
	if keyings(g.r.PTTLog()) != 0 {
		t.Errorf("the skipped clip played later: %v", g.r.PTTLog())
	}

	off := quietConfig() // announcements off
	g2 := newRig(t, off)
	g2.sel(mode.BM, nil)
	g2.run(2 * time.Second)
	if keyings(g2.r.PTTLog()) != 0 {
		t.Errorf("setting off: PTT %v", g2.r.PTTLog())
	}
}

// The announcement is logged once it is sent, with the numbers that help find
// out why a radio did not decode it.
func TestAnnounceSentLog(t *testing.T) {
	var buf logBuf
	annTestLog = slog.New(slog.NewTextHandler(&buf, nil))
	t.Cleanup(func() { annTestLog = nil })
	e, rfl := announceEngine(t, nil)
	if err := e.SelectAnnounced(context.Background(), mode.BM, &mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return len(rfl.played()) == 1 })
	waitFor(t, func() bool { return strings.Contains(buf.String(), "announce: sent") })
	out := buf.String()
	for _, w := range []string{"announce: sent " + mode.BM, "slot=2", "src=1234567", "dst=91", "private=false",
		"frames=" + strconv.Itoa(announceLeadIn+len(prompts.Frames(mode.BM))), "silent_frames=0", "write_errors=0"} {
		if !strings.Contains(out, w) {
			t.Errorf("log lacks %q:\n%s", w, out)
		}
	}
}

// A vocoder that times out (SilenceAMBE, no error) is a failure: nothing is
// sent, and a switch from a radio falls back to the silent notice.
func TestAnnounceVocoderTimeoutFallsBack(t *testing.T) {
	var buf logBuf
	annTestLog = slog.New(slog.NewTextHandler(&buf, nil))
	annTestAMBE = timeoutAMBE{}
	t.Cleanup(func() { annTestLog, annTestAMBE = nil, nil })
	e, rfl := announceEngine(t, nil)
	if !rfl.call(network.CallHeader{Private: true, SrcID: 1234567, TG: 9004, Slot: 1}) {
		t.Fatal("call not swallowed")
	}
	waitFor(t, func() bool { return len(rfl.got()) == 1 })
	if len(rfl.played()) != 0 {
		t.Errorf("sent %v", rfl.played())
	}
	if !strings.Contains(buf.String(), "the software AMBE vocoder did not answer in time") {
		t.Errorf("log:\n%s", buf.String())
	}
	_ = e
}

// The control op: "announce" true (a schedule's switch) announces, a missing
// field (the web app, an older client) does not.
func TestAnnounceControlOp(t *testing.T) {
	e, _ := announceEngine(t, nil)
	var c counter
	c.hook(e)
	s := NewServer(e, ServerOptions{})
	if r := do(t, s, OpSelect, map[string]any{"mode": mode.BM}); !r.OK {
		t.Fatal(r.Error)
	}
	if got := c.names(); len(got) != 0 {
		t.Fatalf("select without announce: %v", got)
	}
	if r := do(t, s, OpSelect, map[string]any{"mode": mode.TGIF, "announce": true}); !r.OK {
		t.Fatal(r.Error)
	}
	if got := c.names(); !sameNames(got, []string{mode.TGIF}) {
		t.Fatalf("select with announce: %v", got)
	}
}
