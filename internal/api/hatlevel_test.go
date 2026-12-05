package api_test

import (
	"context"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/native/node/nodetest"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// hatRF is an RF endpoint with a tap the test sends frames through.
type hatRF struct {
	mu   sync.Mutex
	tap  func(rf.TapEvent)
	ntap func(rf.NetTapEvent)
}

func (r *hatRF) SetNetTap(f func(rf.NetTapEvent)) { r.mu.Lock(); r.ntap = f; r.mu.Unlock() }
func (r *hatRF) sendNet(ev rf.NetTapEvent) {
	r.mu.Lock()
	f := r.ntap
	r.mu.Unlock()
	f(ev)
}

func (*hatRF) Slots() []int                   { return []int{2} }
func (*hatRF) Link(int, mode.FrameMode) error { return nil }
func (r *hatRF) SetTap(f func(rf.TapEvent))   { r.mu.Lock(); r.tap = f; r.mu.Unlock() }
func (r *hatRF) send(ev rf.TapEvent) {
	r.mu.Lock()
	f := r.tap
	r.mu.Unlock()
	f(ev)
}

// loudAMBE decodes every frame to a sine of amplitude 4000, 440 Hz.
type loudAMBE struct{}

func (loudAMBE) Encode(context.Context, *[vocoder.PCMSamples]int16) ([vocoder.AMBEBytes]byte, error) {
	return [vocoder.AMBEBytes]byte{}, nil
}
func (loudAMBE) Decode(_ context.Context, b [vocoder.AMBEBytes]byte) ([vocoder.PCMSamples]int16, error) {
	var pcm [vocoder.PCMSamples]int16
	base := int(b[0])<<8 | int(b[1])
	for i := range pcm {
		pcm[i] = int16(4000 * math.Sin(2*math.Pi*440*float64(base*vocoder.PCMSamples+i)/8000))
	}
	return pcm, nil
}

// On a DMR hat GET /api/radio/input carries the radio's last transmission
// (marked dmr) and the level check, and the status the trend.
func TestRadioInputHat(t *testing.T) {
	cfg := mmdvmNodeConfig()
	cfg.Station.Radio.MMDVM = &node.MMDVMConfig{RXFreqHz: 441000000}
	r := &hatRF{}
	e := newEnv(t, opts{nodeCfg: cfg, modem: &nodetest.DemoModem{}, rf: r, ambe: loudAMBE{}})
	var l struct {
		LastRx *struct {
			Source   string
			P56Db    float64
			P56OutDb float64
		}
		Hat *struct {
			TargetDb    float64
			OthersDb    float64
			OthersCalls int
			LevelerOn   bool
			OkDb        float64
			History     []struct {
				Verdict string
				DeltaDb float64
			}
			Trend string
		}
	}
	if c := e.do("admin", "GET", "/api/radio/input", nil, &l); c != 200 || l.Hat == nil || len(l.Hat.History) != 0 || l.LastRx != nil {
		t.Fatalf("before: %d %+v", c, l)
	}
	if h := l.Hat; h.TargetDb != -38 || h.OthersDb != 0 || h.OthersCalls != 0 || !h.LevelerOn {
		t.Fatalf("before: target %+v", h)
	}
	for call := uint64(1); call <= 3; call++ {
		for i := range 150 {
			r.send(rf.TapEvent{Slot: 2, Call: call, Frame: [7]byte{byte(i >> 8), byte(i)}})
			if i%40 == 39 {
				time.Sleep(60 * time.Millisecond) // the radio's pace, roughly
			}
		}
		r.send(rf.TapEvent{Slot: 2, Call: call, End: true})
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		l.Hat = nil
		e.do("admin", "GET", "/api/radio/input", nil, &l)
		if l.Hat != nil && len(l.Hat.History) == 3 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if l.Hat == nil || len(l.Hat.History) != 3 || l.Hat.Trend != "hot" || l.Hat.TargetDb != -38 || l.Hat.OkDb != 3 {
		t.Fatalf("hat %+v", l.Hat)
	}
	if h := l.Hat.History[0]; h.Verdict != "hot" || h.DeltaDb < 3 {
		t.Errorf("result %+v", h)
	}
	// Three calls of other stations (the same loud audio) give a median for
	// comparison; the target stays fixed.
	for call := uint64(11); call <= 13; call++ {
		for i := range 150 {
			r.sendNet(rf.NetTapEvent{Slot: 2, Call: call, SrcID: 111, RadioID: 999, Frame: [7]byte{byte(i >> 8), byte(i)}})
			if i%40 == 39 {
				time.Sleep(60 * time.Millisecond)
			}
		}
		r.sendNet(rf.NetTapEvent{Slot: 2, Call: call, SrcID: 111, RadioID: 999, End: true})
	}
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end) && (l.Hat == nil || l.Hat.OthersCalls != 3); time.Sleep(20 * time.Millisecond) {
		l.Hat = nil
		e.do("admin", "GET", "/api/radio/input", nil, &l)
	}
	if h := l.Hat; h == nil || h.OthersCalls != 3 || h.TargetDb != -38 || math.Abs(h.OthersDb+21.2) > 1 {
		t.Errorf("others after three calls: %+v", h)
	}
	if l.LastRx == nil || l.LastRx.Source != "dmr" || l.LastRx.P56OutDb != l.LastRx.P56Db {
		t.Errorf("lastRx %+v", l.LastRx)
	}
	var n struct{ Radio struct{ HatTrend string } }
	for end := time.Now().Add(10 * time.Second); n.Radio.HatTrend != "hot" && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		e.do("admin", "GET", "/api/node", nil, &n) // the status is refreshed on a timer
	}
	if n.Radio.HatTrend != "hot" {
		t.Errorf("status %+v", n)
	}
}

// Without a hat there is no level check in the answer.
func TestRadioInputNoHat(t *testing.T) {
	e := newEnv(t, opts{})
	var m map[string]any
	if c := e.do("admin", "GET", "/api/radio/input", nil, &m); c != 200 {
		t.Fatal(c)
	}
	if _, ok := m["hat"]; ok {
		t.Errorf("hat in %v", m)
	}
}

var _ node.RFLink = (*hatRF)(nil)

// POST /api/radio/hat/leveler/forget needs a login and answers the level
// check's state with the memory empty; GET shows the memory setting.
func TestHatLevelerForget(t *testing.T) {
	cfg := mmdvmNodeConfig()
	cfg.Station.Radio.MMDVM = &node.MMDVMConfig{RXFreqHz: 441000000}
	e := newEnv(t, opts{nodeCfg: cfg, modem: &nodetest.DemoModem{}, rf: &hatRF{}, ambe: loudAMBE{}})
	expectErr(t, e, "", "POST", "/api/radio/hat/leveler/forget", nil, 401, "unauthorized")
	var h struct {
		MemoryOn       bool
		MemoryStations int
	}
	if c := e.do("admin", "POST", "/api/radio/hat/leveler/forget", nil, &h); c != 200 || !h.MemoryOn || h.MemoryStations != 0 {
		t.Errorf("forget: %d %+v", c, h)
	}
}

// The guided test of the outgoing level: every route needs a login, a take is
// a call of the radio, Apply saves outLevelDb and Done ends the test; start,
// apply and end are audited.
func TestHatOutTuneRoutes(t *testing.T) {
	cfg := mmdvmNodeConfig()
	cfg.Station.Radio.MMDVM = &node.MMDVMConfig{RXFreqHz: 441000000}
	r := &hatRF{}
	e := newEnv(t, opts{nodeCfg: cfg, modem: &nodetest.DemoModem{}, rf: r, ambe: loudAMBE{}})
	for _, c := range []struct{ m, p string }{
		{"GET", "/api/radio/hat/outtune"}, {"POST", "/api/radio/hat/outtune"},
		{"POST", "/api/radio/hat/outtune/apply"}, {"DELETE", "/api/radio/hat/outtune"},
	} {
		expectErr(t, e, "", c.m, c.p, nil, 401, "unauthorized")
	}
	type tune struct {
		State  string
		Parrot bool
		Needed int
		Takes  []struct {
			OK      bool
			Message string
		}
		Result *struct {
			LevelDb   float64
			SuggestDb float64
		}
		Applied    bool
		OutLevelDb float64
	}
	var st tune
	if c := e.do("admin", "GET", "/api/radio/hat/outtune", nil, &st); c != 200 || st.State != "idle" || st.Takes == nil {
		t.Fatalf("idle: %d %+v", c, st)
	}
	var plain map[string]any
	if c := e.do("admin", "POST", "/api/radio/hat/outtune/apply", nil, &plain); c != 409 {
		t.Errorf("apply with no result: %d", c)
	}
	if c := e.do("admin", "POST", "/api/radio/hat/outtune", nil, &st); c != 200 || st.State != "running" || st.Needed != 3 {
		t.Fatalf("start: %d %+v", c, st)
	}
	for call := uint64(1); call <= 3; call++ {
		for i := range 150 {
			r.send(rf.TapEvent{Slot: 2, Call: call, Frame: [7]byte{byte(i >> 8), byte(i)}})
			if i%40 == 39 {
				time.Sleep(60 * time.Millisecond)
			}
		}
		r.send(rf.TapEvent{Slot: 2, Call: call, End: true})
	}
	for end := time.Now().Add(10 * time.Second); st.State != "result" && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		e.do("admin", "GET", "/api/radio/hat/outtune", nil, &st)
	}
	if st.State != "result" || st.Result == nil || len(st.Takes) != 3 || math.Abs(st.Result.LevelDb+21.2) > 1.5 || st.Result.SuggestDb != -12 {
		t.Fatalf("result: %+v", st)
	}
	if c := e.do("admin", "POST", "/api/radio/hat/outtune/apply", nil, &st); c != 200 || st.State != "done" || !st.Applied || st.OutLevelDb != -12 {
		t.Fatalf("apply: %d %+v", c, st)
	}
	if c := e.do("admin", "DELETE", "/api/radio/hat/outtune", nil, &st); c != 200 || st.State != "idle" {
		t.Fatalf("end: %d %+v", c, st)
	}
	got := map[string]bool{}
	aud, _ := e.st.ListAudit(30)
	for _, a := range aud {
		got[a.Action] = true
	}
	for _, k := range []string{"radio.hat.outtune.start", "radio.hat.outtune.apply", "radio.hat.outtune.end"} {
		if !got[k] {
			t.Errorf("%s not audited: %v", k, aud)
		}
	}
}

// Without a hat the routes are refused by the node.
func TestHatOutTuneNoHat(t *testing.T) {
	e := newEnv(t, opts{})
	for _, m := range []string{"GET", "POST", "DELETE"} {
		if c := e.do("admin", m, "/api/radio/hat/outtune", nil, nil); c != 409 {
			t.Errorf("%s: %d", m, c)
		}
	}
}

// POST and DELETE /api/radio/hat/sample need a login; a refusal is 409 with
// the reason, and the level check carries why Play sample is disabled.
func TestHatSampleRoutes(t *testing.T) {
	cfg := mmdvmNodeConfig()
	cfg.Station.Radio.MMDVM = &node.MMDVMConfig{RXFreqHz: 441000000}
	e := newEnv(t, opts{nodeCfg: cfg, modem: &nodetest.DemoModem{}, rf: &hatRF{}, ambe: loudAMBE{}})
	expectErr(t, e, "", "POST", "/api/radio/hat/sample", nil, 401, "unauthorized")
	expectErr(t, e, "", "DELETE", "/api/radio/hat/sample", nil, 401, "unauthorized")
	// This RF endpoint cannot send a call, so the sample cannot play.
	expectErr(t, e, "admin", "POST", "/api/radio/hat/sample", nil, 409, "node_refused")
	expectErr(t, e, "admin", "DELETE", "/api/radio/hat/sample", nil, 409, "node_refused")
	var l struct {
		Hat struct {
			LevelerTargetDb float64
			TargetDb        float64
			SampleBlocker   *struct{ Code, Message string }
		}
	}
	if c := e.do("admin", "GET", "/api/radio/input", nil, &l); c != 200 || l.Hat.LevelerTargetDb != -38 || l.Hat.TargetDb != -38 || l.Hat.SampleBlocker == nil || l.Hat.SampleBlocker.Code != node.HatSampleNoHat {
		t.Errorf("input level: %d %+v", c, l.Hat)
	}
}
