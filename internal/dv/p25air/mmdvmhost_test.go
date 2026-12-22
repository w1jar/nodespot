package p25air

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"os"
	"strconv"
	"strings"
	"testing"
)

// mmdvmhostVectors reads testdata/mmdvmhost.txt (see its README): vectors
// made with MMDVMHost's own code, not this package's.
func mmdvmhostVectors(t *testing.T) map[string][][]string {
	t.Helper()
	f, err := os.Open("testdata/mmdvmhost.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	v := map[string][][]string{}
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 4096)
	for sc.Scan() {
		if fs := strings.Fields(sc.Text()); len(fs) > 1 {
			v[fs[0]] = append(v[fs[0]], fs[1:])
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return v
}

func unhex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// isStatus is true at the frame bits of the status symbols.
func isStatus(j int) bool { return j%72 >= 70 }

// sameBesideStatus compares two frames on every bit but the status symbols
// (MMDVMHost leaves them 0; this package writes StatusBits).
func sameBesideStatus(a, b []byte) (int, bool) {
	if len(a) != len(b) {
		return -1, false
	}
	for j := 0; j < len(a)*8; j++ {
		if !isStatus(j) && getBit(a, j) != getBit(b, j) {
			return j, false
		}
	}
	return 0, true
}

// The NID: BCH(63,16) and a last bit that MMDVMHost sets for LDU1 and LDU2
// only. The review found the last bit wrong for half the NACs of each
// data unit (an even parity bit); NAC 0x293 LDU1 was 293555EF2C653436.
func TestNIDMatchesMMDVMHost(t *testing.T) {
	vs := mmdvmhostVectors(t)["nid"]
	if len(vs) < 40 {
		t.Fatalf("%d NID vectors", len(vs))
	}
	for _, v := range vs {
		nac, _ := strconv.ParseUint(v[0], 16, 16)
		duid, _ := strconv.ParseUint(v[1], 16, 8)
		raw := unhex(t, v[2])
		// frame bits 48.. from byte 6: drop the status symbol at 70, 71
		var want uint64
		for j := 0; j < 66; j++ {
			if isStatus(48 + j) {
				continue
			}
			want <<= 1
			if getBit(raw, j) {
				want |= 1
			}
		}
		if got := EncodeNID(uint16(nac), byte(duid)); got != want {
			t.Errorf("NAC %03X DUID %X: %016X, MMDVMHost %016X", nac, duid, got, want)
		}
		n, d, ok := DecodeNID(want)
		if !ok || uint64(n) != nac || uint64(d) != duid {
			t.Errorf("NAC %03X DUID %X: MMDVMHost NID decoded as %03X %X %v", nac, duid, n, d, ok)
		}
		// the last bit is not used; an error in the first 63 is corrected
		if _, _, ok := DecodeNID(want ^ 1); !ok {
			t.Errorf("NAC %03X DUID %X: refused with the other last bit", nac, duid)
		}
		if n, d, ok := DecodeNID(want ^ 2); !ok || uint64(n) != nac || uint64(d) != duid {
			t.Errorf("NAC %03X DUID %X: a flipped code word bit gave %03X %X %v", nac, duid, n, d, ok)
		}
		// and through a whole frame start
		fr := append(append([]byte(nil), Sync[:]...), raw...)
		if n, d, ok := ParseHeader(fr); !ok || uint64(n) != nac || uint64(d) != duid {
			t.Errorf("NAC %03X DUID %X: header parsed as %03X %X %v", nac, duid, n, d, ok)
		}
	}
	// the review's three default-NAC examples, as literals
	for duid, want := range map[byte]uint64{
		DUIDLDU1: 0x293555EF2C653437,
		DUIDLDU2: 0x293ABA93BEC26A2B,
		DUIDTDU:  0x29333977728CED6E,
	} {
		if got := EncodeNID(0x293, duid); got != want {
			t.Errorf("NAC 293 DUID %X: %016X, want %016X", duid, got, want)
		}
	}
}

// Hamming(10,6,3) of the link control: the fourth check is data bits 1, 2,
// 3 and 4 (CHamming::encode1063); it was 1, 2, 4 and 5.
func TestHammingMatchesMMDVMHost(t *testing.T) {
	vs := mmdvmhostVectors(t)["hamming1063"]
	if len(vs) != 1 || len(vs[0]) != 64 {
		t.Fatalf("hamming vectors %v", vs)
	}
	for d, s := range vs[0] {
		w64, _ := strconv.ParseUint(s, 16, 16)
		w := uint16(w64)
		if got := uint16(d)<<4 | uint16(hamming1063(uint8(d))); got != w {
			t.Errorf("data %02X: %03X, MMDVMHost %03X", d, got, w)
		}
		if g, ok := hammingDecode(w); !ok || g != uint8(d) {
			t.Errorf("data %02X: clean word decoded %02X %v", d, g, ok)
		}
		// all ten single-bit errors are corrected
		for i := 0; i < 10; i++ {
			if g, ok := hammingDecode(w ^ 1<<i); !ok || g != uint8(d) {
				t.Errorf("data %02X, bit %d flipped: %02X %v", d, 9-i, g, ok)
			}
		}
	}
}

func refIMBE(i int) (v [11]byte) {
	for j := range v {
		v[j] = byte(i*29 + j*3 + 1)
	}
	return v
}

func refLDU(n int) (duid byte, voice [9][11]byte, info []byte, lsd [2]byte) {
	for i := range voice {
		voice[i] = refIMBE(9*n + i)
	}
	if n == 0 {
		// group call: LCF 0, MFId 0, service options 0, destination 2002,
		// source 1234567
		return DUIDLDU1, voice, []byte{0, 0, 0, 0x00, 0x07, 0xD2, 0x12, 0xD6, 0x87}, [2]byte{0x17, 0x42}
	}
	return DUIDLDU2, voice, []byte{0, 0, 0, 0, 0, 0, 0, 0, 0, 0x80, 0, 0}, [2]byte{0xA5, 0x3C}
}

// Whole LDUs made by MMDVMHost decode here, and this package encodes the
// same bits (status symbols aside). The review found voice block 9 placed
// between the two low speed data words (MMDVMHost: both words, then
// block 9).
func TestLDUMatchesMMDVMHost(t *testing.T) {
	vs := mmdvmhostVectors(t)
	for n, name := range []string{"ldu1", "ldu2"} {
		if len(vs[name]) != 1 {
			t.Fatalf("no %s vector", name)
		}
		ref := unhex(t, vs[name][0][0])
		duid, voice, info, lsd := refLDU(n)
		l, ok := DecodeLDU(ref)
		if !ok || l.NAC != 0x293 || l.DUID != duid {
			t.Fatalf("%s: decoded %+v %v", name, l, ok)
		}
		for i := range voice {
			if l.Voice[i] != voice[i] {
				t.Errorf("%s: voice %d % X, want % X", name, i, l.Voice[i], voice[i])
			}
		}
		if l.VoiceErrs != 0 {
			t.Errorf("%s: %d voice bit errors in a clean frame", name, l.VoiceErrs)
		}
		if !l.InfoOK || !bytes.Equal(l.Info, info) {
			t.Errorf("%s: info % X (ok %v), want % X", name, l.Info, l.InfoOK, info)
		}
		if l.LSD != lsd {
			t.Errorf("%s: low speed data % X, want % X", name, l.LSD, lsd)
		}
		got := EncodeLDU(0x293, duid, voice, info, lsd)
		if j, same := sameBesideStatus(got, ref); !same {
			t.Errorf("%s: encoded frame differs from MMDVMHost's at bit %d", name, j)
		}
	}
}

// Every single bit error in the link control of an MMDVMHost LDU1 is
// corrected, among them bit 411, which the old fourth Hamming check broke.
func TestLCBitErrorsAreCorrected(t *testing.T) {
	ref := unhex(t, mmdvmhostVectors(t)["ldu1"][0][0])
	_, _, info, _ := refLDU(0)
	// the link control pieces: frame bits 410-452, 600-640, 788-830,
	// 978-1020, 1168-1208, 1356-1398 (CP25Data::encodeLDU1)
	for _, r := range [][2]int{{410, 452}, {600, 640}, {788, 830}, {978, 1020}, {1168, 1208}, {1356, 1398}} {
		for j := r[0]; j < r[1]; j++ {
			if isStatus(j) {
				continue
			}
			f := append([]byte(nil), ref...)
			setBit(f, j, !getBit(f, j))
			l, ok := DecodeLDU(f)
			if !ok || !l.InfoOK || !bytes.Equal(l.Info, info) {
				t.Errorf("bit %d flipped: link control % X ok %v", j, l.Info, l.InfoOK)
			}
		}
	}
	// two errors in one Hamming word are flagged, not passed on as valid
	f := append([]byte(nil), ref...)
	setBit(f, 410, !getBit(f, 410))
	setBit(f, 411, !getBit(f, 411))
	setBit(f, 600, !getBit(f, 600))
	setBit(f, 601, !getBit(f, 601))
	setBit(f, 788, !getBit(f, 788))
	setBit(f, 789, !getBit(f, 789))
	setBit(f, 978, !getBit(f, 978))
	setBit(f, 979, !getBit(f, 979))
	if l, _ := DecodeLDU(f); l.InfoOK && !bytes.Equal(l.Info, info) {
		t.Errorf("a broken link control passed as % X", l.Info)
	}
}
