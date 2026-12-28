package ambe3000

import (
	"bytes"
	"context"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/dv/vocoder/ambe3000/emu"
)

var _ vocoder.AMBE = (*Client)(nil)

func TestPacketParity(t *testing.T) {
	if got, want := controlPacket(fieldReset), []byte{0x61, 0x00, 0x03, 0x00, 0x33, 0x2F, 0x1F}; !bytes.Equal(got, want) {
		t.Fatalf("reset %x, want %x", got, want)
	}
	b, err := payload([]byte{0x61, 0x00, 0x03, 0x00, 0x39, 0x2F, 0x15})
	if err != nil || !bytes.Equal(b, []byte{0x39}) {
		t.Fatalf("ready with parity: %x %v", b, err)
	}
	b, err = payload([]byte{0x61, 0x00, 0x01, 0x00, 0x39})
	if err != nil || !bytes.Equal(b, []byte{0x39}) {
		t.Fatalf("ready without parity: %x %v", b, err)
	}
}

// TestPayloadFieldLengths: the field's own length says where a parity field
// would start, so a damaged packet is refused and a voice frame that ends in
// what looks like a parity field (0x2F and its XOR) is taken whole.
func TestPayloadFieldLengths(t *testing.T) {
	data := [9]byte{1, 2, 3, 4, 5, 6, 7, 8, 9}
	good := packet(typeChannel, append([]byte{fieldChanD, bits72}, data[:]...)...)
	if f, err := parseChannel(good); err != nil || f != data {
		t.Fatalf("channel with parity: %x %v", f, err)
	}
	// Channel data damaged on the way: the parity no longer matches.
	bad := bytes.Clone(good)
	bad[7] ^= 0x10
	if f, err := parseChannel(bad); !errors.Is(err, errParity) {
		t.Fatalf("damaged channel data taken: %x %v", f, err)
	}
	// A refused rate change whose status was damaged to 0 (success).
	refused := packet(typeControl, fieldRateP, 1)
	if b, err := payload(refused); err != nil || !bytes.Equal(b, []byte{fieldRateP, 1}) {
		t.Fatalf("refusal: %x %v", b, err)
	}
	refused[5] = 0
	if b, err := payload(refused); !errors.Is(err, errParity) {
		t.Fatalf("damaged refusal taken: %x %v", b, err)
	}
	// No parity field (parity mode off), the frame's last two bytes 0x2F
	// and the XOR of the bytes before: a parity field to the eye.
	free := []byte{startByte, 0x00, 0x0B, typeChannel, fieldChanD, bits72, 0x11, 0x22, 0x33, 0x44, 0x55, 0x66, 0x77, fieldParity, 0}
	var x byte
	for _, b := range free[1 : len(free)-1] {
		x ^= b
	}
	free[len(free)-1] = x
	want := [9]byte(free[6:15])
	if f, err := parseChannel(free); err != nil || f != want {
		t.Fatalf("parity-free frame ending in %x: %x %v", free[len(free)-2:], f, err)
	}
	// Speech, with and without parity.
	pcm := emu.PCMFor(dmr.AMBE{1, 2, 3, 4, 5, 6, 0x80})
	sp := make([]byte, 0, 2+2*len(pcm))
	sp = append(sp, fieldSpchD, vocoder.PCMSamples)
	for _, v := range pcm {
		sp = append(sp, byte(uint16(v)>>8), byte(v))
	}
	withP := packet(typeSpeech, sp...)
	noP := append([]byte{startByte, byte(len(sp) >> 8), byte(len(sp)), typeSpeech}, sp...)
	for name, p := range map[string][]byte{"with parity": withP, "without": noP} {
		if got, err := parseSpeech(p); err != nil || got != pcm {
			t.Fatalf("speech %s: %v", name, err)
		}
	}
	// Cut short, something after the field, a length that is not the
	// packet's.
	short := []byte{startByte, 0x00, 0x0A, typeChannel, fieldChanD, bits72, 1, 2, 3, 4, 5, 6, 7, 8}
	extra := []byte{startByte, 0x00, 0x0C, typeChannel, fieldChanD, bits72, 1, 2, 3, 4, 5, 6, 7, 8, 9, 0x00}
	lenOff := bytes.Clone(good)
	lenOff[2]++
	for name, p := range map[string][]byte{"cut short": short, "a byte after": extra, "wrong length": lenOff} {
		if b, err := payload(p); err == nil {
			t.Errorf("%s: taken as %x", name, b)
		}
	}
}

func TestSplitter(t *testing.T) {
	var s splitter
	a := controlPacket(fieldReady)
	b := controlPacket(fieldProdID, 'X', 0)
	stream := append([]byte{0x00, 0x13}, a...)
	stream = append(stream, b...)
	var got [][]byte
	for i := range stream { // one byte at a time
		got = append(got, s.feed(stream[i:i+1])...)
	}
	if len(got) != 2 || !bytes.Equal(got[0], a) || !bytes.Equal(got[1], b) {
		t.Fatalf("got %x", got)
	}
}

func startUDP(t *testing.T) (*emu.Chip, string) {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	chip := &emu.Chip{}
	go chip.ServeUDP(pc)
	return chip, pc.LocalAddr().String()
}

func pcmOf(seed int) *[vocoder.PCMSamples]int16 {
	var pcm [vocoder.PCMSamples]int16
	for i := range pcm {
		pcm[i] = int16(seed*31 + i*7 - 500)
	}
	return &pcm
}

func frameOf(seed int) [vocoder.AMBEBytes]byte {
	return [vocoder.AMBEBytes]byte(emu.FrameFor(pcmOf(seed)[:]))
}

// checkFrames encodes and decodes on c and checks the emulator's answers.
func checkFrames(t *testing.T, c *Client, seed int) {
	t.Helper()
	ctx := context.Background()
	wctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := c.WaitReady(wctx); err != nil {
		t.Fatal("not ready:", err)
	}
	pcm := pcmOf(seed)
	f, err := c.Encode(ctx, pcm)
	if err != nil || f != frameOf(seed) {
		t.Fatalf("encode %d: %x %v, want %x", seed, f, err, frameOf(seed))
	}
	got, err := c.Decode(ctx, f)
	if err != nil || got != emu.PCMFor(dmr.AMBE(f)) {
		t.Fatalf("decode %d: %v", seed, err)
	}
}

func TestServer(t *testing.T) {
	chip, addr := startUDP(t)
	c := New(Config{Server: addr})
	defer c.Close()
	for i := 0; i < 5; i++ {
		checkFrames(t, c, i)
	}
	if info := c.Info(); info.ProdID != "AMBE3000R" || info.Version == "" {
		t.Errorf("info %+v", info)
	}
	if chip.Resets.Load() != 1 {
		t.Errorf("%d resets", chip.Resets.Load())
	}
	if s := c.Stats(); s.Frames != 10 || s.Timeouts != 0 || s.Down {
		t.Errorf("stats %+v", s)
	}
	chip.NoParity.Store(true)
	checkFrames(t, c, 9)
}

// An encode and a decode run at once on the one chip.
func TestFullDuplex(t *testing.T) {
	_, addr := startUDP(t)
	c := New(Config{Server: addr})
	defer c.Close()
	if err := c.WaitReady(context.Background()); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, enc := range []bool{true, false} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				if enc {
					if f, err := c.Encode(context.Background(), pcmOf(i)); err != nil || f != frameOf(i) {
						errs <- errors.New("encode mismatch")
						return
					}
				} else {
					f := frameOf(i)
					if p, err := c.Decode(context.Background(), f); err != nil || p != emu.PCMFor(dmr.AMBE(f)) {
						errs <- errors.New("decode mismatch")
						return
					}
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

// An answer that comes after its request gave up is not taken for the next
// request's.
func TestLateAnswer(t *testing.T) {
	chip, addr := startUDP(t)
	c := New(Config{Server: addr, Timeout: 40 * time.Millisecond})
	defer c.Close()
	checkFrames(t, c, 1)
	chip.Delay.Store(int64(80 * time.Millisecond))
	f, err := c.Encode(context.Background(), pcmOf(2))
	if err != nil || f != vocoder.SilenceAMBE {
		t.Fatalf("late encode: %x %v", f, err)
	}
	if _, err := c.Decode(context.Background(), frameOf(2)); !errors.Is(err, vocoder.ErrTimeout) {
		t.Fatalf("late decode: %v", err)
	}
	chip.Delay.Store(0)
	time.Sleep(120 * time.Millisecond) // the late answers arrive
	checkFrames(t, c, 3)
}

// A chip that stops answering is reopened (reset) after a few frames, is down
// when the reset is not answered, and is up again when it answers.
func TestDownAndBack(t *testing.T) {
	chip, addr := startUDP(t)
	c := New(Config{Server: addr, Timeout: 5 * time.Millisecond})
	var downs, ups atomic.Int32
	c.OnChange = func(d bool) {
		if d {
			downs.Add(1)
		} else {
			ups.Add(1)
		}
	}
	ready := make(chan struct{}, 8)
	c.OnReady = func() { ready <- struct{}{} }
	defer c.Close()
	checkFrames(t, c, 1)
	select {
	case <-ready: // the first link too, which was never down
	case <-time.After(time.Second):
		t.Fatal("OnReady not called")
	}
	chip.Silent.Store(true)
	for i := 0; i < reopenAfter+1; i++ {
		_, _ = c.Decode(context.Background(), frameOf(i))
	}
	if err := c.WaitReady(context.Background()); !errors.Is(err, ErrDown) {
		t.Fatalf("ready while silent: %v", err)
	}
	if !c.Stats().Down || downs.Load() != 1 {
		t.Fatalf("not down: %+v, %d", c.Stats(), downs.Load())
	}
	start := time.Now()
	if _, err := c.Decode(context.Background(), frameOf(1)); err == nil || time.Since(start) > 50*time.Millisecond {
		t.Fatalf("while down: %v after %v", err, time.Since(start))
	}
	chip.Silent.Store(false)
	time.Sleep(downBackoff + 50*time.Millisecond)
	c.Reconfigure(Config{Server: addr, Timeout: time.Second})
	checkFrames(t, c, 4)
	if c.Stats().Down || ups.Load() != 1 {
		t.Fatalf("not up: %+v, %d", c.Stats(), ups.Load())
	}
	if chip.Resets.Load() < 2 {
		t.Errorf("not reset again: %d", chip.Resets.Load())
	}
}

// With nothing answering, frames fail at once (silence) and the vocoder
// goes down when the setup fails.
func TestNoServer(t *testing.T) {
	pc, _ := net.ListenPacket("udp", "127.0.0.1:0")
	addr := pc.LocalAddr().String()
	pc.Close()
	c := New(Config{Server: addr, Timeout: 10 * time.Millisecond})
	var downs atomic.Int32
	c.OnChange = func(d bool) {
		if d {
			downs.Add(1)
		}
	}
	defer c.Close()
	start := time.Now()
	f, err := c.Encode(context.Background(), pcmOf(1))
	if !errors.Is(err, ErrStarting) || f != vocoder.SilenceAMBE || time.Since(start) > 50*time.Millisecond {
		t.Fatalf("first frame: %x %v after %v", f, err, time.Since(start))
	}
	if err := c.WaitReady(context.Background()); !errors.Is(err, ErrDown) {
		t.Fatal("ready without a server:", err)
	}
	if !c.Stats().Down || downs.Load() != 1 {
		t.Fatalf("not down: %+v", c.Stats())
	}
}

// A closed client opens nothing again.
func TestClosed(t *testing.T) {
	chip, addr := startUDP(t)
	c := New(Config{Server: addr})
	checkFrames(t, c, 1)
	c.Close()
	if _, err := c.Encode(context.Background(), pcmOf(2)); !errors.Is(err, errClosed) {
		t.Fatalf("encode after Close: %v", err)
	}
	if err := c.WaitReady(context.Background()); !errors.Is(err, errClosed) {
		t.Fatalf("WaitReady after Close: %v", err)
	}
	time.Sleep(50 * time.Millisecond)
	if chip.Resets.Load() != 1 {
		t.Fatalf("%d resets", chip.Resets.Load())
	}
}

// TestLostAnswer: an answer lost on the way (a dropped datagram) costs its
// own frame and nothing else: the next one goes out at once, on the same
// link, and is answered with its own.
func TestLostAnswer(t *testing.T) {
	chip, addr := startUDP(t)
	c := New(Config{Server: addr, Timeout: 40 * time.Millisecond})
	defer c.Close()
	checkFrames(t, c, 1)
	ctx := context.Background()
	chip.Drop.Store(2) // one encode's answer and one decode's
	if f, err := c.Encode(ctx, pcmOf(2)); err != nil || f != vocoder.SilenceAMBE {
		t.Fatalf("lost encode: %x %v", f, err)
	}
	if _, err := c.Decode(ctx, frameOf(2)); !errors.Is(err, vocoder.ErrTimeout) {
		t.Fatalf("lost decode: %v", err)
	}
	for k := 3; k < 8; k++ {
		checkFrames(t, c, k)
	}
	if n := chip.Resets.Load(); n != 1 {
		t.Fatalf("resets = %d, want 1", n)
	}
}

// An answer lost at the DMR rate, then a D-Star frame: the lost one may
// still come, so the D-Star frames wait for lateFor and then for a new link.
func TestLostAnswerThenOtherCodec(t *testing.T) {
	chip, addr := startUDP(t)
	c := New(Config{Server: addr, Timeout: 40 * time.Millisecond})
	defer c.Close()
	checkFrames(t, c, 1)
	ctx := context.Background()
	chip.Drop.Store(1)
	if _, err := c.Decode(ctx, frameOf(2)); !errors.Is(err, vocoder.ErrTimeout) {
		t.Fatalf("lost decode: %v", err)
	}
	checkFrames(t, c, 3) // DMR goes on
	sent := chip.Decodes.Load()
	if _, err := c.DecodeDStar(ctx, dstarFrameOf(4)); !errors.Is(err, vocoder.ErrTimeout) || chip.Decodes.Load() != sent {
		t.Fatalf("D-Star while a DMR answer is owed: %v, sent %d", err, chip.Decodes.Load()-sent)
	}
	time.Sleep(lateFor)
	if _, err := c.DecodeDStar(ctx, dstarFrameOf(4)); !errors.Is(err, vocoder.ErrTimeout) || chip.Decodes.Load() != sent {
		t.Fatalf("D-Star once it is overdue: %v, sent %d", err, chip.Decodes.Load()-sent)
	}
	if err := c.WaitReady(ctx); err != nil {
		t.Fatal(err)
	}
	checkDStar(t, c, 5)
	if n := chip.Resets.Load(); n != 2 {
		t.Fatalf("resets = %d, want 2 (one reopen)", n)
	}
}

// A DMR encode whose answer comes after the timeout, then at once a D-Star
// encode: the late DMR answer is never taken for the D-Star frame (the two
// are answered alike), and the D-Star frame's own answer is not thrown away
// in its place. The encode right after either fails or is answered right;
// the next one, once the late answer came, is answered right.
func TestLateAnswerNotTakenAcrossCodecs(t *testing.T) {
	chip, addr := startUDP(t)
	c := New(Config{Server: addr}) // the default 100 ms timeout
	defer c.Close()
	checkFrames(t, c, 1)
	ctx := context.Background()
	chip.DelayNext.Store(int64(150 * time.Millisecond))
	if f, err := c.Encode(ctx, pcmOf(2)); err != nil || f != vocoder.SilenceAMBE {
		t.Fatalf("late DMR encode: %x %v", f, err)
	}
	dmrLate := dmr.EncodeAMBE(emu.FrameFor(pcmOf(2)[:]))
	f, err := c.EncodeDStar(ctx, pcmOf(3))
	switch {
	case err == nil && f == [vocoder.DStarBytes]byte(dmrLate):
		t.Fatalf("the late DMR answer was taken for the D-Star frame: %x", f)
	case err == nil && f != emu.DStarFrameFor(pcmOf(3)[:]):
		t.Fatalf("D-Star encode right after: %x, want %x", f, emu.DStarFrameFor(pcmOf(3)[:]))
	case err != nil && !errors.Is(err, vocoder.ErrTimeout):
		t.Fatalf("D-Star encode right after: %v", err)
	}
	time.Sleep(200 * time.Millisecond) // the late answer comes
	for k := 4; k < 8; k++ {
		f, err := c.EncodeDStar(ctx, pcmOf(k))
		if err != nil || f != emu.DStarFrameFor(pcmOf(k)[:]) {
			t.Fatalf("D-Star encode %d: %x %v, want %x", k, f, err, emu.DStarFrameFor(pcmOf(k)[:]))
		}
	}
	if n := chip.Resets.Load(); n != 1 {
		t.Fatalf("resets = %d, want 1", n)
	}
}

// callOf runs a call of n frames through c's decoder as the node does: a
// frame every 20 ms into a queue of 64, from which one at a time is decoded.
// at is called before frame k comes. It returns, for each frame, how far
// from its own the samples it got were (0: its own, -1: those of the frame
// before), or noSamples.
func callOf(t *testing.T, c *Client, n int, at func(k int)) []int {
	t.Helper()
	queue := make(chan int, 64)
	go func() {
		defer close(queue)
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		for k := range n {
			<-tick.C
			at(k)
			select {
			case queue <- k:
			default:
				t.Errorf("frame %d: the queue is full", k)
			}
		}
	}()
	got := make([]int, n)
	for k := range queue {
		pcm, err := c.Decode(context.Background(), frameOf(k))
		got[k] = noSamples
		if err != nil {
			continue
		}
		for off := 0; off > -20 && k+off >= 0; off-- {
			if pcm == emu.PCMFor(dmr.AMBE(frameOf(k+off))) {
				got[k] = off
				break
			}
		}
		if got[k] == noSamples {
			t.Errorf("frame %d got samples of no frame shortly before it", k)
		}
	}
	return got
}

const noSamples = 1

// In a call over Wi-Fi an answer that is lost costs one frame, one that is a
// little late none, and answers that come later cost the frames given up on
// while they were awaited. The
// link stays open, and soon after every frame gets its own samples again.
func TestCallOverWiFi(t *testing.T) {
	const at, n = 40, 90
	for _, tc := range []struct {
		name  string
		line  time.Duration
		fault func(*emu.Chip)
		lost  int // frames without samples, at most
		heals int // frames after the fault until each gets its own, at most
	}{
		{"lost", 13 * time.Millisecond, func(c *emu.Chip) { c.Drop.Store(1) }, 1, 10},
		{"three lost", 13 * time.Millisecond, func(c *emu.Chip) { c.Drop.Store(3) }, 3, 35},
		{"60 ms late", 13 * time.Millisecond, func(c *emu.Chip) { c.Stall(60 * time.Millisecond) }, 0, 0},
		{"100 ms late", 13 * time.Millisecond, func(c *emu.Chip) { c.Stall(100 * time.Millisecond) }, 1, 20},
		{"220 ms late", 13 * time.Millisecond, func(c *emu.Chip) { c.Stall(220 * time.Millisecond) }, 3, 40},
		{"on a fast line, lost", time.Millisecond, func(c *emu.Chip) { c.Drop.Store(1) }, 1, 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			chip, addr := startUDP(t)
			c := New(Config{Server: addr})
			defer c.Close()
			checkFrames(t, c, 1)
			chip.Line.Store(int64(tc.line))
			got := callOf(t, c, n, func(k int) {
				if k == at {
					tc.fault(chip)
				}
			})
			lost, last := 0, 0
			for k, off := range got {
				if off == noSamples {
					lost++
				}
				if off != 0 {
					last = k
				}
				if off < -4 {
					t.Errorf("frame %d got the samples of the one %d before", k, -off)
				}
			}
			t.Logf("%d lost, own samples again after %d: %v", lost, last-at, got[at-2:])
			if lost > tc.lost || lost == 0 && tc.lost > 0 {
				t.Errorf("%d frames lost, want %d at most, and one if any", lost, tc.lost)
			}
			if last-at > tc.heals {
				t.Errorf("frame %d still did not get its own samples", last)
			}
			if r := chip.Resets.Load(); r != 1 {
				t.Errorf("%d resets, want 1 (the link stays open)", r)
			}
			if c.Stats().Down {
				t.Error("down")
			}
		})
	}
}

// The client waits less for a lost answer once it knows how long answers
// take, but never longer than its timeout.
func TestPatience(t *testing.T) {
	w := waiter{least: minPatience}
	const limit = 100 * time.Millisecond
	if d := w.patience(limit); d != limit {
		t.Fatalf("before an answer: %v", d)
	}
	for range measured {
		w.took(13 * time.Millisecond)
	}
	if d := w.patience(limit); d != minPatience {
		t.Fatalf("steady answers after 13 ms: %v", d)
	}
	if d := w.patience(20 * time.Millisecond); d != 20*time.Millisecond {
		t.Fatalf("over the timeout: %v", d)
	}
	w.ask(rateIsDMR)
	w.giveUp()
	if d := w.patience(limit); d != limit {
		t.Fatalf("after one given up on: %v", d)
	}
	for i := range 40 {
		w.took(time.Duration(40+i%2*20) * time.Millisecond)
	}
	if d := w.patience(limit); d <= 60*time.Millisecond || d > limit {
		t.Fatalf("answers after 40 or 60 ms: %v", d)
	}
}

// TestVeryLateAnswerNotTaken: a DMR answer that comes even after lateFor is
// never taken for a D-Star frame's, however busy the link is when it comes:
// by then the link it would come on is closed.
func TestVeryLateAnswerNotTaken(t *testing.T) {
	chip, addr := startUDP(t)
	c := New(Config{Server: addr}) // the default 100 ms timeout
	defer c.Close()
	checkFrames(t, c, 1)
	ctx := context.Background()
	late := 3 * lateFor
	chip.DelayNext.Store(int64(late))
	start := time.Now()
	if f, err := c.Encode(ctx, pcmOf(2)); err != nil || f != vocoder.SilenceAMBE {
		t.Fatalf("late DMR encode: %x %v", f, err)
	}
	// Frames back to back, so that one waits when the late answer comes,
	// until well after it came.
	ok := 0
	for i := 0; time.Since(start) < late+200*time.Millisecond; i++ {
		k := 3 + i%250 // the emulator's frames repeat every 256 seeds
		f, err := c.EncodeDStar(ctx, pcmOf(k))
		if err != nil {
			time.Sleep(time.Millisecond)
			continue
		}
		if f != emu.DStarFrameFor(pcmOf(k)[:]) {
			t.Fatalf("frame %d: %x, want %x", k, f, emu.DStarFrameFor(pcmOf(k)[:]))
		}
		ok++
	}
	if ok == 0 {
		t.Fatal("no frame answered after the late one")
	}
	if n := chip.Resets.Load(); n != 2 {
		t.Fatalf("resets = %d, want 2 (one reopen)", n)
	}
}

// downBySilence puts c down the way a pulled chip does: frames go
// unanswered until the link is reopened, and the reset is not answered.
func downBySilence(t *testing.T, c *Client, chip *emu.Chip) {
	t.Helper()
	chip.Silent.Store(true)
	for i := 0; i < reopenAfter; i++ {
		_, _ = c.Decode(context.Background(), frameOf(i))
	}
	if err := c.WaitReady(context.Background()); !errors.Is(err, ErrDown) {
		t.Fatalf("ready while silent: %v", err)
	}
	if !c.Stats().Down {
		t.Fatal("not down")
	}
}

// TestRecoversWithoutFrames: a chip that comes back after a failed reopen
// is found again with no frame sent (a node whose only use of the chip is a
// PTT, refused while down), and failed tries log one line.
func TestRecoversWithoutFrames(t *testing.T) {
	chip, addr := startUDP(t)
	c := New(Config{Server: addr, Timeout: 5 * time.Millisecond})
	var mu sync.Mutex
	var fails int
	c.Log = func(msg string, _ ...any) {
		if msg == "AMBE vocoder failed to start" {
			mu.Lock()
			fails++
			mu.Unlock()
		}
	}
	var ups atomic.Int32
	c.OnChange = func(d bool) {
		if !d {
			ups.Add(1)
		}
	}
	defer c.Close()
	checkFrames(t, c, 1)
	downBySilence(t, c, chip)
	c.mu.Lock()
	tries := c.tries
	c.mu.Unlock()
	// One try on its own while the chip is still missing...
	deadline := time.Now().Add(4 * time.Second)
	for {
		c.mu.Lock()
		n, opening := c.tries, c.opening
		c.mu.Unlock()
		if n > tries && !opening {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no try while down and idle")
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	if fails != 1 {
		t.Errorf("%d lines for failed tries, want 1", fails)
	}
	mu.Unlock()
	// ...and the chip back: up again with no frame.
	frames, resets := c.Stats().Frames, chip.Resets.Load()
	chip.Silent.Store(false)
	deadline = time.Now().Add(recoverMax / 2)
	for c.Stats().Down {
		if time.Now().After(deadline) {
			t.Fatalf("still down %v after the chip came back", recoverMax/2)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if ups.Load() != 1 || chip.Resets.Load() <= resets || c.Stats().Frames != frames {
		t.Fatalf("ups %d, resets %d -> %d, frames %d -> %d", ups.Load(), resets, chip.Resets.Load(), frames, c.Stats().Frames)
	}
	checkFrames(t, c, 2)
}

// TestRecoverStopsOnClose: nothing is tried after Close.
func TestRecoverStopsOnClose(t *testing.T) {
	chip, addr := startUDP(t)
	c := New(Config{Server: addr, Timeout: 5 * time.Millisecond})
	checkFrames(t, c, 1)
	downBySilence(t, c, chip)
	c.Close()
	chip.Silent.Store(false)
	resets := chip.Resets.Load()
	time.Sleep(downBackoff + 2*recoverPoll)
	if chip.Resets.Load() != resets {
		t.Fatalf("reset after Close: %d -> %d", resets, chip.Resets.Load())
	}
}

// Codex follow-up finding: an answer with a damaged parity cleared the
// failure counts before it was read, so damage that went on never put the
// vocoder down (30 damaged answers: Frames 30, Down false, one reset). A
// damaged answer now fails as a lost one does: a few cost only their
// frames; more reopen the link every reopenAfter frames, put the vocoder
// down after DownAfter, and then reset it no faster than the backoff.
func TestDamagedAnswers(t *testing.T) {
	chip, addr := startUDP(t)
	c := New(Config{Server: addr})
	var downs atomic.Int32
	c.OnChange = func(d bool) {
		if d {
			downs.Add(1)
		}
	}
	defer c.Close()
	ctx := context.Background()
	checkFrames(t, c, 1)

	chip.BadParityNext.Store(2)
	for i := 0; i < 2; i++ {
		if _, err := c.Decode(ctx, frameOf(i)); !errors.Is(err, errParity) {
			t.Fatalf("damaged answer %d: %v", i, err)
		}
	}
	checkFrames(t, c, 2)
	if st := c.Stats(); st.Frames != 4 || st.Timeouts != 2 || st.Down || chip.Resets.Load() != 1 {
		t.Fatalf("after 2 damaged answers: %+v, %d resets", st, chip.Resets.Load())
	}

	// Damage that goes on, with a frame every 20 ms.
	chip.BadParity.Store(true)
	tk := time.NewTicker(20 * time.Millisecond)
	defer tk.Stop()
	for start := time.Now(); time.Since(start) < 3*time.Second; {
		<-tk.C
		if _, err := c.Decode(ctx, frameOf(3)); err == nil {
			t.Fatal("a damaged answer was taken")
		}
	}
	st := c.Stats()
	if !st.Down || downs.Load() == 0 || st.Frames != 4 {
		t.Fatalf("damage that goes on: %+v, %d downs", st, downs.Load())
	}
	// reopenAfter frames a link until DownAfter (4 resets), then one more
	// a second after (the next gap is 2 s); a little slack for slow runs.
	quick := int64(vocoder.DownAfter/reopenAfter - 1)
	if r := chip.Resets.Load() - 1; r < quick || r > quick+2 {
		t.Fatalf("%d resets in 3 s of damaged answers, want %d to %d", r, quick, quick+2)
	}

	// The line clean again: frames work after the next reset.
	chip.BadParity.Store(false)
	deadline := time.Now().Add(recoverMax / 2)
	for {
		<-tk.C
		if _, err := c.Decode(ctx, frameOf(4)); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no frame %v after the damage stopped: %+v", recoverMax/2, c.Stats())
		}
	}
	if st := c.Stats(); st.Down {
		t.Fatalf("down after a frame worked: %+v", st)
	}
	checkFrames(t, c, 5)
}

// EncodeChecked tells a frame the chip coded from the silence Encode puts,
// with no error, in place of one it did not answer in time: a caller does
// not key a transmission on a chip that has stopped answering.
func TestEncodeChecked(t *testing.T) {
	chip, addr := startUDP(t)
	c := New(Config{Server: addr, Timeout: 40 * time.Millisecond})
	defer c.Close()
	checkFrames(t, c, 1)
	ctx := context.Background()
	if f, coded, err := c.EncodeChecked(ctx, pcmOf(2)); !coded || err != nil || f != frameOf(2) {
		t.Fatalf("answered: %x %v %v", f, coded, err)
	}
	var quiet [vocoder.PCMSamples]int16
	if _, coded, err := c.EncodeChecked(ctx, &quiet); !coded || err != nil {
		t.Fatalf("silent speech the chip coded: %v %v", coded, err)
	}
	chip.Delay.Store(int64(80 * time.Millisecond))
	f, coded, err := c.EncodeChecked(ctx, pcmOf(3))
	if coded || !errors.Is(err, vocoder.ErrTimeout) || f != vocoder.SilenceAMBE {
		t.Fatalf("late: %x %v %v", f, coded, err)
	}
	time.Sleep(120 * time.Millisecond) // the late answer arrives
	// Encode keeps its answer: silence and no error.
	if f, err := c.Encode(ctx, pcmOf(4)); err != nil || f != vocoder.SilenceAMBE {
		t.Fatalf("late encode: %x %v", f, err)
	}
	chip.Delay.Store(0)
	time.Sleep(120 * time.Millisecond) // the late answers arrive
	if f, coded, err := c.EncodeChecked(ctx, pcmOf(5)); !coded || err != nil || f != frameOf(5) {
		t.Fatalf("answering again: %x %v %v", f, coded, err)
	}
}
