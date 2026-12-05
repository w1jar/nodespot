package node

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/w1jar/nodespot/internal/dv/dmr"
)

func fp(v float64) *float64 { return &v }

func (r *tapRF) SetOutLevel(db float64) { r.mu.Lock(); r.out = db; r.mu.Unlock() }

// The outgoing level resolves to 0 by default, is limited to -12..+6 in 0.5
// steps, and the config is refused outside that range.
func TestOutLevelConfig(t *testing.T) {
	if got := (&MMDVMConfig{}).Resolved().OutLevelDb; got != 0 {
		t.Errorf("default %v", got)
	}
	for in, want := range map[float64]float64{-12: -12, 6: 6, -3.5: -3.5, 2.3: 2.5, -20: -12, 9: 6, math.NaN(): 0} {
		if got := (&MMDVMConfig{OutLevelDb: fp(in)}).Resolved().OutLevelDb; got != want {
			t.Errorf("Resolved(%v) = %v, want %v", in, got, want)
		}
	}
	for _, tt := range []struct {
		db   float64
		want string
	}{{-12.5, "outgoing level"}, {6.5, "outgoing level"}, {math.NaN(), "outgoing level"}, {-12, ""}, {6, ""}, {0, ""}, {-0.5, ""}} {
		errs := (&MMDVMConfig{OutLevelDb: fp(tt.db)}).validate()
		got := ""
		if len(errs) > 0 {
			got = errs[0].Error()
		}
		if !strings.Contains(got, tt.want) || (tt.want == "" && got != "") {
			t.Errorf("validate(%v) = %q, want %q", tt.db, got, tt.want)
		}
	}
	var c MMDVMConfig
	if err := json.Unmarshal([]byte(`{"outLevelDb":-4.5}`), &c); err != nil || c.Resolved().OutLevelDb != -4.5 {
		t.Errorf("json: %v %+v", err, c.Resolved())
	}
	b, _ := json.Marshal(&MMDVMConfig{})
	if strings.Contains(string(b), "outLevelDb") {
		t.Errorf("an unset level is saved: %s", b)
	}
	// It is applied to the running modem without a reopen.
	a, bb := (&MMDVMConfig{OutLevelDb: fp(3)}).Resolved(), (&MMDVMConfig{}).Resolved()
	if a.Equal(bb) || !sameWiring(a, bb) {
		t.Error("the outgoing level must differ in Equal and not in sameWiring")
	}
}

// A saved outgoing level reaches the RF endpoint live, from the engine.
func TestOutLevelAppliedLive(t *testing.T) {
	e, r := hatMeterEngine(t, &toneAMBE{}, nil)
	c := e.Config()
	c.Station.Radio.MMDVM = &MMDVMConfig{RXFreqHz: 441000000, OutLevelDb: fp(-4)}
	e.applyModemTimers(c)
	r.mu.Lock()
	got := r.out
	r.mu.Unlock()
	if got != -4 || e.HatLevelNow().OutLevelDb != -4 {
		t.Errorf("the endpoint got %v, the snapshot %v", got, e.HatLevelNow().OutLevelDb)
	}
}

// ownLevel is the mean of the calls' P.56 levels (the medians plus their mean
// gap), needs three calls with a median reading, and the suggestion is the
// target minus it, in 0.5 steps within -12..+6.
func TestOutSuggestion(t *testing.T) {
	call := func(p56, med float64) hatRaw {
		return hatRaw{p56Db: p56, gain: hatGainOf(dmr.GainReading{ActiveFrames: 9, FramesPowDb: med + 1, MedianFrames: 9, MedianDb: med}, p56)}
	}
	if _, n, ok := ownLevel(nil); ok || n != 0 {
		t.Error("a level from no call")
	}
	two := []hatRaw{call(-30, 44), call(-32, 43)}
	if _, n, ok := ownLevel(two); ok || n != 2 {
		t.Errorf("a level from %d calls", n)
	}
	// A call with no median reading does not count.
	noMed := hatRaw{p56Db: -20, gain: hatGainOf(dmr.GainReading{ActiveFrames: 9, FramesPowDb: 35}, -20)}
	if _, n, ok := ownLevel(append(slicesClone(two), noMed, hatRaw{})); ok || n != 2 {
		t.Errorf("uncalibrated calls counted: %d", n)
	}
	three := append(slicesClone(two), call(-34, 42))
	own, n, ok := ownLevel(three)
	if !ok || n != 3 || math.Abs(own-(-32)) > 1e-9 {
		t.Fatalf("own %v %d %v, want -32", own, n, ok)
	}
	if got := outSuggest(own); got != -6 {
		t.Errorf("suggest %v, want -6", got)
	}
	for own, want := range map[float64]float64{-38: 0, -37.9: 0, -41.3: 3.5, -50: 6, -20: -12, -30.2: -8} {
		if got := outSuggest(own); got != want {
			t.Errorf("outSuggest(%v) = %v, want %v", own, got, want)
		}
	}

	// Through the snapshot and the JSON of the level API.
	e, _ := hatMeterEngine(t, &toneAMBE{}, nil)
	m := e.hatLvl
	m.mu.Lock()
	m.raw = append(m.raw, two...)
	m.mu.Unlock()
	h := m.snapshot()
	if h.OwnDb != nil || h.OutSuggestDb != nil {
		t.Errorf("a suggestion from two calls: %v %v", h.OwnDb, h.OutSuggestDb)
	}
	if b, _ := json.Marshal(h); strings.Contains(string(b), "ownDb") || strings.Contains(string(b), "outSuggestDb") {
		t.Errorf("fields with two calls: %s", b)
	}
	m.mu.Lock()
	m.raw = append(m.raw, three[2])
	m.mu.Unlock()
	h = m.snapshot()
	if h.OwnDb == nil || h.OutSuggestDb == nil || *h.OwnDb != -32 || *h.OutSuggestDb != -6 {
		t.Fatalf("snapshot %v %v", h.OwnDb, h.OutSuggestDb)
	}
	b, _ := json.Marshal(h)
	if !strings.Contains(string(b), `"ownDb":-32`) || !strings.Contains(string(b), `"outSuggestDb":-6`) {
		t.Errorf("json: %s", b)
	}
}

func slicesClone(r []hatRaw) []hatRaw { return append([]hatRaw(nil), r...) }
