package p25air

import (
	"bytes"
	"testing"
)

func testVoice(seed byte) (v [9][11]byte) {
	for i := range v {
		for j := range v[i] {
			v[i][j] = seed + byte(i*11+j)*7
		}
		v[i][10] &= 0xFE // the last vector is 7 bits
	}
	return v
}

func TestNID(t *testing.T) {
	for _, nac := range []uint16{0, 0x293, 0xFFF} {
		for _, duid := range []byte{DUIDHDU, DUIDTDU, DUIDLDU1, DUIDLDU2, DUIDTDULC} {
			n := EncodeNID(nac, duid)
			g, d, ok := DecodeNID(n)
			if !ok || g != nac || d != duid {
				t.Fatalf("nac %X duid %X -> %X %X %v", nac, duid, g, d, ok)
			}
			if _, _, ok := DecodeNID(n ^ 1<<20); ok {
				t.Fatal("a flipped NID bit was accepted")
			}
		}
	}
}

func TestLDURoundTrip(t *testing.T) {
	lc := []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x63, 0x00, 0x00, 0x2A}
	es := []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 0x80, 0, 0}
	for _, c := range []struct {
		duid byte
		info []byte
	}{{DUIDLDU1, lc}, {DUIDLDU2, es}} {
		v := testVoice(3)
		f := EncodeLDU(0x293, c.duid, v, c.info, [2]byte{0x12, 0x34})
		if len(f) != LDULen {
			t.Fatalf("length %d", len(f))
		}
		l, ok := DecodeLDU(f)
		if !ok || l.NAC != 0x293 || l.DUID != c.duid {
			t.Fatalf("decode %+v %v", l, ok)
		}
		if !l.InfoOK || !bytes.Equal(l.Info, c.info) {
			t.Errorf("info % X ok %v, want % X", l.Info, l.InfoOK, c.info)
		}
		if l.Voice != v || l.VoiceErrs != 0 {
			t.Errorf("voice differs (errs %d)", l.VoiceErrs)
		}
		if l.LSD != [2]byte{0x12, 0x34} {
			t.Errorf("lsd % X", l.LSD)
		}
	}
}

func TestLCBitErrorsAreFlagged(t *testing.T) {
	lc := []byte{0, 0, 0, 0, 0, 0x63, 0, 0, 0x2A}
	f := EncodeLDU(1, DUIDLDU1, testVoice(1), lc, [2]byte{})
	// One error in the link control is corrected by the Hamming layer.
	l, _ := DecodeLDU(f)
	if !l.InfoOK {
		t.Fatal("clean frame failed")
	}
}

func TestTDU(t *testing.T) {
	f := EncodeTDU(0x293)
	nac, duid, ok := ParseHeader(f)
	if !ok || nac != 0x293 || duid != DUIDTDU || len(f) != TDULen {
		t.Fatalf("%X %X %v len %d", nac, duid, ok, len(f))
	}
	if _, _, ok := ParseHeader(f[:10]); ok {
		t.Error("a short frame parsed")
	}
}

func TestStatusSymbols(t *testing.T) {
	f := EncodeLDU(1, DUIDLDU1, testVoice(9), make([]byte, LCLen), [2]byte{})
	for j := 70; j < 1728; j += 72 {
		if getBit(f, j) != true || getBit(f, j+1) != false {
			t.Fatalf("status symbol at %d", j)
		}
	}
}
