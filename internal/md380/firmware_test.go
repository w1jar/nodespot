package md380

import (
	"errors"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/w1jar/ambe-server/internal/ambe2"
	"github.com/w1jar/ambe-server/internal/softchip"
)

// sound is a frame of something that goes from quiet tones to loud noise.
func sound(r *rand.Rand, n int) *softchip.PCM {
	pcm := new(softchip.PCM)
	loud := []float64{0, 300, 3000, 12000, 40000}[n/20%5]
	for i := range pcm {
		t := float64(n*len(pcm)+i) / 8000
		hz := 110 + 40*math.Sin(3*t)
		v := math.Sin(2*math.Pi*hz*t) + math.Sin(2*math.Pi*5*hz*t)/2 + math.Sin(2*math.Pi*13*hz*t)/4
		if n/100%2 != 0 {
			v = v/4 + r.NormFloat64()/2
		}
		pcm[i] = int16(min(max(loud*v, math.MinInt16), math.MaxInt16))
	}
	return pcm
}

// TestFirmware compares the firmware's vocoder in this program with
// md380-emu, frame by frame.
func TestFirmware(t *testing.T) {
	dir := real(t)
	fw, err := LoadFirmware(filepath.Join(dir, "md380-emu"))
	if err != nil {
		t.Fatal(err)
	}
	v, _, err := connect(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	// md380-emu has decoded silence until it answered, and what it decodes
	// later depends on how often: it makes its noise from one long series of
	// random numbers. So this begins with vocoders that have done that 0 to 9
	// times, and one of them must be like it all the way.
	decoders := make([]*Codec, 10)
	for i := range decoders {
		decoders[i] = fw.NewCodec()
		for range i {
			if _, err := decoders[i].Decode(ambe2.Silence); err != nil {
				t.Fatal(err)
			}
		}
	}
	c, other := fw.NewCodec(), fw.NewCodec()
	r := rand.New(rand.NewPCG(1, 2))
	for n := range 600 {
		pcm := sound(r, n)
		want, err := v.Encode(pcm)
		if err != nil {
			t.Fatal(err)
		}
		got, err := c.Encode(pcm)
		if err != nil || got != want {
			t.Fatalf("frame %d is coded as %x, not %x: %v", n, got, want, err)
		}
		if n >= 400 { // what no encoder makes
			for i := range want {
				want[i] = byte(r.Uint32())
			}
			want[6] &= 0x80
		}
		wantPCM, err := v.Decode(want)
		if err != nil {
			t.Fatal(err)
		}
		decoders = slices.DeleteFunc(decoders, func(c *Codec) bool {
			got, err := c.Decode(want)
			if err != nil {
				t.Fatal(err)
			}
			return *got != *wantPCM
		})
		if len(decoders) == 0 {
			t.Fatalf("frame %d, %x, is decoded wrongly", n, want)
		}
		if n%7 == 0 { // another vocoder has nothing to do with this one
			if _, err := other.Encode(sound(r, 77)); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestOtherFirmware(t *testing.T) {
	path := filepath.Join(t.TempDir(), "md380-emu")
	if _, err := LoadFirmware(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("%v", err)
	}
	if self, err := os.Executable(); err != nil {
		t.Error(err)
	} else if _, err := LoadFirmware(self); err != errFirmware {
		t.Errorf("%v", err)
	}
}
