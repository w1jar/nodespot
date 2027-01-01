package iax2

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
)

// wideTone is frame i of a tone at 48 kHz.
func wideTone(hz float64, i int) *audio.Wide {
	w := new(audio.Wide)
	for k := range w {
		w[k] = int16(8000 * math.Sin(2*math.Pi*hz*float64(i*len(w)+k)/audio.WideRate))
	}
	return w
}

// level is the amplitude of the component at hz in x.
func level(x []int16, hz, rate float64) float64 {
	var re, im float64
	for i, v := range x {
		a := 2 * math.Pi * hz * float64(i) / rate
		re += float64(v) * math.Cos(a)
		im += float64(v) * math.Sin(a)
	}
	return 2 * math.Hypot(re, im) / float64(len(x))
}

func offer(t *testing.T, data []byte) (format, capability uint64, format32, cap32 uint32) {
	t.Helper()
	ies, err := ParseIEs(data)
	if err != nil {
		t.Fatal(err)
	}
	get := func(ie uint8) uint64 {
		b, ok := ies.Get(ie)
		if !ok || len(b) != 9 {
			t.Fatalf("no 64-bit element %d", ie)
		}
		var v uint64
		for _, c := range b[1:] {
			v = v<<8 | uint64(c)
		}
		return v
	}
	format32, _ = ies.U32(IEFormat)
	cap32, _ = ies.U32(IECapability)
	return get(IEFormat2), get(IECapability2), format32, cap32
}

// Opus is offered alone in the 64-bit elements: a node that puts ulaw first in
// its own list would pick ulaw if it were there too. The preferences and the
// 32-bit format are what Asterisk sends with Opus; the 32-bit capability keeps
// ulaw for nodes that know no others.
func TestNewOffersOpusAlone(t *testing.T) {
	for _, tc := range []struct {
		opus bool
		want uint64
		f32  uint32
		pref string
	}{
		{false, 4, 4, ""},
		{true, 1 << 34, 0, "f"},
	} {
		p := newFakePeer(t)
		ch := startDial(t, p, newFakeClock(), func(c *Config) { c.Opus = tc.opus })
		n := p.expect(TypeIAX, CmdNew)
		f, c, f32, c32 := offer(t, n.Data)
		if f != tc.want || c != tc.want || f32 != tc.f32 || c32 != 4 {
			t.Errorf("opus %v: format %#x capability %#x, 32-bit %#x %#x", tc.opus, f, c, f32, c32)
		}
		ies, _ := ParseIEs(n.Data)
		if got := ies.String(IECodecPrefs); got != tc.pref {
			t.Errorf("opus %v: preferences %q, want %q", tc.opus, got, tc.pref)
		}
		// A peer that takes ulaw gets ulaw, as before.
		p.acceptNew(n)
		call := answer(t, p, ch)
		if call.Wide() {
			t.Error("a ulaw call says it is wide")
		}
		if got := call.Answer(); got != "format 0x4" {
			t.Errorf("the answer is %q", got)
		}
	}
}

func TestSubclassOpus(t *testing.T) {
	b, err := (&FullFrame{Type: TypeVoice, Subclass: SubclassOpus}).Append(nil)
	if err != nil || b[11] != 0xa2 {
		t.Fatalf("encoded as %#x, %v", b, err)
	}
	f, _, err := Decode(b)
	if err != nil || f.Subclass != SubclassOpus {
		t.Fatalf("decoded as %v, %v", f, err)
	}
}

func opusCall(t *testing.T) (*Call, *fakePeer, *fakeClock) {
	t.Helper()
	p := newFakePeer(t)
	clk := newFakeClock()
	ch := startDial(t, p, clk, func(c *Config) { c.Opus = true })
	p.acceptNew(p.expect(TypeIAX, CmdNew))
	var ies IEs
	ies.AddU32(IEFormat, 0)
	ies.AddFormat2(IEFormat2, FormatOpus)
	p.sendIEs(CmdAccept, ies)
	p.send(TypeControl, CtlAnswer, nil)
	p.setAuto(true)
	r := waitDial(t, ch)
	if r.err != nil {
		t.Fatalf("dial: %v", r.err)
	}
	t.Cleanup(func() { go r.c.Hangup() })
	p.expectText(TextNewKey1)
	return r.c, p, clk
}

func TestOpusCallSends(t *testing.T) {
	c, p, clk := opusCall(t)
	if !c.Wide() {
		t.Fatal("the call is not wide")
	}
	// 6 kHz: more than an 8 kHz link can carry.
	for i := 0; i < 12; i++ {
		c.Send(audio.Sound{Wide: wideTone(6000, i)})
	}
	if err := c.Key(true); err != nil {
		t.Fatal(err)
	}
	full := p.expect(TypeVoice, SubclassOpus)
	rx, err := newOpusRx()
	if err != nil {
		t.Fatal(err)
	}
	if n := opusSamples(full.Data); n != audio.WideSamples {
		t.Fatalf("a packet of %d samples", n)
	}
	w, ok := rx.play(opusFrame(full.Data, 0))
	for i := 0; i < 10; i++ {
		clk.Advance(FrameDuration)
		w, ok = rx.play(opusFrame(p.expectMini().Data, 0))
		if !ok {
			t.Fatalf("mini frame %d does not decode", i)
		}
	}
	if l := level(w[:], 6000, audio.WideRate); l < 5000 || l > 11000 {
		t.Errorf("6 kHz arrives at %.0f, sent at 8000", l)
	}
}

func TestOpusCallReceives(t *testing.T) {
	c, p, clk := opusCall(t)
	tx, err := newOpusTx()
	if err != nil {
		t.Fatal(err)
	}
	send := func(i int) {
		b, err := tx.encode(audio.Sound{Wide: wideTone(6000, i)})
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			p.sendTS(TypeVoice, SubclassOpus, 1000, b)
		} else {
			p.mini(uint16(1000+20*i), b)
		}
	}
	for i := 0; i < 5; i++ {
		if i != 3 { // one packet lost: concealed
			send(i)
		}
	}
	p.sync()
	var got []audio.Sound
	for i := 0; i < 20 && len(got) < 5; i++ {
		clk.Advance(FrameDuration)
		p.sync()
		for len(c.Recv()) > 0 {
			got = append(got, <-c.Recv())
		}
	}
	if len(got) != 5 {
		t.Fatalf("%d frames, want 5", len(got))
	}
	for _, i := range []int{2, 3} {
		if got[i].Wide == nil {
			t.Fatalf("frame %d has no 48 kHz side", i)
		}
		if l := level(got[i].Wide[:], 6000, audio.WideRate); l < 2500 || l > 11000 {
			t.Errorf("frame %d: 6 kHz at %.0f", i, l)
		}
	}
	// The peer may send ulaw on this call too.
	p.sendTS(TypeVoice, FormatULaw, 9000, ulawOf(1000, FrameSamples))
	p.sync()
	for i := 0; i < 20 && len(c.Recv()) == 0; i++ {
		clk.Advance(FrameDuration)
		p.sync()
	}
	if len(c.Recv()) != 1 {
		t.Error("ulaw on an Opus call was not played")
	} else if s := <-c.Recv(); s.Wide != nil || s.PCM[0] < 900 {
		t.Errorf("ulaw on an Opus call: 48 kHz side %v, sample %d", s.Wide != nil, s.PCM[0])
	}
}

func TestOpusNotOfferedIsDropped(t *testing.T) {
	c, p, _ := simpleCall(t, nil)
	p.sendTS(TypeVoice, SubclassOpus, 1000, []byte{0xf8, 1, 2, 3})
	p.mini(1020, []byte{0xf8, 1, 2, 3}) // in the same format
	p.sync()
	waitStats(t, c, func(s Stats) bool { return s.Dropped == 2 && s.RxVoice == 0 })
}

func TestOpusSamples(t *testing.T) {
	for _, tc := range []struct {
		b    []byte
		want int
	}{
		{nil, 0},
		{[]byte{31 << 3}, 960},            // CELT 20 ms
		{[]byte{30 << 3}, 480},            // CELT 10 ms
		{[]byte{31<<3 | 1, 0}, 1920},      // two frames
		{[]byte{1 << 3}, 960},             // SILK 20 ms
		{[]byte{3 << 3}, 2880},            // SILK 60 ms
		{[]byte{15 << 3}, 960},            // hybrid 20 ms
		{[]byte{31<<3 | 3}, 0},            // no frame count
		{[]byte{31<<3 | 3, 3}, 2880},      // three frames
		{[]byte{31<<3 | 3, 0}, 0},         // none
		{[]byte{31<<3 | 3, 63}, 0},        // over 120 ms
		{[]byte{3<<3 | 2, 1, 2, 3}, 5760}, // 120 ms
	} {
		if got := opusSamples(tc.b); got != tc.want {
			t.Errorf("% x: %d samples, want %d", tc.b, got, tc.want)
		}
	}
}

func TestOpusRxBadPackets(t *testing.T) {
	rx, err := newOpusRx()
	if err != nil {
		t.Fatal(err)
	}
	// Garbage and losses, before and after a good packet, never panic and end
	// in silence.
	tx, _ := newOpusTx()
	w := wideTone(1000, 0)
	good, err := tx.encode(audio.Sound{Wide: w})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []packet{
		{wide: true}, opusFrame([]byte{31<<3 | 3, 3, 9}, 0), opusFrame(good, 0),
		opusFrame(good, 1), opusFrame(good[:3], 0), opusFrame([]byte{31 << 3}, 0),
	} {
		rx.play(p)
	}
	for i := 0; i < opusMaxLoss/audio.WideSamples; i++ {
		rx.play(packet{wide: true})
	}
	if w, ok := rx.play(packet{wide: true}); ok || w != (audio.Wide{}) {
		t.Error("still sound after a long gap")
	}
}

// TestOpusLink links two of our own ends over the real server: Opus when both
// sides have it, ulaw when one does not, and audio passes either way.
func TestOpusLink(t *testing.T) {
	for _, tc := range []struct {
		name           string
		caller, server bool
	}{
		{"both", true, true}, {"caller only", true, false}, {"server only", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := startServer(t, func(c *ServerConfig) { c.Call.Opus = tc.server })
			ctx, cancel := context.WithTimeout(context.Background(), waitLong)
			defer cancel()
			out, err := Dial(ctx, Config{LocalNode: "1999", RemoteNode: "2000", Addr: s.Addr(), Opus: tc.caller, DialTimeout: 5 * time.Second})
			if err != nil {
				t.Fatal(err)
			}
			defer out.Hangup()
			in := s.nextCall(t)
			defer in.Hangup()
			want := tc.caller && tc.server
			if out.Wide() != want || in.Wide() != want {
				t.Fatalf("wide: caller %v, server %v, want %v", out.Wide(), in.Wide(), want)
			}
			for _, d := range []struct{ from, to *Call }{{out, in}, {in, out}} {
				if err := d.from.Key(true); err != nil {
					t.Fatal(err)
				}
				// Both kinds of frame may be sent on any call.
				down := audio.NewDown()
				d.from.Send(audio.Sound{})
				for i := 0; i < 15; i++ {
					d.from.Send(down.Sound(wideTone(1000, i)))
				}
				best := 0.0
				for end := time.After(waitLong); best < 4000; {
					select {
					case s := <-d.to.Recv():
						if (s.Wide != nil) != want {
							t.Fatalf("48 kHz side %v, want %v", s.Wide != nil, want)
						}
						best = max(best, level(s.PCM[:], 1000, SampleRate))
					case <-end:
						t.Fatalf("the tone never arrived (%.0f)", best)
					}
				}
				if err := d.from.Key(false); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

// opusFrame is the entry for the given 20 ms of an Opus packet.
func opusFrame(data []byte, part int) packet {
	from := part * audio.WideSamples
	return packet{wide: true, opus: [2]opusPiece{{data, from}, {data, from + pieceSamples}}}
}

// long joins two 20 ms packets into one of 40 ms (RFC 6716, code 1).
func long(t *testing.T, a, b []byte) []byte {
	t.Helper()
	if a[0] != b[0] || a[0]&3 != 0 || len(a) != len(b) {
		t.Fatal("not two packets of one frame and size")
	}
	return append(append([]byte{a[0] | 1}, a[1:]...), b[1:]...)
}

// The first 20 ms of a 40 ms packet come too late: the rest is played, not
// what the packet before it had there.
func TestOpusLongPacketLate(t *testing.T) {
	tx, err := newOpusTx()
	if err != nil {
		t.Fatal(err)
	}
	enc := func(hz float64, i int) []byte {
		w := wideTone(hz, i)
		b, err := tx.encode(audio.Sound{Wide: w})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	jb := NewJitterBuffer(JitterConfig{MinDelay: 40 * time.Millisecond, MaxDelay: 40 * time.Millisecond}, halve)
	rx, err := newOpusRx()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(0, 0)
	put := func(ts int64, hz float64) {
		d := long(t, enc(hz, 0), enc(hz, 1))
		putOpus(jb, ts, d, opusSamples(d), now)
	}
	get := func() (audio.Wide, PlayStatus) {
		now = now.Add(FrameDuration)
		p, st := jb.Get(now)
		w, _ := rx.play(p)
		return w, st
	}
	put(0, 1000)
	get()
	get() // plays 0
	get() // 20
	put(80, 1000)
	if _, st := get(); st != PlayLoss { // 40 is not there yet
		t.Fatalf("status %d for the missing packet", st)
	}
	put(40, 6000)
	w, st := get() // 60
	if st != PlayFrame {
		t.Fatalf("status %d", st)
	}
	if got, old := level(w[:], 6000, audio.WideRate), level(w[:], 1000, audio.WideRate); got < 5000 || old > 1000 {
		t.Errorf("6 kHz at %.0f, the old 1 kHz at %.0f", got, old)
	}
	if s := jb.Stats(); s.Late != 1 || s.Lost != 1 {
		t.Errorf("stats %+v", s)
	}
}

// Packets of 10 ms are paired, in any order and with timestamps a little off;
// a lost one is concealed and its neighbour still played.
func TestOpusShortPackets(t *testing.T) {
	now := time.Unix(0, 0)
	jb := NewJitterBuffer(JitterConfig{}, halve)
	rx, err := newOpusRx()
	if err != nil {
		t.Fatal(err)
	}
	var data [6][]byte
	entries := 0
	for _, i := range []int{0, 1, 3, 2, 5} { // 4 is lost
		data[i] = []byte{30 << 3, 0xff, 0xfe}
		entries += putOpus(jb, int64(1013+10*i+i%2), data[i], opusSamples(data[i]), now)
	}
	if entries != 3 {
		t.Fatalf("%d entries, want 3", entries)
	}
	for i := 0; i < 3; i++ {
		p, st := jb.Get(now.Add(time.Second))
		if st != PlayFrame || !p.wide {
			t.Fatalf("entry %d: status %d", i, st)
		}
		for k, piece := range p.opus {
			want := data[2*i+k]
			if len(piece.data) != len(want) || len(want) > 0 && &piece.data[0] != &want[0] {
				t.Errorf("entry %d has the wrong packet in half %d", i, k)
			}
		}
		if _, ok := rx.play(p); ok != (i < 2) {
			t.Errorf("entry %d: decoded %v", i, ok)
		}
	}
}

// A long gap dies away instead of holding its level, then is silent.
func TestOpusGapFades(t *testing.T) {
	tx, err := newOpusTx()
	if err != nil {
		t.Fatal(err)
	}
	rx, err := newOpusRx()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		w := wideTone(1000, i)
		b, err := tx.encode(audio.Sound{Wide: w})
		if err != nil {
			t.Fatal(err)
		}
		rx.play(opusFrame(b, 0))
	}
	var l []float64
	for i := 0; i < 6; i++ {
		w, _ := rx.play(packet{wide: true})
		l = append(l, level(w[:], 1000, audio.WideRate))
	}
	if l[0] < 4000 || l[4] > l[0]/3 || l[5] != 0 {
		t.Errorf("levels of the lost frames: %.0f", l)
	}
}
