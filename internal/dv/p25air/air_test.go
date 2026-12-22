package p25air

import (
	"bytes"
	"math/rand/v2"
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
			for _, e := range []uint64{1 << 20, 1 << 63, 0xFF << 30, 0x8421_0840_1000_0002} {
				if g, d, ok := DecodeNID(n ^ e); !ok || g != nac || d != duid {
					t.Fatalf("nac %X duid %X with errors %X -> %X %X %v", nac, duid, e, g, d, ok)
				}
			}
			if _, _, ok := DecodeNID(n ^ 0x1FF<<30); ok {
				t.Fatal("nine wrong NID bits were accepted")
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

// Random bits rarely read as a NID: a noise frame does not start a call.
func TestNIDRefusesNoise(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	n := 0
	for i := 0; i < 5000; i++ {
		if _, _, ok := DecodeNID(r.Uint64()); ok {
			n++
		}
	}
	if n > 2 {
		t.Errorf("%d of 5000 random words read as a NID", n)
	}
}

// The modem passes the sync on as it received it, or carries on without one:
// the frame still decodes. So does one with bit errors all over.
func TestLDUWithBitErrors(t *testing.T) {
	lc := []byte{0x00, 0x00, 0x00, 0x00, 0x07, 0xD2, 0x12, 0xD6, 0x87}
	voice := testVoice(3)
	f := EncodeLDU(0x293, DUIDLDU1, voice, lc, [2]byte{})
	for i := 0; i < 48; i += 3 {
		setBit(f, i, !getBit(f, i))
	}
	for i := 50; i < 1728; i += 50 { // 2 % of the bits
		setBit(f, i, !getBit(f, i))
	}
	l, ok := DecodeLDU(f)
	if !ok || l.NAC != 0x293 || l.DUID != DUIDLDU1 {
		t.Fatalf("ok %v NAC %X DUID %X", ok, l.NAC, l.DUID)
	}
	if !l.InfoOK || !bytes.Equal(l.Info, lc) {
		t.Errorf("link control % X %v", l.Info, l.InfoOK)
	}
	for i, v := range l.Voice { // the last 7 bits have no error correction
		if v[10]&0x80 != voice[i][10]&0x80 || !bytes.Equal(v[:10], voice[i][:10]) {
			t.Errorf("voice %d was not corrected", i)
		}
	}
}

func BenchmarkDecodeDamagedNID(b *testing.B) {
	for i := 0; i < b.N; i++ {
		DecodeNID(0x0123456789ABCDEF)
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
