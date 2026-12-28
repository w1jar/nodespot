package audio

const (
	concealMinLag = 40  // 5 ms: a shorter piece, repeated, would hum
	concealMaxLag = 160 // 20 ms
	concealMatch  = 160 // samples compared to find the piece to repeat
	concealSeam   = 16  // 2 ms: where a repeat runs into the next one
	concealJoin   = 40  // 5 ms: from the filled gap into the voice after it
	concealHist   = concealMatch + concealMaxLag

	// concealFade is how long a gap takes to fall silent: one lost frame is
	// filled, a long gap ends without a click.
	concealFade = 3 * FrameSamples
)

// Concealer fills the holes that lost or late frames leave in decoded speech.
// A frame of zeros in the middle of a word steps down and up again, which is
// heard as a pop. The Concealer goes on with the last pitch period of the
// speech instead, fading out over concealFade, and blends into the frame that
// comes after the hole. It adds no delay and leaves all other frames as they
// are. The zero value is ready. It is not safe for concurrent use.
type Concealer struct {
	hist [concealHist]int16 // the last samples played
	n    int                // how many of them there are

	open bool                   // in a hole: the next frame is blended in
	rep  [concealMaxLag]float64 // the piece that is repeated
	lag  int                    // its length
	at   int                    // the samples of it given so far
	step float64                // from the last sample played to where the piece starts
}

// Reset is for the start of another call: nothing of the last one is heard in
// it.
func (c *Concealer) Reset() { c.n, c.open = 0, false }

// Good takes a frame that is there. The first one after a hole is blended in.
func (c *Concealer) Good(f *Frame) {
	if c.open {
		c.open = false
		for i := range concealJoin {
			w := float64(i+1) / (concealJoin + 1)
			f[i] = int16(w*float64(f[i]) + (1-w)*c.next())
		}
	}
	c.keep(f)
}

// Cut says that the next frame does not follow on from the last one (it comes
// from another decoder), so it is blended in.
func (c *Concealer) Cut() { c.start() }

// Missing makes f the sound in place of a frame that is not there. It reports
// whether there is any: with false f is silence, as before a call's first
// frame and after the fade.
func (c *Concealer) Missing(f *Frame) bool {
	c.start()
	if c.n == 0 || c.at >= concealFade {
		*f = Frame{}
		return false
	}
	for i := range f {
		f[i] = int16(c.next())
	}
	c.keep(f)
	return true
}

// next is the next sample in a hole.
func (c *Concealer) next() float64 {
	if c.n == 0 || c.at >= concealFade {
		return 0
	}
	v := c.rep[c.at%c.lag]
	if c.at < concealSeam {
		v += c.step * float64(concealSeam-c.at) / (concealSeam + 1)
	}
	v *= 1 - float64(c.at)/concealFade
	c.at++
	return min(max(v, -32768), 32767)
}

// keep adds f to the samples played.
func (c *Concealer) keep(f *Frame) {
	copy(c.hist[:], c.hist[FrameSamples:])
	copy(c.hist[concealHist-FrameSamples:], f[:])
	c.n = min(c.n+FrameSamples, concealHist)
}

// start opens a hole after the samples played: it looks for the piece at
// their end that is most like what came before it (speech repeats at the
// pitch).
func (c *Concealer) start() {
	if c.open || c.n == 0 {
		return
	}
	c.open, c.at = true, 0
	h := c.hist[:]
	if c.n < concealHist {
		clear(h[:concealHist-c.n])
	}
	const end = concealHist
	c.lag = concealMaxLag
	best := 0.0
	for lag := concealMinLag; lag <= concealMaxLag; lag++ {
		var xy, yy float64
		for i := end - concealMatch; i < end; i++ {
			a, b := float64(h[i]), float64(h[i-lag])
			xy += a * b
			yy += b * b
		}
		if xy > 0 && yy > 0 && xy*xy/yy > best {
			best, c.lag = xy*xy/yy, lag
		}
	}
	for i := range c.lag {
		c.rep[i] = float64(h[end-c.lag+i])
	}
	// The end of the piece runs into what came before its start, so that it
	// can be repeated.
	for i := range concealSeam {
		w := float64(i+1) / (concealSeam + 1)
		k := c.lag - concealSeam + i
		if j := end - 2*c.lag + k; j >= 0 {
			c.rep[k] = (1-w)*c.rep[k] + w*float64(h[j])
		}
	}
	c.step = float64(h[end-1]) - float64(h[end-c.lag-1])
}
