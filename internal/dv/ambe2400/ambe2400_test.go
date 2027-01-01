// SPDX-License-Identifier: GPL-3.0-or-later

package ambe2400

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/binary"
	"io"
	"math"
	"math/rand/v2"
	"testing"

	"github.com/w1jar/nodespot/internal/dv/dstar"
)

// randomIndexes is a valid set of indexes, the special pitches included.
func randomIndexes(r *rand.Rand) (b indexes) {
	for i, ps := range fields {
		b[i] = r.IntN(1 << len(ps))
	}
	b[8] <<= 1
	return b
}

// voice is frame k of a vowel-like signal: harmonics of f0 Hz falling with
// frequency.
func voice(f0, level float64, k int) (p [160]int16) {
	for i := range p {
		t, s := float64(k*160+i)/8000, 0.0
		for h := 1; float64(h)*f0 < 3600; h++ {
			s += math.Sin(2*math.Pi*float64(h)*f0*t+float64(h*h)) / float64(h)
		}
		p[i] = int16(level * s)
	}
	return p
}

func rms(p []int16) float64 {
	s := 0.0
	for _, v := range p {
		s += float64(v) * float64(v)
	}
	return math.Sqrt(s / float64(len(p)))
}

func TestTables(t *testing.T) {
	for b0 := range pitches {
		n, sum := harmonicsOf(b0), 0
		for _, c := range blocks[n] {
			if c < 1 || c > maxBlock {
				t.Fatalf("%d harmonics: block of %d", n, c)
			}
			sum += int(c)
		}
		if sum != n {
			t.Errorf("%d harmonics: blocks hold %d", n, sum)
		}
		if n < 9 || n > maxHarm {
			t.Errorf("b0 %d: %d harmonics", b0, n)
		}
		if pitchOf(b0)*float64(n) >= .5 {
			t.Errorf("b0 %d: harmonic %d is above 4 kHz", b0, n)
		}
	}
	seen := map[int]bool{}
	for _, ps := range fields {
		for _, p := range ps {
			if p < 0 || p > 47 || seen[p] {
				t.Errorf("voice bit %d is out of range or used twice", p)
			}
			seen[p] = true
		}
	}
	if len(seen) != 48 {
		t.Errorf("%d voice bits", len(seen))
	}
}

func TestFrameRoundTrip(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 5000 {
		b := randomIndexes(r)
		f := pack(&b)
		if got, ok := unpack(&f); !ok || got != b {
			t.Fatalf("%v came back as %v, %v", b, got, ok)
		}
	}
}

// D-Star's silent frame comes from real encoders, so it checks the order of
// the bits, the mask and the parity against something not made here.
func TestSilentFrame(t *testing.T) {
	f := [FrameBytes]byte(dstar.NullAMBE)
	b, ok := unpack(&f)
	if !ok || b[0] != 124 {
		t.Fatalf("read as %v, %v", b, ok)
	}
	if got := pack(&b); got != f {
		t.Fatalf("packed as %x, want %x", got, f)
	}
}

// Up to three wrong bits in each protected word are corrected; four are
// noticed in c0.
func TestFrameErrors(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	flip := func(f *[FrameBytes]byte, at int) { f[at/8] ^= 0x80 >> (at % 8) }
	// The positions of c0 and c1; c1's last one is not read.
	var c0, both []int
	for g := range 12 {
		c0 = append(c0, 6*g, 6*g+1)
		both = append(both, 6*g, 6*g+1, 6*g+2)
		if g < 11 {
			both = append(both, 6*g+3)
		}
	}
	try := func(n int, at []int) (b, got indexes, ok bool) {
		b = randomIndexes(r)
		f := pack(&b)
		for _, k := range r.Perm(len(at))[:n] {
			flip(&f, at[k])
		}
		got, ok = unpack(&f)
		return
	}
	for range 2000 {
		for n := 1; n <= 3; n++ {
			if b, got, ok := try(n, both); !ok || got != b {
				t.Fatalf("%d errors: %v came back as %v, %v", n, b, got, ok)
			}
		}
		if _, _, ok := try(4, c0); ok {
			t.Fatal("four errors in c0 were not noticed")
		}
	}
	b := randomIndexes(r)
	f := pack(&b)
	flip(&f, 69) // c1's last bit: some senders do not fill it
	if got, ok := unpack(&f); !ok || got != b {
		t.Fatal("the last bit of c1 matters")
	}
	flip(&f, 0)
	flip(&f, 6)
	flip(&f, 2)
	flip(&f, 8)
	if got, ok := unpack(&f); !ok || got != b {
		t.Fatal("two errors in each word were not corrected")
	}
}

// A voiced sound comes back at its pitch, HeadroomDb under its level.
func TestVoice(t *testing.T) {
	for _, f0 := range []float64{70, 95, 130, 170, 210, 250} {
		for _, level := range []float64{300, 3000} {
			e, d := NewEncoder(), NewDecoder()
			var in, out []int16
			for k := range 60 {
				p := voice(f0, level, k)
				f := e.Encode(&p)
				q := d.Decode(&f)
				if k >= 20 {
					in, out = append(in, p[:]...), append(out, q[:]...)
				}
			}
			if db := 20*math.Log10(rms(out)/rms(in)) + HeadroomDb; math.Abs(db) > 3 {
				t.Errorf("%v Hz at %v: %+.1f dB", f0, level, db)
			}
			// The strongest lag of the autocorrelation near one period.
			best, lag := math.Inf(-1), 0
			for l := 20; l <= 130; l++ {
				if s := autocorr(out, l); s > best {
					best, lag = s, l
				}
			}
			// A multiple of the period does as well when it fits.
			per := float64(lag) * f0 / 8000
			if n := math.Round(per); n < 1 || math.Abs(per-n) > .08*n {
				t.Errorf("%v Hz at %v: period of %d samples", f0, level, lag)
			}
		}
	}
}

func autocorr(x []int16, lag int) (s float64) {
	for i := lag; i < len(x); i++ {
		s += float64(x[i]) * float64(x[i-lag])
	}
	return s / float64(len(x)-lag)
}

// Noise is sent unvoiced and keeps its level.
func TestNoise(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	e, d := NewEncoder(), NewDecoder()
	var in, out []int16
	unvoiced := 0
	for k := range 100 {
		var p [160]int16
		for i := range p {
			p[i] = int16(r.NormFloat64() * 1000)
		}
		f := e.Encode(&p)
		if b, _ := unpack(&f); b[1] == 0 {
			unvoiced++
		}
		q := d.Decode(&f)
		if k >= 10 {
			in, out = append(in, p[:]...), append(out, q[:]...)
		}
	}
	if unvoiced < 80 {
		t.Errorf("%d of 100 frames of noise are unvoiced", unvoiced)
	}
	if db := 20*math.Log10(rms(out)/rms(in)) + HeadroomDb; math.Abs(db) > 4 {
		t.Errorf("noise: %+.1f dB", db)
	}
}

func TestSilence(t *testing.T) {
	e, d := NewEncoder(), NewDecoder()
	for k := range 20 {
		p := voice(130, 3000, k)
		f := e.Encode(&p)
		d.Decode(&f)
	}
	var zero, q [160]int16
	for k := range 7 {
		f := e.Encode(&zero)
		if k > 1 && f != Silence {
			t.Fatalf("silence %d is coded as %x", k, f)
		}
		q = d.Decode(&f)
	}
	if r := rms(q[:]); r > 2 {
		t.Fatalf("silence plays at %.1f", r)
	}
	// Speech after it is whole again.
	var last [160]int16
	for k := range 10 {
		p := voice(130, 3000, k)
		f := e.Encode(&p)
		last = d.Decode(&f)
	}
	if r := rms(last[:]); r < 400 {
		t.Fatalf("speech after silence plays at %.0f", r)
	}
}

// Pitches 120 to 123 are speech, and 124 is unvoiced, as loud as its gain says.
// All of them pass their shape on to the next frame.
func TestLowestPitches(t *testing.T) {
	speech := indexes{40, 15, 30, 100, 50, 5, 5, 5, 4}
	for b0 := sent; b0 <= b0Silent; b0++ {
		d := NewDecoder()
		for range 10 {
			f := pack(&speech)
			d.Decode(&f)
		}
		low := speech
		low[0], low[1] = b0, 0
		f := pack(&low)
		var out []int16
		for range 3 {
			q := d.Decode(&f)
			out = append(out, q[:]...)
		}
		if r := rms(out[320:]); r < 50 {
			t.Errorf("b0 %d plays at %.0f", b0, r)
		}
		if d.h.l != harmonicsOf(b0) {
			t.Errorf("b0 %d: the shape was not kept", b0)
		}
	}
}

// What an AMBE-3000F chip plays for a frame sent over and over (2026-12-28):
// the amplitudes of the eight loudest harmonics.
func TestLikeTheChip(t *testing.T) {
	for _, c := range []struct {
		b    indexes
		want map[int]float64
	}{
		{indexes{0, 15, 52, 90, 11, 5, 1, 12, 12}, map[int]float64{2: 116, 3: 57, 4: 95, 5: 140, 6: 6318, 7: 784, 8: 41, 9: 80}},
		{indexes{20, 15, 52, 166, 101, 11, 8, 7, 6}, map[int]float64{1: 247, 2: 234, 3: 377, 4: 337, 5: 385, 6: 915, 10: 695, 11: 766}},
		{indexes{40, 15, 50, 160, 77, 5, 10, 5, 8}, map[int]float64{2: 181, 4: 224, 5: 1669, 7: 121, 9: 159, 14: 233, 15: 4664, 16: 605}},
		{indexes{60, 15, 47, 160, 70, 7, 14, 7, 6}, map[int]float64{2: 100, 4: 234, 5: 287, 9: 794, 12: 105, 19: 5639, 20: 1914, 21: 131}},
		{indexes{80, 15, 48, 155, 45, 7, 9, 3, 14}, map[int]float64{3: 223, 4: 209, 7: 814, 9: 963, 13: 379, 16: 1791, 17: 1301, 29: 1094}},
		{indexes{100, 15, 50, 170, 63, 9, 8, 9, 10}, map[int]float64{2: 3470, 3: 5097, 19: 212, 20: 319, 21: 248, 29: 537, 30: 603, 31: 482}},
		{indexes{0, 15, 55, 111, 41, 15, 1, 0, 10}, map[int]float64{1: 326, 2: 203, 3: 82, 5: 377, 6: 1737, 7: 1027, 8: 266, 9: 144}},
		{indexes{62, 15, 51, 165, 61, 13, 12, 6, 10}, map[int]float64{1: 539, 3: 117, 5: 1547, 6: 116, 13: 185, 14: 1826, 16: 267, 17: 274}},
	} {
		d, f := NewDecoder(), pack(&c.b)
		var out []int16
		for k := range 30 {
			q := d.Decode(&f)
			if k >= 25 {
				out = append(out, q[:]...)
			}
		}
		for h, want := range c.want {
			var re, im, sum float64
			for i, v := range out {
				w := 1 - math.Cos(2*math.Pi*(float64(i)+.5)/float64(len(out)))
				sn, cs := math.Sincos(2 * math.Pi * pitchOf(c.b[0]) * float64(h*i))
				re, im, sum = re+w*cs*float64(v), im+w*sn*float64(v), sum+w
			}
			got := 2 * math.Hypot(re, im) / sum * (1 << headroom)
			if db := 20 * math.Log10(got/want); math.Abs(db) > 1.5 {
				t.Errorf("%v: harmonic %d is %+.1f dB off", c.b, h, db)
			}
		}
	}
}

//go:embed testdata/speech.gz
var chipSpeech []byte

// The encoder chooses what an AMBE-3000F chip chooses for the same speech.
func TestEncodesLikeTheChip(t *testing.T) {
	z, err := gzip.NewReader(bytes.NewReader(chipSpeech))
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(z)
	if err != nil {
		t.Fatal(err)
	}
	n := len(data) / (FrameBytes + 320)
	frames, sound := data[:n*FrameBytes], data[n*FrameBytes:]
	e := NewEncoder()
	var voicing, both, pitch, gain int
	for k := range n {
		var pcm [160]int16
		for i := range pcm {
			pcm[i] = int16(binary.LittleEndian.Uint16(sound[320*k+2*i:]))
		}
		f, chip := e.Encode(&pcm), [FrameBytes]byte(frames[k*FrameBytes:])
		a, _ := unpack(&f)
		b, ok := unpack(&chip)
		if !ok {
			t.Fatalf("frame %d of the chip is damaged", k)
		}
		if (a[1] == 0) != (b[1] == 0) {
			voicing++
		} else if a[1] != 0 {
			both++
			if d := a[0] - b[0]; d < -3 || d > 3 { // 4.6 %
				pitch++
			}
		}
		if d := a[2] - b[2]; k > 0 && (d < -2 || d > 2) { // 2 dB
			gain++
		}
	}
	t.Logf("%d frames: %d not alike in being voiced; %d voiced, %d at another pitch; %d at another level", n, voicing, both, pitch, gain)
	if voicing > n/10 || both < n/3 || pitch > both/10 || gain > n/20 {
		t.Error("too many")
	}
}

// The encoder finds pitches over all of its range, and leaves the lowest ones
// out: other software plays them as silence.
func TestEncoderPitches(t *testing.T) {
	for f0 := 63.; f0 < 410; f0 *= 1.03 {
		e := NewEncoder()
		for k := range 12 {
			p := voice(f0, 2000, k)
			f := e.Encode(&p)
			b, _ := unpack(&f)
			if b[0] >= sent {
				t.Fatalf("%.0f Hz is sent as %d", f0, b[0])
			}
			want := max(f0, pitchOf(sent-1)*8000)
			if got := pitchOf(b[0]) * 8000; k >= 3 && (b[1] == 0 || math.Abs(got/want-1) > .025) {
				t.Errorf("%.0f Hz, frame %d: %.0f Hz, voicing %d", f0, k, got, b[1])
			}
		}
	}
}

// Speech at full scale has room for its peaks.
func TestHeadroom(t *testing.T) {
	e, d := NewEncoder(), NewDecoder()
	var peak int16
	for k := range 60 {
		p := voice(130, 9000, k)
		f := e.Encode(&p)
		for _, s := range d.Decode(&f) {
			peak = max(peak, s, -s)
		}
	}
	if peak < 2000 || peak > 20000 {
		t.Fatalf("the peak is %d", peak)
	}
}

// Bad frames repeat the last good one, and too many of them are silent.
func TestConcealment(t *testing.T) {
	b0 := indexes{b0Bad}
	marked := pack(&b0)
	broken := pack(&indexes{40, 15, 30, 100, 50, 5, 5, 5, 4})
	broken[0] ^= 0x82 // c0's bits at 0 and 6
	broken[1] ^= 0x08 // and at 12
	broken[2] ^= 0x20 // and at 18
	for name, bad := range map[string][FrameBytes]byte{"marked": marked, "broken": broken} {
		if b, ok := unpack(&bad); ok && b[0] != b0Bad {
			t.Fatalf("%s: a good frame", name)
		}
		e, d := NewEncoder(), NewDecoder()
		q := d.Decode(&bad)
		if r := rms(q[:]); r != 0 {
			t.Errorf("%s: a call that starts with it plays at %.0f", name, r)
		}
		for k := range 20 {
			p := voice(130, 3000, k)
			f := e.Encode(&p)
			q = d.Decode(&f)
		}
		good := rms(q[:])
		for k := range 6 {
			q = d.Decode(&bad)
			switch r := rms(q[:]); {
			case k < maxRepeats && r < good/2:
				t.Errorf("%s: bad frame %d plays at %.0f after %.0f", name, k, r, good)
			case k > maxRepeats && r > 1:
				t.Errorf("%s: bad frame %d plays at %.0f, not silent", name, k, r)
			}
		}
	}
}

// Any frame and any audio is taken.
func TestAnything(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	d, e := NewDecoder(), NewEncoder()
	for range 3000 {
		b := randomIndexes(r)
		f := pack(&b)
		d.Decode(&f)
		for i := range f {
			f[i] = byte(r.Uint32())
		}
		d.Decode(&f)
	}
	for k := range 400 {
		var p [160]int16
		for i := range p {
			switch k / 100 {
			case 0:
				p[i] = int16(r.Uint32())
			case 1:
				p[i] = math.MinInt16
			case 2:
				p[i] = int16(1-2*(i/20%2)*1) * math.MaxInt16 // a square wave
			case 3:
				p[i] = int16(r.IntN(3) - 1)
			}
		}
		f := e.Encode(&p)
		if _, ok := unpack(&f); !ok {
			t.Fatal("the encoder made a bad frame")
		}
	}
}

// Two coders do not share state, and a frame costs no memory.
func TestIndependentAndNoAllocs(t *testing.T) {
	alone, a, b := NewEncoder(), NewEncoder(), NewEncoder()
	da, dalone, db := NewDecoder(), NewDecoder(), NewDecoder()
	for k := range 30 {
		p, other := voice(130, 3000, k), voice(210, 900, k)
		want, got, fb := alone.Encode(&p), a.Encode(&p), b.Encode(&other)
		if want != got {
			t.Fatalf("frame %d depends on another encoder", k)
		}
		db.Decode(&fb)
		if dalone.Decode(&want) != da.Decode(&got) {
			t.Fatalf("frame %d depends on another decoder", k)
		}
	}
	p := voice(130, 3000, 30)
	if n := testing.AllocsPerRun(20, func() { f := a.Encode(&p); da.Decode(&f) }); n != 0 {
		t.Errorf("%v allocations a frame", n)
	}
}

func BenchmarkEncode(b *testing.B) {
	e := NewEncoder()
	p := voice(130, 3000, 0)
	for b.Loop() {
		e.Encode(&p)
	}
}

func BenchmarkDecode(b *testing.B) {
	e, d := NewEncoder(), NewDecoder()
	p := voice(130, 3000, 0)
	f := e.Encode(&p)
	for b.Loop() {
		d.Decode(&f)
	}
}

func TestBitErrors(t *testing.T) {
	f := Silence
	if n := BitErrors(f); n != 0 {
		t.Fatalf("a clean frame has %d", n)
	}
	// Bits 0 and 6 are c0's, bit 2 is c1's; bit 4 has no error correction.
	for _, c := range []struct{ bit, want int }{{0, 1}, {6, 2}, {2, 3}, {4, 3}} {
		f[c.bit/8] ^= 0x80 >> (c.bit % 8)
		if n := BitErrors(f); n != c.want {
			t.Errorf("with bit %d wrong: %d, want %d", c.bit, n, c.want)
		}
	}
}
