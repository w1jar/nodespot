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
