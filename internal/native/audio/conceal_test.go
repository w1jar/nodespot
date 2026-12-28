package audio

import (
	"math"
	"testing"
)

// voiced is frame n of a vowel-like sound: a 130 Hz pitch with harmonics.
func voiced(n int) (f Frame) {
	for i := range f {
		t := float64(n*FrameSamples+i) / SampleRate
		var v float64
		for h := 1; h <= 8; h++ {
			v += math.Sin(2*math.Pi*130*float64(h)*t+float64(h*h)) / float64(h)
		}
		f[i] = int16(5000 * v)
	}
	return f
}

// jump is the largest step between two samples next to each other.
func jump(fs ...Frame) int {
	most, last := 0, int(fs[0][0])
	for _, f := range fs {
		for _, v := range f {
			most = max(most, int(math.Abs(float64(int(v)-last))))
			last = int(v)
		}
	}
	return most
}

func TestConcealer(t *testing.T) {
	var clean []Frame
	for n := range 30 {
		clean = append(clean, voiced(n))
	}
	limit := jump(clean...) * 5 / 4
	for name, lost := range map[string]func(n int) bool{
		"one frame":   func(n int) bool { return n == 10 },
		"two of four": func(n int) bool { return n == 10 || n == 12 },
		"a long gap":  func(n int) bool { return n >= 10 && n < 20 },
		"second":      func(n int) bool { return n == 1 },
	} {
		t.Run(name, func(t *testing.T) {
			var c Concealer
			var out, holes []Frame
			for n, f := range clean {
				if lost(n) {
					holes = append(holes, Frame{})
					sound := c.Missing(&f)
					if want := !(name == "a long gap" && n >= 13); sound != want {
						t.Errorf("frame %d: sound %v", n, sound)
					}
					if !sound && f != (Frame{}) {
						t.Errorf("frame %d is not silent", n)
					}
				} else {
					holes = append(holes, f)
					was := f
					c.Good(&f)
					if f != was && (n == 0 || !lost(n-1)) {
						t.Errorf("frame %d changed", n)
					}
					if [120]int16(f[40:]) != [120]int16(was[40:]) {
						t.Errorf("frame %d changed after the join", n)
					}
				}
				out = append(out, f)
			}
			if j := jump(out...); j > limit {
				t.Errorf("a step of %d, the speech has %d", j, jump(clean...))
			}
			if j := jump(holes...); name == "one frame" && j < limit {
				t.Errorf("the test shows nothing: silence steps by %d", j)
			}
		})
	}
}

// One lost frame of a steady vowel is hardly any different from the vowel.
func TestConcealerKeepsThePitch(t *testing.T) {
	var c Concealer
	for n := range 10 {
		f := voiced(n)
		c.Good(&f)
	}
	got, want := Frame{}, voiced(10)
	c.Missing(&got)
	var diff, sum float64
	for i := range got {
		d := float64(got[i]) - float64(want[i])
		diff, sum = diff+d*d, sum+float64(want[i])*float64(want[i])
	}
	if db := 10 * math.Log10(diff/sum); db > -10 {
		t.Errorf("the filled frame is off by %.1f dB", db)
	}
}

func TestConcealerStartsSilent(t *testing.T) {
	var c Concealer
	f := voiced(0)
	if c.Missing(&f) || f != (Frame{}) {
		t.Error("sound before the first frame")
	}
	f = voiced(1)
	c.Good(&f)
	if f != voiced(1) {
		t.Error("the first frame changed")
	}
	c.Reset()
	if c.Missing(&f) {
		t.Error("the last call is heard in the next")
	}
	// Full scale does not wrap around.
	c = Concealer{}
	for i := range f {
		f[i] = 32767
	}
	c.Good(&f)
	c.Missing(&f)
	for i, v := range f {
		if v < 0 {
			t.Fatalf("sample %d is %d", i, v)
		}
	}
	// Another decoder's first frame is blended in.
	c = Concealer{}
	f = voiced(9)
	c.Good(&f)
	c.Cut()
	g := voiced(3)
	for i := range g {
		g[i] = -g[i]
	}
	c.Good(&g)
	if j := jump(f, g); j > jump(voiced(9))*5/4 {
		t.Errorf("a step of %d into the other decoder", j)
	}
}
