package xmode

import (
	"math/rand/v2"
	"testing"

	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/ysf"
)

// frames returns n random 49-bit AMBE+2 frames (the last byte keeps one bit).
func frames(n int) []dmr.AMBE {
	r := rand.New(rand.NewPCG(1, 2))
	out := make([]dmr.AMBE, n)
	for i := range out {
		for j := range out[i] {
			out[i][j] = byte(r.Uint32())
		}
		out[i][6] &= 0x80
	}
	return out
}

func TestSilenceVector(t *testing.T) {
	// The same 49 bits are silence in DMR and in YSF.
	if dmr.SilenceAMBE != dmr.AMBE(ysf.AMBESilence) {
		t.Fatalf("silence differs: % x / % x", dmr.SilenceAMBE, ysf.AMBESilence)
	}
	var f [ysf.FrameLen]byte
	if errs := DMRToYSF(f[:], 2, dmr.EncodeAMBE(dmr.SilenceAMBE)); errs != 0 {
		t.Fatalf("errs %d", errs)
	}
	if a, _ := ysf.ReadVCH(f[:], 2); a != ysf.AMBESilence {
		t.Fatalf("YSF silence % x", a)
	}
}

func TestDMRYSFRoundTrip(t *testing.T) {
	for i, a := range frames(200) {
		d := dmr.EncodeAMBE(a)
		var f [ysf.FrameLen]byte
		j := i % 5
		if errs := DMRToYSF(f[:], j, d); errs != 0 {
			t.Fatalf("frame %d: DMR errs %d", i, errs)
		}
		back, errs := YSFToDMR(f[:], j)
		if errs != 0 || back != d {
			t.Fatalf("frame %d: % x -> % x (errs %d)", i, d, back, errs)
		}
	}
}

func TestDMRYSFCorrectsErrors(t *testing.T) {
	a := frames(1)[0]
	d := dmr.EncodeAMBE(a)
	d[0] ^= 0x80 // one bit error on the DMR air frame
	var f [ysf.FrameLen]byte
	if errs := DMRToYSF(f[:], 0, d); errs != 1 {
		t.Fatalf("errs %d, want 1", errs)
	}
	if got, _ := ysf.ReadVCH(f[:], 0); got != a {
		t.Fatalf("corrected frame % x, want % x", got, a)
	}
	// One flipped bit of a YSF repetition triplet is voted out: find a
	// payload bit that lands in one.
	for bit := 0; bit < 8*(ysf.FrameLen-ysf.PayloadOff); bit++ {
		g := f
		g[ysf.PayloadOff+bit/8] ^= 0x80 >> (bit % 8)
		if back, errs := YSFToDMR(g[:], 0); errs == 1 {
			if back != dmr.EncodeAMBE(a) {
				t.Fatal("YSF repetition error not corrected")
			}
			return
		}
	}
	t.Fatal("no payload bit is in a repetition triplet")
}

func TestDMRNXDNRoundTrip(t *testing.T) {
	fs := frames(100)
	for i := 0; i+1 < len(fs); i += 2 {
		a, b := dmr.EncodeAMBE(fs[i]), dmr.EncodeAMBE(fs[i+1])
		h, errs := DMRToNXDN(a, b)
		if errs != 0 {
			t.Fatalf("errs %d", errs)
		}
		if h[12]&0x3F != 0 || h[13] != 0 {
			t.Fatalf("trailing bits not zero: % x", h)
		}
		ra, rb := NXDNToDMR(h[:])
		if ra != a || rb != b {
			t.Fatalf("pair %d: round trip changed the frames", i)
		}
	}
}

func TestHeaders(t *testing.T) {
	rf := network.CallHeader{Call: 3, Src: "1234567", SrcID: 1234567, TG: 712345, Slot: 2, Private: false}
	if h := ToReflector(rf, "N0CALL"); h.Src != "N0CALL" || h.SrcID != 0 || h.TG != 0 || h.Call != 3 {
		t.Fatalf("to reflector %+v", h)
	}
	in := network.CallHeader{Call: 9, Src: "N1CALL", Room: "12345"}
	if h := FromReflector(in, 1234567, 7, 1); h.SrcID != 1234567 || h.TG != 7 || h.Slot != 1 || h.Private || h.Src != "N1CALL" {
		t.Fatalf("from reflector %+v", h)
	}
}
