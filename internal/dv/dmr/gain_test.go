package dmr

import (
	"math"
	"math/rand"
	"testing"
)

// gainFrame builds a frame with the given pitch and gain index and random
// other bits.
func gainFrame(r *rand.Rand, b0, b2 int) AMBE {
	var f AMBE
	r.Read(f[:])
	f[6] &= 0x80
	for k, p := range ambeB0Bits {
		setBit(f[:], p, b0&(1<<(6-k)) != 0)
	}
	for k, p := range ambeB2Bits {
		setBit(f[:], p, b2&(1<<(4-k)) != 0)
	}
	return f
}

// gainMask has the 5 gain bits set.
func gainMask() AMBE {
	var m AMBE
	for _, p := range ambeB2Bits {
		setBit(m[:], p, true)
	}
	return m
}

func TestGainZeroIsIdentity(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for _, g := range []*GainAdjuster{NewGainAdjuster(0), {}, nil} {
		for i := 0; i < 500; i++ {
			f := gainFrame(r, r.Intn(128), r.Intn(32))
			if got := g.Adjust(f); got != f {
				t.Fatalf("0 dB changed %x to %x", f, got)
			}
		}
	}
	if NewGainAdjuster(0).Adjust(SilenceAMBE) != SilenceAMBE {
		t.Error("silence changed")
	}
}

func TestGainOnlyB2Changes(t *testing.T) {
	r := rand.New(rand.NewSource(2))
	g := NewGainAdjuster(-12)
	m := gainMask()
	for i := 0; i < 2000; i++ {
		f := gainFrame(r, r.Intn(120), 8+r.Intn(21))
		got := g.Adjust(f)
		for k := range f {
			if (got[k]^f[k])&^m[k] != 0 {
				t.Fatalf("frame %d: bits outside b2 changed: %x -> %x", i, f, got)
			}
		}
	}
	// the silence frame is a voice-like frame: it keeps working
	_ = NewGainAdjuster(-12).Adjust(SilenceAMBE)
}

func TestGainErasureAndToneUntouched(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	g := NewGainAdjuster(-18)
	// Establish some state, then check that erasure/tone frames neither
	// change nor disturb it.
	ref := NewGainAdjuster(-18)
	seq := []AMBE{gainFrame(r, 40, 20), gainFrame(r, 41, 22), gainFrame(r, 42, 18)}
	for _, f := range seq {
		g.Adjust(f)
		ref.Adjust(f)
	}
	for _, b0 := range []int{120, 121, 122, 123, 126, 127} {
		f := gainFrame(r, b0, r.Intn(32))
		if got := g.Adjust(f); got != f {
			t.Errorf("b0 %d changed", b0)
		}
	}
	if *g != *ref {
		t.Errorf("state moved: %+v vs %+v", *g, *ref)
	}
	// silence (124, 125) is adjusted like voice
	for _, b0 := range []int{124, 125} {
		a, b := NewGainAdjuster(-18), NewGainAdjuster(-18)
		f := gainFrame(r, b0, 28)
		v := gainFrame(r, 30, 28)
		got, want := a.Adjust(f), b.Adjust(v)
		if getBits(got[:], 8, 4) != getBits(want[:], 8, 4) || getBit(got[:], 36) != getBit(want[:], 36) {
			t.Errorf("b0 %d not adjusted like voice", b0)
		}
		if got == f {
			t.Errorf("b0 %d unchanged", b0)
		}
	}
}

func TestGainTracksTarget(t *testing.T) {
	for _, db := range []int{-6, -12, -18} {
		r := rand.New(rand.NewSource(42))
		g := NewGainAdjuster(db)
		a := -float64(db) / db6
		b2 := 18
		var gOrig, gMod, sum float64
		var n int
		var worst float64
		for i := 0; i < 20000; i++ {
			b2 += r.Intn(5) - 2
			if b2 < 8 {
				b2 = 8
			}
			if b2 > 28 {
				b2 = 28
			}
			out := g.Adjust(gainFrame(r, 30+r.Intn(60), b2))
			nb := ambeIndex(out, ambeB2Bits[:])
			gOrig = ambeDg[b2] + 0.5*gOrig
			gMod = ambeDg[nb] + 0.5*gMod
			if i < 8 {
				continue
			}
			d := gMod - gOrig
			sum += d
			n++
			if nb > 0 { // not clamped at the codec's minimum
				if e := math.Abs(d + a); e > worst {
					worst = e
				}
			}
		}
		mean := sum / float64(n)
		t.Logf("%d dB: mean offset %.4f (want %.4f), mean error %.4f gamma, worst unclamped %.3f gamma",
			db, mean, -a, mean+a, worst)
		if math.Abs(mean+a) > 0.15 {
			t.Errorf("%d dB: mean offset %.3f, want %.3f +-0.15", db, mean, -a)
		}
		if worst > 0.3 {
			t.Errorf("%d dB: worst per-frame error %.3f", db, worst)
		}
	}
}

func TestGainAdjustedFrameSurvivesFEC(t *testing.T) {
	r := rand.New(rand.NewSource(5))
	g := NewGainAdjuster(-12)
	for i := 0; i < 300; i++ {
		f := g.Adjust(gainFrame(r, r.Intn(120), 8+r.Intn(21)))
		got, errs := DecodeAMBE(EncodeAMBE(f))
		if got != f || errs != 0 {
			t.Fatalf("frame %d: round trip %x -> %x, %d errors", i, f, got, errs)
		}
	}
}

func TestGainMeterRecursionAndSkips(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	var m GainMeter
	if got := m.Result(); got != (GainReading{}) {
		t.Fatalf("empty meter: %+v", got)
	}
	// b2 sequence with erasure and tone frames mixed in (they must not
	// count or move gamma).
	seq := []struct{ b0, b2 int }{{10, 20}, {120, 31}, {10, 25}, {127, 0}, {126, 0}, {123, 5}, {10, 3}}
	var g float64
	var sum float64
	n := 0
	for _, s := range seq {
		m.Add(gainFrame(r, s.b0, s.b2))
		if (s.b0 >= 120 && s.b0 <= 123) || s.b0 >= 126 {
			continue
		}
		g = ambeDg[s.b2] + 0.5*g
		sum += db6 * g
		n++
	}
	got := m.Result()
	if got.Frames != 3 || n != 3 {
		t.Fatalf("frames %d (want 3)", got.Frames)
	}
	if math.Abs(got.FramesDb-sum/float64(n)) > 1e-3 {
		t.Errorf("FramesDb %v, want %v", got.FramesDb, sum/float64(n))
	}
}

func TestGainMeterSilenceAndActive(t *testing.T) {
	r := rand.New(rand.NewSource(8))
	var m GainMeter
	// Constant b2=29 voice frames converge to gamma = 2*dg; then silence
	// frames (b0 124, 125) with b2 0, and a few very quiet voice frames.
	var g float64
	var all, loud []float64
	add := func(b0, b2 int, active bool) {
		m.Add(gainFrame(r, b0, b2))
		g = ambeDg[b2] + 0.5*g
		l := db6 * g
		all = append(all, l)
		if active {
			loud = append(loud, l)
		}
	}
	for i := 0; i < 40; i++ {
		add(50, 29, true)
	}
	for i := 0; i < 10; i++ {
		add(124+i%2, 0, false)
	}
	for i := 0; i < 5; i++ { // voice again but far below the loudest: gamma decays
		add(60, 0, false)
	}
	got := m.Result()
	if got.Frames != 55 {
		t.Fatalf("frames %d", got.Frames)
	}
	hi := 0.0
	for _, l := range loud {
		hi = math.Max(hi, l)
	}
	// Recompute the expected active set: voice frames within 20 dB of the max.
	var act []float64
	for i, l := range all {
		if i < 40 || i >= 50 {
			if l >= hi-20 {
				act = append(act, l)
			}
		}
	}
	if got.ActiveFrames != len(act) {
		t.Fatalf("active frames %d, want %d", got.ActiveFrames, len(act))
	}
	var s, p, f float64
	for _, l := range act {
		s += l
		p += math.Pow(10, l/10)
	}
	for _, l := range all {
		f += l
	}
	want := map[string][2]float64{
		"ActiveDb":    {got.ActiveDb, s / float64(len(act))},
		"FramesPowDb": {got.FramesPowDb, 10 * math.Log10(p/float64(len(act)))},
		"FramesDb":    {got.FramesDb, f / float64(len(all))},
	}
	for k, v := range want {
		if math.Abs(v[0]-v[1]) > 1e-3 {
			t.Errorf("%s = %v, want %v", k, v[0], v[1])
		}
	}
	if got.ActiveFrames >= 55 || got.FramesDb >= got.ActiveDb {
		t.Errorf("silence should pull FramesDb below ActiveDb: %+v", got)
	}
	if got.FramesPowDb < got.ActiveDb-1e-9 {
		t.Errorf("power mean %v below dB mean %v", got.FramesPowDb, got.ActiveDb)
	}
}

func TestGainMeterActiveWindow(t *testing.T) {
	r := rand.New(rand.NewSource(9))
	var m GainMeter
	// gamma stays about 2*dg for constant b2, so alternating long runs of b2=31
	// and b2=0 give levels far more than 20 dB apart: 2*6.87*6.02 = 82.7 dB
	// against 2*-2*6.02 = -24 dB.
	for i := 0; i < 30; i++ {
		m.Add(gainFrame(r, 40, 31))
	}
	for i := 0; i < 30; i++ {
		m.Add(gainFrame(r, 40, 0))
	}
	got := m.Result()
	if got.Frames != 60 || got.ActiveFrames >= 40 || got.ActiveFrames < 25 {
		t.Fatalf("%+v", got)
	}
	if got.ActiveDb < 60 {
		t.Errorf("quiet frames leaked into the active mean: %+v", got)
	}
}

func TestGainMeterCap(t *testing.T) {
	r := rand.New(rand.NewSource(10))
	var m GainMeter
	f := gainFrame(r, 40, 20)
	for i := 0; i < GainMeterMaxFrames+500; i++ {
		m.Add(f)
	}
	got := m.Result()
	if got.Frames != GainMeterMaxFrames+500 || got.ActiveFrames < GainMeterMaxFrames-5 || got.ActiveFrames > GainMeterMaxFrames || len(m.voice) != GainMeterMaxFrames {
		t.Errorf("%d frames, %d active, %d stored", got.Frames, got.ActiveFrames, len(m.voice))
	}
}

func TestGainMeterOnlySilence(t *testing.T) {
	r := rand.New(rand.NewSource(11))
	var m GainMeter
	m.Add(gainFrame(r, 124, 10))
	got := m.Result()
	if got.Frames != 1 || got.ActiveFrames != 0 || got.ActiveDb != 0 || got.FramesDb == 0 {
		t.Errorf("%+v", got)
	}
}

// shiftedReading runs frames of random gain indices in lo..hi through g and
// returns the meter reading (active power, dB) of the original and the result.
func shiftedReading(g *GainAdjuster, seed int64, n, lo, hi int) (orig, out float64) {
	r := rand.New(rand.NewSource(seed))
	var mo, mn GainMeter
	b2 := (lo + hi) / 2
	for i := 0; i < n; i++ {
		b2 = min(hi, max(lo, b2+r.Intn(5)-2))
		f := gainFrame(r, 30+r.Intn(60), b2)
		mo.Add(f)
		mn.Add(g.Adjust(f))
	}
	return mo.Result().FramesPowDb, mn.Result().FramesPowDb
}

func TestGainShiftBoost(t *testing.T) {
	for _, db := range []float64{3, 6, 9} {
		o, n := shiftedReading(NewGainShift(db), 11, 2000, 6, 20)
		if d := n - o; math.Abs(d-db) > 1 {
			t.Errorf("+%v dB raised the reading by %.2f dB", db, d)
		}
	}
	for _, db := range []float64{-3, -9} {
		o, n := shiftedReading(NewGainShift(db), 12, 2000, 12, 28)
		if d := n - o; math.Abs(d-db) > 1 {
			t.Errorf("%v dB moved the reading by %.2f dB", db, d)
		}
	}
	// Limited by the top of the table: frames already near it cannot be
	// raised by the full amount, and never lowered.
	o, n := shiftedReading(NewGainShift(12), 13, 2000, 28, 31)
	if d := n - o; d >= 12-1 || d < -0.5 {
		t.Errorf("+12 dB near the table's top moved the reading by %.2f dB", d)
	}
}

func TestGainShiftZeroAndBadValuesPass(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	for _, g := range []*GainAdjuster{NewGainShift(0), NewGainShift(math.NaN()), NewGainShift(math.Inf(1))} {
		for i := 0; i < 50; i++ {
			f := gainFrame(r, 50, 5+r.Intn(25))
			if g.Adjust(f) != f {
				t.Fatal("a zero shift changed a frame")
			}
		}
	}
}

// Changing the shift mid-call moves the level to the new one at once, with
// no step beyond the change, and back to 0 returns frames to the original.
func TestGainShiftMidCall(t *testing.T) {
	r := rand.New(rand.NewSource(21))
	g := NewGainShift(0)
	var gOrig, gMod float64
	step := func(shift float64, n int) (mean float64) {
		g.SetShift(shift)
		for i := 0; i < n; i++ {
			b2 := 10 + r.Intn(8)
			out := g.Adjust(gainFrame(r, 60, b2))
			gOrig = ambeDg[b2] + 0.5*gOrig
			gMod = ambeDg[ambeIndex(out, ambeB2Bits[:])] + 0.5*gMod
			if i >= 4 {
				mean += (gMod - gOrig) * db6 / float64(n-4)
			}
		}
		return mean
	}
	if m := step(0, 20); math.Abs(m) > 0.01 {
		t.Errorf("no shift: offset %.2f dB", m)
	}
	if m := step(6, 40); math.Abs(m-6) > 1 {
		t.Errorf("+6: offset %.2f dB", m)
	}
	if m := step(-6, 40); math.Abs(m+6) > 1 {
		t.Errorf("-6: offset %.2f dB", m)
	}
	if m := step(0, 40); math.Abs(m) > 1 {
		t.Errorf("back to 0: offset %.2f dB", m)
	}
}

// SkipVoice leaves the first voice frames out of the active reading and
// VoiceFrames counts the rest (silence frames are not voice frames).
func TestGainMeterSkipVoice(t *testing.T) {
	r := rand.New(rand.NewSource(11))
	m := GainMeter{SkipVoice: 3}
	for i := 0; i < 10; i++ {
		m.Add(gainFrame(r, 40, 31))
		m.Add(gainFrame(r, 124, 31)) // silence: neither skipped nor counted
		if want := max(i+1-3, 0); m.VoiceFrames() != want {
			t.Fatalf("after %d voice frames: VoiceFrames %d, want %d", i+1, m.VoiceFrames(), want)
		}
	}
	if got := m.Result(); got.ActiveFrames != 7 {
		t.Errorf("active frames %d, want 7", got.ActiveFrames)
	}
	e := GainMeter{SkipVoice: 5}
	e.Add(gainFrame(r, 40, 31))
	if e.VoiceFrames() != 0 || e.Result().ActiveFrames != 0 {
		t.Error("empty meter")
	}
}

// MedianDb is the median of the per-frame levels of the voice frames above
// SpeechFloorDb, after SkipVoice; frames below it, silence, erasure and tone
// do not count.
func TestGainMeterMedian(t *testing.T) {
	r := rand.New(rand.NewSource(21))
	m := GainMeter{SkipVoice: 5}
	if got := m.Result(); got.MedianFrames != 0 || got.MedianDb != 0 {
		t.Fatalf("empty: %+v", got)
	}
	for range 5 {
		m.Add(gainFrame(r, 10, 31)) // skipped
	}
	m.Add(gainFrame(r, 120, 31)) // erasure
	m.Add(gainFrame(r, 124, 20)) // silence
	// Steady index 8 reads about 29.8 dB, above the floor: 40 frames.
	for range 40 {
		m.Add(gainFrame(r, 10, 8))
	}
	got := m.Result()
	if got.MedianFrames < 35 || got.MedianFrames > 41 {
		t.Fatalf("median frames %d", got.MedianFrames)
	}
	steady := db6 * 2 * ambeDg[8]
	if math.Abs(got.MedianDb-steady) > 1 {
		t.Errorf("median %v, want about %v", got.MedianDb, steady)
	}
	// Frames at index 4 (steady 12.5 dB) are below the floor.
	var q GainMeter
	for range 50 {
		q.Add(gainFrame(r, 10, 4))
	}
	if g := q.Result(); g.MedianFrames != 0 || g.MedianDb != 0 || g.ActiveFrames == 0 {
		t.Errorf("below the floor: %+v", g)
	}
}

// One very loud burst does not move the median reading (it does move the
// power reading) and does not change which frames count: the floor is fixed,
// unlike the window under the call's loudest frame.
func TestGainMeterMedianIgnoresBurst(t *testing.T) {
	build := func(burst bool) GainReading {
		r := rand.New(rand.NewSource(22))
		m := GainMeter{SkipVoice: 5}
		for i := range 200 {
			b2 := 8 + (i/10)%3*4 // 8, 12, 16: normal speech movement
			if burst && i >= 100 && i < 103 {
				b2 = 31
			}
			m.Add(gainFrame(r, 10, b2))
		}
		return m.Result()
	}
	a, b := build(false), build(true)
	if a.MedianFrames != b.MedianFrames {
		t.Errorf("the burst changed which frames count: %d vs %d", a.MedianFrames, b.MedianFrames)
	}
	if math.Abs(a.MedianDb-b.MedianDb) > 1 {
		t.Errorf("median moved %.2f dB: %v vs %v", b.MedianDb-a.MedianDb, a.MedianDb, b.MedianDb)
	}
	if b.ActiveFrames >= a.ActiveFrames || b.FramesPowDb-a.FramesPowDb < 3 {
		t.Errorf("the relative window and the power mean should move with the burst: %+v vs %+v", a, b)
	}
}

// speechIndices builds a deterministic speech-shaped sequence of gain indices:
// pauses at low indices, syllables that rise to mid/high indices and fall,
// with sharp onsets and softer endings.
func speechIndices(seed int64, n int) []int {
	r := rand.New(rand.NewSource(seed))
	out := make([]int, 0, n)
	for len(out) < n {
		for i, pause := 0, 8+r.Intn(20); i < pause; i++ { // pause / noise floor
			out = append(out, r.Intn(6))
		}
		for s, syl := 0, 2+r.Intn(5); s < s+1 && s < syl; s++ {
			peak := 14 + r.Intn(13)
			rise, fall := 1+r.Intn(3), 4+r.Intn(6)
			for i := 1; i <= rise; i++ { // onset
				out = append(out, 4+(peak-4)*i/rise+r.Intn(3)-1)
			}
			for i := 1; i <= fall; i++ { // decay
				out = append(out, max(peak-(peak-3)*i/fall+r.Intn(3)-1, 0))
			}
		}
	}
	return out[:n]
}

type gainSim struct{ rms, warble, warbleRev float64 }

// simulateGain runs the sequence through an adjuster at shiftDb and compares
// the receiver's gamma with the ideal: original gamma plus shift, clamped to
// what the recursion can reach.
func simulateGain(idx []int, shiftDb, tol, step float64) gainSim {
	r := rand.New(rand.NewSource(7))
	g := NewGainShift(shiftDb)
	shift := shiftDb / db6
	floor := ambeDg[0] / 0.5 // lowest steady-state gamma
	var gOrig, gMod float64
	var se float64
	var outG, ideal []float64
	for i, b2 := range idx {
		out := g.adjust(gainFrame(r, 40, b2), tol, step)
		gOrig = ambeDg[b2] + 0.5*gOrig
		gMod = ambeDg[ambeIndex(out, ambeB2Bits[:])] + 0.5*gMod
		if i < 10 {
			continue
		}
		id := math.Max(gOrig+shift, floor)
		outG, ideal = append(outG, gMod), append(ideal, id)
		se += (gMod - id) * (gMod - id)
	}
	d2 := func(x []float64) (rms float64, rev int) {
		var s float64
		for i := 2; i < len(x); i++ {
			d1, d0 := x[i]-x[i-1], x[i-1]-x[i-2]
			s += (d1 - d0) * (d1 - d0)
			if d1*d0 < 0 && math.Abs(d1) >= 0.5 && math.Abs(d0) >= 0.5 {
				rev++
			}
		}
		return math.Sqrt(s / float64(len(x)-2)), rev
	}
	ro, vo := d2(outG)
	ri, vi := d2(ideal)
	return gainSim{
		rms:       math.Sqrt(se / float64(len(outG))),
		warble:    math.Max(ro-ri, 0),
		warbleRev: math.Max(float64(vo-vi), 0),
	}
}

func TestGainDeepCutWarble(t *testing.T) {
	idx := speechIndices(1, 20000)
	for _, db := range []float64{-12, -20, -30} {
		before := simulateGain(idx, db, 0, 0)
		after := simulateGain(idx, db, gainHysteresis, gainHysteresisStep)
		t.Logf("%3.0f dB: plain rms %.3f d2 %.3f rev %.0f | hysteresis rms %.3f d2 %.3f rev %.0f",
			db, before.rms, before.warble, before.warbleRev, after.rms, after.warble, after.warbleRev)
		if db <= -20 {
			if after.warbleRev > 0.5*before.warbleRev {
				t.Errorf("%.0f dB: reversals %.0f -> %.0f, want at least halved", db, before.warbleRev, after.warbleRev)
			}
		}
		if after.warble > before.warble*1.02+1e-9 || after.warbleRev > before.warbleRev {
			t.Errorf("%.0f dB: warble got worse", db)
		}
		if after.rms > before.rms*1.10 {
			t.Errorf("%.0f dB: tracking error rose %.3f -> %.3f", db, before.rms, after.rms)
		}
	}
}
