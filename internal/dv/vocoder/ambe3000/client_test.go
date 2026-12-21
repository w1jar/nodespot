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
	defer c.Close()
	checkFrames(t, c, 1)
	chip.Silent.Store(true)
	for i := 0; i < reopenAfter+1; i++ {
		_, _ = c.Decode(context.Background(), frameOf(i))
		time.Sleep(lateFor) // the unanswered frame's answer is waited for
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
// own frame, the frames of its kind until it is overdue, and a reopen of the
// link: it cannot be told from one that is only very late.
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
	sent := chip.Decodes.Load()
	if _, err := c.Decode(ctx, frameOf(3)); !errors.Is(err, vocoder.ErrTimeout) || chip.Decodes.Load() != sent {
		t.Fatalf("decode while its answer is owed: %v, sent %d", err, chip.Decodes.Load()-sent)
	}
	time.Sleep(lateFor + 20*time.Millisecond)
	if _, err := c.Decode(ctx, frameOf(3)); !errors.Is(err, vocoder.ErrTimeout) || chip.Decodes.Load() != sent {
		t.Fatalf("decode once its answer is overdue: %v, sent %d", err, chip.Decodes.Load()-sent)
	}
	checkFrames(t, c, 3)
	if n := chip.Resets.Load(); n != 2 {
		t.Fatalf("resets = %d, want 2", n)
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

// In a call (a frame every 20 ms) one answer lost, or later than lateFor,
// costs the frames until it is overdue and a reopen of the link, never a
// frame taken for another's: every frame answered is answered with its own,
// and the call goes on.
func TestLostAnswerContinuous(t *testing.T) {
	for _, tc := range []struct {
		name string
		lose func(*emu.Chip)
	}{
		{"lost", func(c *emu.Chip) { c.Drop.Store(1) }},
		{"very late", func(c *emu.Chip) { c.DelayNext.Store(int64(3 * lateFor)) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chip, addr := startUDP(t)
			c := New(Config{Server: addr})
			defer c.Close()
			checkFrames(t, c, 1)
			ctx := context.Background()
			fails, consec, worst, last := 0, 0, 0, 0
			tick := time.NewTicker(20 * time.Millisecond)
			defer tick.Stop()
			const n = 90
			for k := 0; k < n; k++ {
				<-tick.C
				if k == 10 {
					tc.lose(chip)
				}
				f := frameOf(100 + k)
				pcm, err := c.Decode(ctx, f)
				if err != nil {
					fails++
					consec++
					worst = max(worst, consec)
					last = k
					continue
				}
				consec = 0
				if pcm != emu.PCMFor(dmr.AMBE(f)) {
					t.Fatalf("frame %d was answered with another frame's samples", k)
				}
			}
			if n := chip.Resets.Load(); n != 2 {
				t.Fatalf("resets = %d, want 2 (one reopen)", n)
			}
			// The answer's timeout, then lateFor, then the reset: about 17
			// frames.
			if fails == 0 || fails > 25 || last > 40 {
				t.Fatalf("%d frames failed (%d in a row), the last at %d", fails, worst, last)
			}
			if st := c.Stats(); st.Down {
				t.Fatal("down after one lost answer")
			}
		})
	}
}

// TestVeryLateAnswerNotTaken: an answer that comes after lateFor is never
// taken for a later frame's, of the same codec or the other, however busy
// the link is when it comes: by then the link it would come on is closed.
func TestVeryLateAnswerNotTaken(t *testing.T) {
	for _, dstar := range []bool{false, true} {
		name := "DMR after DMR"
		if dstar {
			name = "D-Star after DMR"
		}
		t.Run(name, func(t *testing.T) {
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
			late49 := frameOf(2)
			late72 := [vocoder.DStarBytes]byte(dmr.EncodeAMBE(emu.FrameFor(pcmOf(2)[:])))
			// Frames back to back, so that one waits when the late answer
			// comes, until well after it came.
			ok := 0
			for i := 0; time.Since(start) < late+200*time.Millisecond; i++ {
				k := 3 + i%250 // the emulator's frames repeat every 256 seeds
				var good bool
				if dstar {
					f, err := c.EncodeDStar(ctx, pcmOf(k))
					if good = err == nil; good && f == late72 {
						t.Fatalf("frame %d: the late DMR answer was taken for it", k)
					} else if good && f != emu.DStarFrameFor(pcmOf(k)[:]) {
						t.Fatalf("frame %d: %x, want %x", k, f, emu.DStarFrameFor(pcmOf(k)[:]))
					}
				} else {
					f, _ := c.Encode(ctx, pcmOf(k))
					if good = f != vocoder.SilenceAMBE; good && f == late49 {
						t.Fatalf("frame %d: the late answer was taken for it", k)
					} else if good && f != frameOf(k) {
						t.Fatalf("frame %d: %x, want %x", k, f, frameOf(k))
					}
				}
				if !good {
					time.Sleep(time.Millisecond)
					continue
				}
				ok++
			}
			if ok == 0 {
				t.Fatal("no frame answered after the late one")
			}
			if n := chip.Resets.Load(); n != 2 {
				t.Fatalf("resets = %d, want 2 (one reopen)", n)
			}
		})
	}
}

// downBySilence puts c down the way a pulled chip does: frames go
// unanswered until the link is reopened, and the reset is not answered.
func downBySilence(t *testing.T, c *Client, chip *emu.Chip) {
	t.Helper()
	chip.Silent.Store(true)
	for i := 0; i < reopenAfter; i++ {
		_, _ = c.Decode(context.Background(), frameOf(i))
		time.Sleep(lateFor)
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
