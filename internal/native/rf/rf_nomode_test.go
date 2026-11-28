package rf

import (
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
)

// talkLog collects the talk events of RF calls heard with no mode.
type talkLog struct {
	mu sync.Mutex
	ev []mode.Event
}

func (l *talkLog) add(ev mode.Event) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ev = append(l.ev, ev)
}

func (l *talkLog) kinds() []mode.EventKind {
	l.mu.Lock()
	defer l.mu.Unlock()
	var k []mode.EventKind
	for _, e := range l.ev {
		k = append(k, e.Kind)
	}
	return k
}

func (l *talkLog) first() mode.Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.ev[0]
}

// noModeHarness is slot 2 with no mode linked.
func noModeHarness(t *testing.T, cfg Config, blocked string) (*harness, *talkLog, *lockedBuf) {
	t.Helper()
	logs := &lockedBuf{}
	cfg.Logger = slog.New(slog.NewTextHandler(logs, nil))
	h := start(t, 2, cfg)
	if err := h.e.Link(2, nil); err != nil {
		t.Fatal(err)
	}
	if on := recv(t, h.m[1].frames, "SetFrames"); on {
		t.Fatal("SetFrames(true) on unlink")
	}
	tl := &talkLog{}
	h.e.SetTalkHandler(tl.add)
	h.e.SetUnlinked(blocked, "select BrandMeister, TGIF or another DMR network")
	return h, tl, logs
}

// An RF call with no mode selected shows a talker (Via rf, NoMode), logs
// that it is not passed on, sends nothing, and ends on the terminator.
func TestRFNoModeShowsTalker(t *testing.T) {
	h, tl, logs := noModeHarness(t, Config{}, "")
	h.rfHeader(10, 2, src)
	h.rfVoice(10, 0)
	h.sync()
	if k := tl.kinds(); len(k) != 1 || k[0] != mode.EventTalkStart {
		t.Fatalf("events %v", k)
	}
	ev := tl.first()
	tk := ev.Talker
	if ev.Mode != mode.RFOnly || tk == nil || tk.Via != "rf" || !tk.NoMode || tk.ID != src || tk.Target != "91" || tk.Slot != 2 {
		t.Errorf("event %+v talker %+v", ev, tk)
	}
	want := "rf: RF call not passed on: no mode is selected (select BrandMeister, TGIF or another DMR network)"
	if !strings.Contains(logs.String(), strings.TrimPrefix(want, "rf: ")) {
		t.Errorf("log %q does not say %q", logs.String(), want)
	}
	if s := h.status(2); s.State != StateRF || s.SrcID != src || s.NoMode != 1 {
		t.Errorf("status %+v", s)
	}
	h.sink.End(10)
	h.sync()
	if k := tl.kinds(); len(k) != 2 || k[1] != mode.EventTalkEnd {
		t.Errorf("events %v", k)
	}
	if s := h.status(2); s.State != StateHang {
		t.Errorf("status %+v", s)
	}
	none(t, h.r.starts, "StartTX")
	none(t, h.r.writes, "WriteVoice")
	none(t, h.m[1].hdrs, "SendHeader to the old mode")
	none(t, h.m[1].voice, "SendFrame to the old mode")
}

// Without a terminator the call ends on the frame timeout, once.
func TestRFNoModeFrameTimeout(t *testing.T) {
	h, tl, _ := noModeHarness(t, Config{}, "")
	h.rfHeader(10, 2, src)
	h.sync()
	h.clk.add(DefaultFrameTimeout + time.Millisecond)
	h.tick()
	if k := tl.kinds(); len(k) != 2 || k[1] != mode.EventTalkEnd {
		t.Errorf("events %v", k)
	}
	h.sink.End(10)
	h.sync()
	if k := tl.kinds(); len(k) != 2 {
		t.Errorf("a second end: %v", k)
	}
}

// A call that never stops sending frames is ended by the TX timeout.
func TestRFNoModeTXTimeout(t *testing.T) {
	h, tl, _ := noModeHarness(t, Config{TXTimeout: 10 * time.Second}, "")
	h.rfHeader(10, 2, src)
	h.rfVoice(10, 0)
	h.sync()
	h.clk.add(11 * time.Second)
	h.rfVoice(10, 1)
	h.sink.End(10)
	h.sync()
	if k := tl.kinds(); len(k) != 2 || k[1] != mode.EventTalkEnd {
		t.Errorf("events %v", k)
	}
	if s := h.status(2); s.Timeouts != 1 {
		t.Errorf("status %+v", s)
	}
}

// Selecting a mode during the call ends the talker.
func TestRFNoModeLinkEndsTalker(t *testing.T) {
	h, tl, _ := noModeHarness(t, Config{}, "")
	h.rfHeader(10, 2, src)
	h.sync()
	m := newFakeMode("DMRX")
	if err := h.e.Link(2, m); err != nil {
		t.Fatal(err)
	}
	if k := tl.kinds(); len(k) != 2 || k[1] != mode.EventTalkEnd {
		t.Errorf("events %v", k)
	}
}

// A selected mode that cannot carry the call keeps the old behavior: no
// talker, a log line that names the mode.
func TestRFBlockedModeNoTalker(t *testing.T) {
	h, tl, logs := noModeHarness(t, Config{}, "ASL")
	h.rfHeader(10, 2, src)
	h.sync()
	if k := tl.kinds(); len(k) != 0 {
		t.Errorf("events %v", k)
	}
	if !strings.Contains(logs.String(), "ASL is selected but cannot carry it") || strings.Contains(logs.String(), "no mode is selected") {
		t.Errorf("log %q", logs.String())
	}
	if s := h.status(2); s.State != StateIdle || s.NoMode != 1 {
		t.Errorf("status %+v", s)
	}
}

// SetTimers changes the TX timeout of a running endpoint.
func TestSetTimers(t *testing.T) {
	h := start(t, 2, Config{TXTimeout: time.Hour})
	m := h.m[1]
	h.e.SetTimers(0, 10*time.Second)
	h.rfHeader(10, 2, src)
	recv(t, m.hdrs, "SendHeader")
	h.clk.add(11 * time.Second)
	h.rfVoice(10, 0)
	recv(t, m.ends, "EndFrames")
	if s := h.status(2); s.Timeouts != 1 {
		t.Errorf("status %+v", s)
	}
}
