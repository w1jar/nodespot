package dv

import (
	"bytes"
	"context"
	"errors"
	"net"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/dstar"
	"github.com/w1jar/nodespot/internal/dv/network"
	dstarnet "github.com/w1jar/nodespot/internal/dv/network/dstar"
	"github.com/w1jar/nodespot/internal/dv/vocoder/ambe3000"
	"github.com/w1jar/nodespot/internal/dv/vocoder/ambe3000/emu"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// These tests run the D-Star mode end to end on this machine: the real
// D-Star network linked to a fake DExtra reflector on 127.0.0.1, and the
// AMBE-3000 client against the emulated chip (emu). No radio, no real
// reflector.

// fakeXRF is a DExtra reflector: it answers every link request with an ACK
// and keeps the D-Star packets (DSVT) each module's client sent, by the
// socket that linked the module (a Tune opens a socket of its own).
type fakeXRF struct {
	conn    *net.UDPConn
	mu      sync.Mutex
	link    map[byte]string     // module: the address that linked it
	dsvt    map[string][][]byte // address: the DSVT packets it sent
	unlinks int                 // unlinks received (never answered)
}

func newFakeXRF(t *testing.T) *fakeXRF {
	t.Helper()
	c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	r := &fakeXRF{conn: c, link: map[byte]string{}, dsvt: map[string][][]byte{}}
	go func() {
		buf := make([]byte, 2048)
		for {
			l, from, err := c.ReadFromUDP(buf)
			if err != nil {
				return
			}
			p := append([]byte(nil), buf[:l]...)
			switch {
			case l == 11 && p[9] != ' ':
				r.mu.Lock()
				r.link[p[9]] = from.String()
				r.mu.Unlock()
				c.WriteToUDP(append(append([]byte(nil), p[:10]...), "ACK\x00"...), from)
			case l == 11:
				r.mu.Lock()
				r.unlinks++
				r.mu.Unlock()
			case bytes.HasPrefix(p, []byte("DSVT")):
				r.mu.Lock()
				r.dsvt[from.String()] = append(r.dsvt[from.String()], p)
				r.mu.Unlock()
			}
		}
	}()
	return r
}

func (r *fakeXRF) port() int { return r.conn.LocalAddr().(*net.UDPAddr).Port }

// unlinked is how many unlinks the reflector got.
func (r *fakeXRF) unlinked() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.unlinks
}

// linked reports whether module m has been linked.
func (r *fakeXRF) linked(m byte) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.link[m] != ""
}

// sent is what module m's client sent: its headers, frames and ends.
func (r *fakeXRF) sent(m byte) (hdrs []dstar.Header, frames [][dstar.FrameLen]byte, ends int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	a := r.link[m]
	if a == "" {
		return nil, nil, 0
	}
	for _, p := range r.dsvt[a] {
		v, ok := dstar.ParseDSVT(p)
		switch {
		case !ok:
		case v.HasHeader:
			hdrs = append(hdrs, v.Header)
		case v.Last:
			ends++
		default:
			frames = append(frames, v.Frame)
		}
	}
	return hdrs, frames, ends
}

// startChip is the emulated chip on a UDP port (as an AMBEserver) and the
// client for it, ready. timeout is the client's frame timeout (0: the
// default).
func startChip(t *testing.T, timeout time.Duration) (*emu.Chip, *ambe3000.Client) {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	chip := &emu.Chip{}
	go chip.ServeUDP(pc)
	c := ambe3000.New(ambe3000.Config{Server: pc.LocalAddr().String(), Timeout: timeout})
	t.Cleanup(func() { c.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.WaitReady(ctx); err != nil {
		t.Fatal(err)
	}
	return chip, c
}

// startDStarXRF starts the D-Star mode on the real network with ambe as
// its chip, linked to module A of a fake XRF757 (node module C).
func startDStarXRF(t *testing.T, ambe *ambe3000.Client) (*Mode, *fakeXRF) {
	t.Helper()
	return startDStarXRFWait(t, ambe, 50*time.Millisecond)
}

// startDStarXRFWait is startDStarXRF waiting discWait for the answer to an
// unlink (the fake never answers one).
func startDStarXRFWait(t *testing.T, ambe *ambe3000.Client, discWait time.Duration) (*Mode, *fakeXRF) {
	t.Helper()
	r := newFakeXRF(t)
	d, _ := lookupDef(mode.DStar)
	refl := []mode.Target{{ID: "XRF757", Name: "XRF757", Host: "127.0.0.1", Port: r.port()}}
	s := mode.Settings{Values: map[string]string{"node_module": "c"}, Reflectors: refl}
	m, err := New(d.name, mode.Env{Callsign: "n0call", AMBE: ambe}, s, Options{
		NewNetwork: func(cfg ctl.NetConfig, id ctl.Identity) (network.Network, error) {
			if cfg.Options == nil {
				cfg.Options = map[string]string{}
			}
			cfg.Options[dstarnet.OptDiscWaitMS] = strconv.Itoa(int(discWait / time.Millisecond)) // the fake does not answer unlinks
			cfg.Options[dstarnet.OptTickMS] = "10"
			return dstarnet.New(cfg, id)
		},
		RxSilence: 80 * time.Millisecond, TxTimeout: time.Hour, Tick: 5 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Stop() })
	if err := m.Connect(context.Background(), mode.Target{ID: "xrf757 a"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "linked to A", func() bool { return r.linked('A') && m.Status().State == mode.StateConnected })
	return m, r
}

// retune links the mode to module B and waits until it is linked.
func retuneB(t *testing.T, m *Mode, r *fakeXRF) {
	t.Helper()
	if err := m.Connect(context.Background(), mode.Target{ID: "xrf757 b"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "linked to B", func() bool { return r.linked('B') && m.Status().State == mode.StateConnected })
}

// speech is a frame of browser audio that is not silence.
func speech() audio.Frame {
	var f audio.Frame
	for i := range f {
		f[i] = int16(i*37 - 900)
	}
	return f
}

// Codex finding (fd4a8924): the header of a D-Star call is held until the
// chip has coded its first frame; a retune from A to B while that frame
// was being coded (the push-to-talk already let go) sent the call's
// headers, its frame and its end to B. The call belongs to A's link: it
// goes nowhere once A's link is gone, and the next call goes to B.
func TestDStarRetuneWhileFirstFrameCodes(t *testing.T) {
	chip, c := startChip(t, 0)
	m, r := startDStarXRF(t, c)
	chip.RateDelay.Store(int64(300 * time.Millisecond)) // the first frame waits for the D-Star rate
	f := speech()
	m.SendSlot(0, f)
	m.EndSlotTx()
	waitFor(t, "the rate change", func() bool { return chip.RateDStar.Load() == 1 })
	retuneB(t, m, r)
	if n := chip.Encodes.Load(); n != 0 {
		t.Fatalf("precondition: %d frames coded before B was linked", n)
	}
	waitFor(t, "the first frame coded", func() bool { return chip.Encodes.Load() == 1 })
	time.Sleep(200 * time.Millisecond)
	if h, fr, e := r.sent('B'); len(h)+len(fr)+e != 0 {
		t.Fatalf("A's call reached B: %d headers, %d frames, %d ends", len(h), len(fr), e)
	}
	if h, fr, e := r.sent('A'); len(h)+len(fr)+e != 0 {
		t.Fatalf("A's call went out after A's link: %d headers, %d frames, %d ends", len(h), len(fr), e)
	}

	// The next call is keyed on B, and goes there.
	chip.RateDelay.Store(0)
	for i := 0; i < 3; i++ {
		m.SendSlot(0, f)
	}
	m.EndSlotTx()
	waitFor(t, "B's call", func() bool { _, _, e := r.sent('B'); return e == 1 })
	h, fr, _ := r.sent('B')
	if len(h) == 0 || h[0].RPT2 != "XRF757 B" || len(fr) != 3 {
		t.Fatalf("B's call: headers %+v, %d frames", h, len(fr))
	}
	if err := m.TxRefused(); err != nil {
		t.Fatalf("refused: %v", err)
	}
}

// A retune in the middle of a D-Star call, the push-to-talk held: the
// frames still queued for the chip are not coded (the chip's time is not
// spent on a call that goes nowhere), nothing reaches B, and the browser's
// push-to-talk ends (TxRefused: network.ErrSessionEnded, "mode" for the
// browser).
func TestDStarRetuneMidCall(t *testing.T) {
	chip, c := startChip(t, 500*time.Millisecond)
	m, r := startDStarXRF(t, c)
	chip.Delay.Store(int64(80 * time.Millisecond)) // a slow chip: the frames queue
	f := speech()
	for i := 0; i < 10; i++ {
		m.SendSlot(0, f)
	}
	waitFor(t, "A's first frame", func() bool { _, fr, _ := r.sent('A'); return len(fr) >= 1 })
	retuneB(t, m, r)
	coded := chip.Encodes.Load()
	for i := 0; i < 5; i++ {
		m.SendSlot(0, f) // still talking
	}
	waitFor(t, "refused", func() bool { return errors.Is(m.TxRefused(), network.ErrSessionEnded) })
	time.Sleep(300 * time.Millisecond)
	if n := chip.Encodes.Load(); n > coded+1 {
		t.Fatalf("%d frames coded after the retune (%d before), for a call that goes nowhere", n-coded, coded)
	}
	if h, fr, e := r.sent('B'); len(h)+len(fr)+e != 0 {
		t.Fatalf("A's call reached B: %d headers, %d frames, %d ends", len(h), len(fr), e)
	}
	m.EndSlotTx()
	if err := m.TxRefused(); err != nil {
		t.Fatalf("refused after the end: %v", err)
	}
}

// talk sends speech every 20 ms, as the browser does, until stop is
// closed; done closes when it has stopped.
func talk(m *Mode, stop <-chan struct{}) (done chan struct{}) {
	done = make(chan struct{})
	go func() {
		defer close(done)
		f := speech()
		tk := time.NewTicker(20 * time.Millisecond)
		defer tk.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tk.C:
				m.SendSlot(0, f)
			}
		}
	}()
	return done
}

// Codex finding (fd4a8924): a chip that stopped answering kept the
// browser transmitting: D-Star's silent frame for every frame, before the
// first coded one and in the middle of a call, the chip down. With the
// emulated chip silent: before the first coded frame nothing reaches the
// reflector; in the middle of a call the frames that fail go out as
// silence until the chip is down, and then the call ends. Either way the
// browser's push-to-talk ends (TxRefused, "vocoder" for the browser).
func TestDStarChipGoesSilent(t *testing.T) {
	t.Run("before the first frame", func(t *testing.T) {
		chip, c := startChip(t, 20*time.Millisecond)
		m, r := startDStarXRF(t, c)
		chip.Silent.Store(true)
		stop := make(chan struct{})
		done := talk(m, stop)
		waitFor(t, "refused", func() bool { return errors.Is(m.TxRefused(), errVocoderDown) })
		close(stop)
		<-done
		m.EndSlotTx()
		time.Sleep(100 * time.Millisecond)
		if !c.Stats().Down {
			t.Fatal("chip not down")
		}
		if h, fr, e := r.sent('A'); len(h)+len(fr)+e != 0 {
			t.Fatalf("chip silent: %d headers, %d frames, %d ends", len(h), len(fr), e)
		}
	})
	t.Run("mid-call", func(t *testing.T) {
		chip, c := startChip(t, 20*time.Millisecond)
		m, r := startDStarXRF(t, c)
		stop := make(chan struct{})
		done := talk(m, stop)
		waitFor(t, "A's frames", func() bool { _, fr, _ := r.sent('A'); return len(fr) >= 5 })
		chip.Silent.Store(true)
		waitFor(t, "the end", func() bool { _, _, e := r.sent('A'); return e == 1 })
		waitFor(t, "refused", func() bool { return errors.Is(m.TxRefused(), errVocoderDown) })
		time.Sleep(100 * time.Millisecond)
		_, before, _ := r.sent('A')
		time.Sleep(200 * time.Millisecond) // still talking: nothing more goes out
		close(stop)
		<-done
		m.EndSlotTx()
		time.Sleep(100 * time.Millisecond)
		h, fr, e := r.sent('A')
		if len(h) == 0 || e != 1 || len(fr) != len(before) {
			t.Fatalf("chip silent mid-call: %d headers, %d frames (%d at the end), %d ends", len(h), len(fr), len(before), e)
		}
		if !c.Stats().Down {
			t.Fatal("chip not down")
		}
	})
}

// Codex finding 1 on 241d745d: the chip finished the first frame of a
// call keyed on A while the retune's unlink waited for its answer. The
// start failed as "not linked", the mode started the call again with the
// browser's next frame, and once B was linked the browser's push-to-talk
// went on there. A start on a link that is going ends the call
// (network.ErrSessionEnded, "mode" for the browser): nothing of it reaches
// A or B however long the browser keeps talking, and the next call goes to
// B.
func TestDStarFirstFrameCodedDuringUnlink(t *testing.T) {
	chip, c := startChip(t, 0)
	m, r := startDStarXRFWait(t, c, 600*time.Millisecond)
	chip.RateDelay.Store(int64(300 * time.Millisecond)) // the first frame waits for the D-Star rate
	stop := make(chan struct{})
	done := talk(m, stop)
	waitFor(t, "the rate change", func() bool { return chip.RateDStar.Load() == 1 })
	tuned := make(chan error, 1)
	go func() { tuned <- m.Connect(context.Background(), mode.Target{ID: "xrf757 b"}) }()
	waitFor(t, "the first frame coded", func() bool { return chip.Encodes.Load() >= 1 })
	if r.unlinked() == 0 || r.linked('B') {
		t.Fatalf("precondition: the first frame was not coded during the unlink's wait (unlinks %d, B linked %v)", r.unlinked(), r.linked('B'))
	}
	if err := <-tuned; err != nil {
		t.Fatal(err)
	}
	waitFor(t, "linked to B", func() bool { return r.linked('B') && m.Status().State == mode.StateConnected })
	time.Sleep(400 * time.Millisecond) // the browser still talks, now with B linked
	close(stop)
	<-done
	if h, fr, e := r.sent('B'); len(h)+len(fr)+e != 0 {
		t.Fatalf("A's call reached B: %d headers, %d frames, %d ends", len(h), len(fr), e)
	}
	if h, fr, e := r.sent('A'); len(h)+len(fr)+e != 0 {
		t.Fatalf("A's call went out during its unlink: %d headers, %d frames, %d ends", len(h), len(fr), e)
	}
	if err := m.TxRefused(); !errors.Is(err, network.ErrSessionEnded) {
		t.Fatalf("refused: %v, want the session ended", err)
	}

	// The next call is keyed on B, and goes there.
	m.EndSlotTx()
	chip.RateDelay.Store(0)
	f := speech()
	for i := 0; i < 3; i++ {
		m.SendSlot(0, f)
	}
	m.EndSlotTx()
	waitFor(t, "B's call", func() bool { _, _, e := r.sent('B'); return e == 1 })
	if h, fr, _ := r.sent('B'); len(h) == 0 || h[0].RPT2 != "XRF757 B" || len(fr) != 3 {
		t.Fatalf("B's call: headers %+v, %d frames", h, len(fr))
	}
}

// Codex finding 2 on 241d745d, in the mode: the browser's frames carry the
// link session of its key-up (SendSlotIn). Frames keyed on A that reach
// the mode after the retune to B, its first among them, are not coded and
// go nowhere (TxRefused: network.ErrSessionEnded); frames keyed on B go to
// B.
func TestDStarSendSlotInOldSession(t *testing.T) {
	chip, c := startChip(t, 0)
	m, r := startDStarXRF(t, c)
	a, ok := m.LinkSession()
	if !ok {
		t.Fatal("D-Star has no link sessions")
	}
	retuneB(t, m, r)
	b, _ := m.LinkSession()
	if a == b {
		t.Fatalf("session %d did not change with the retune", a)
	}
	f := speech()
	for i := 0; i < 3; i++ {
		m.SendSlotIn(0, a, f)
	}
	waitFor(t, "refused", func() bool { return errors.Is(m.TxRefused(), network.ErrSessionEnded) })
	time.Sleep(200 * time.Millisecond)
	if n := chip.Encodes.Load(); n != 0 {
		t.Fatalf("%d frames of A's call coded", n)
	}
	if h, fr, e := r.sent('B'); len(h)+len(fr)+e != 0 {
		t.Fatalf("A's call reached B: %d headers, %d frames, %d ends", len(h), len(fr), e)
	}
	m.EndSlotTx()
	for i := 0; i < 3; i++ {
		m.SendSlotIn(0, b, f)
	}
	m.EndSlotTx()
	waitFor(t, "B's call", func() bool { _, _, e := r.sent('B'); return e == 1 })
	if h, fr, _ := r.sent('B'); len(h) == 0 || h[0].RPT2 != "XRF757 B" || len(fr) != 3 {
		t.Fatalf("B's call: headers %+v, %d frames", h, len(fr))
	}
}

// hatFrame is a D-Star frame from a radio, marked m in its first byte.
func hatFrame(m byte) network.VoiceFrame {
	fr := dstar.NullFrame(0)
	fr[0] = m
	return network.VoiceFrame{Codec: network.CodecDStar, Data: fr[:]}
}

// Codex finding 3 on 241d745d: a radio's whole call (SendHeader, a frame,
// the end) queued behind the first frame of a browser call the chip was
// slow to code, and the mode was retuned from A to B before the encoder
// got to it. The radio's call started on B (its callsign, its frame, its
// end). It belongs to A's link, which it keyed up on: it goes nowhere, and
// the radio's next call goes to B.
func TestDStarQueuedHatCallAfterRetune(t *testing.T) {
	chip, c := startChip(t, 0)
	m, r := startDStarXRF(t, c)
	chip.RateDelay.Store(int64(300 * time.Millisecond)) // the browser's first frame holds the encoder
	m.SendSlot(0, speech())
	waitFor(t, "the rate change", func() bool { return chip.RateDStar.Load() == 1 })
	if err := m.SendHeader(network.CallHeader{Src: "n0hat"}); err != nil {
		t.Fatal(err)
	}
	if err := m.SendFrame(hatFrame(0xA5)); err != nil {
		t.Fatal(err)
	}
	if err := m.EndFrames(); err != nil {
		t.Fatal(err)
	}
	retuneB(t, m, r)
	if n := chip.Encodes.Load(); n != 0 {
		t.Fatalf("precondition: the encoder was free before B was linked (%d frames coded)", n)
	}
	waitFor(t, "the browser's frame coded", func() bool { return chip.Encodes.Load() == 1 })
	time.Sleep(200 * time.Millisecond)
	if h, fr, e := r.sent('B'); len(h)+len(fr)+e != 0 {
		t.Fatalf("the radio's call keyed on A reached B: headers %+v, %d frames, %d ends", h, len(fr), e)
	}
	if h, fr, e := r.sent('A'); len(h)+len(fr)+e != 0 {
		t.Fatalf("went out on A after its link: %d headers, %d frames, %d ends", len(h), len(fr), e)
	}

	// The radio's next call is keyed on B, and goes there.
	if err := m.SendHeader(network.CallHeader{Src: "n0hat"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := m.SendFrame(hatFrame(0x5A)); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.EndFrames(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the radio's call on B", func() bool { _, _, e := r.sent('B'); return e == 1 })
	h, fr, _ := r.sent('B')
	if len(h) == 0 || h[0].RPT2 != "XRF757 B" || dstar.Trim(h[0].MY) != "N0HAT" || len(fr) != 3 || fr[0][0] != 0x5A {
		t.Fatalf("the radio's call on B: headers %+v, %d frames", h, len(fr))
	}
}

// Review 7 on fd47cdc: a retune that fails (here, a bad port) leaves the
// network's link session as it was but the mode on its new target. The
// browser's push-to-talk keyed on A checks both (SendSlotInTo): its frames
// are dropped and it is told to end, and none reaches A. The same holds for
// a failed retune to A's own name on another address.
func TestDStarSendSlotInToFailedRetune(t *testing.T) {
	for _, bad := range []mode.Target{
		{ID: "xrf757 b", Host: "127.0.0.1", Port: 65536},
		{ID: "xrf757 a", Host: "127.0.0.1", Port: 65536},
	} {
		t.Run(bad.ID, func(t *testing.T) {
			chip, c := startChip(t, 0)
			m, r := startDStarXRF(t, c)
			sess, ok := m.LinkSession()
			if !ok {
				t.Fatal("D-Star has no link sessions")
			}
			dest := *m.Status().Target
			if err := m.Connect(context.Background(), bad); err == nil {
				t.Fatal("the bad retune worked")
			}
			if s, _ := m.LinkSession(); s != sess {
				t.Fatalf("session %d changed to %d with a failed retune", sess, s)
			}
			f := speech()
			for i := 0; i < 3; i++ {
				if m.SendSlotInTo(0, sess, dest, f) {
					t.Fatalf("frame %d accepted after the failed retune to %+v", i, bad)
				}
			}
			m.EndSlotTx()
			time.Sleep(200 * time.Millisecond)
			if n := chip.Encodes.Load(); n != 0 {
				t.Fatalf("%d frames coded", n)
			}
			if h, fr, e := r.sent('A'); len(h)+len(fr)+e != 0 {
				t.Fatalf("A got the call: %d headers, %d frames, %d ends", len(h), len(fr), e)
			}
		})
	}
}

// SendSlotInTo on the link and target keyed on sends as SendSlotIn does.
func TestDStarSendSlotInToSame(t *testing.T) {
	_, c := startChip(t, 0)
	m, r := startDStarXRF(t, c)
	sess, _ := m.LinkSession()
	dest := *m.Status().Target
	f := speech()
	for i := 0; i < 3; i++ {
		if !m.SendSlotInTo(0, sess, dest, f) {
			t.Fatalf("frame %d refused on its own link", i)
		}
	}
	m.EndSlotTx()
	waitFor(t, "A's call", func() bool { _, _, e := r.sent('A'); return e == 1 })
	if h, fr, _ := r.sent('A'); len(h) == 0 || len(fr) != 3 {
		t.Fatalf("A's call: %d headers, %d frames", len(h), len(fr))
	}
}
