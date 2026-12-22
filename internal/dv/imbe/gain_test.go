package imbe

import (
	"math"
	"math/rand/v2"
	"testing"
)

func frameParams(f [11]byte) (p imbeParam) {
	fv := UnpackVectors(&f).Int16()
	decodeFrameVector(&p, &fv)
	return
}

// ShiftGain rewrites the gain index and nothing else, for every pitch.
func TestShiftGainOnlyChangesTheGain(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for i := 0; i < 20000; i++ {
		var f [11]byte
		for j := range f {
			f[j] = byte(r.UintN(256))
		}
		if ShiftGain(f, 0) != f || ShiftGain(f, math.NaN()) != f {
			t.Fatal("no shift changed the frame")
		}
		db := -24 + 30*r.Float64()
		a, b := frameParams(f), frameParams(ShiftGain(f, db))
		if a.bVec[0] > 207 {
			if ShiftGain(f, db) != f {
				t.Fatal("a repeat frame was changed")
			}
			continue
		}
		want := float64(gainQntTbl[a.bVec[2]]) + db*gainUnitsPerDb
		want = min(max(want, float64(gainQntTbl[0])), float64(gainQntTbl[63]))
		if d := math.Abs(float64(gainQntTbl[b.bVec[2]])-want) / gainUnitsPerDb; d > 1.75 {
			t.Fatalf("% X by %.1f dB: index %d to %d is %.1f dB off", f, db, a.bVec[2], b.bVec[2], d)
		}
		a.bVec[2] = b.bVec[2]
		if a != b {
			t.Fatalf("% X by %.1f dB: another parameter changed", f, db)
		}
	}
}

// The decoded level follows the shift.
func TestShiftGainLevel(t *testing.T) {
	sig := genSignal()
	level := func(db float64) float64 {
		e, d := NewEncoder(), NewDecoder()
		var sum float64
		n := 0
		for i := 0; i+160 <= len(sig); i += 160 {
			pcm := [160]int16(sig[i : i+160])
			for j := range pcm {
				pcm[j] /= 4 // room below the decoder's clipping
			}
			for _, s := range d.Decode(ptr(ShiftGain(e.Encode(&pcm), db))) {
				sum += float64(s) * float64(s)
				n++
			}
		}
		return 10 * math.Log10(sum/float64(n))
	}
	base := level(0)
	for _, db := range []float64{-3, -6, -12, -18, -24} {
		if d := level(db) - base; math.Abs(d-db) > 1.5 { // the quietest frames reach the end of the table
			t.Errorf("a shift of %v dB moved the level by %.1f dB", db, d)
		}
	}
}

func ptr[T any](v T) *T { return &v }
