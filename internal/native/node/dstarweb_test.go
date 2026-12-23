package node

import (
	"bytes"
	"context"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/dstar"
	"github.com/w1jar/nodespot/internal/dv/network"
	dstarnet "github.com/w1jar/nodespot/internal/dv/network/dstar"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/dv/vocoder/ambe3000"
	"github.com/w1jar/nodespot/internal/dv/vocoder/ambe3000/emu"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// The browser's push-to-talk on D-Star end to end on this machine: the
// engine, the real D-Star mode and network linked to a fake DExtra
// reflector on 127.0.0.1, and the AMBE-3000 client against the emulated
// chip (emu). No radio, no real reflector.

// webXRF is a DExtra reflector: it answers every link request with an ACK
// and keeps the D-Star packets (DSVT) each module's client sent, by the
// socket that linked the module (a Tune opens a socket of its own).
type webXRF struct {
	conn *net.UDPConn
	mu   sync.Mutex
	link map[byte]string     // module: the address that linked it
	dsvt map[string][][]byte // address: the DSVT packets it sent
}

func newWebXRF(t *testing.T) *webXRF {
	t.Helper()
	c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	r := &webXRF{conn: c, link: map[byte]string{}, dsvt: map[string][][]byte{}}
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
			case bytes.HasPrefix(p, []byte("DSVT")):
				r.mu.Lock()
				r.dsvt[from.String()] = append(r.dsvt[from.String()], p)
				r.mu.Unlock()
			}
		}
	}()
	return r
}

func (r *webXRF) linked(m byte) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.link[m] != ""
}

// sent is what module m's client sent: its headers, frames and ends.
func (r *webXRF) sent(m byte) (hdrs []dstar.Header, frames int, ends int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	a := r.link[m]
	if a == "" {
		return nil, 0, 0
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
			frames++
		}
	}
	return hdrs, frames, ends
}

// dstarWebRig is an analog rig whose D-Star mode is the real one, with the
// emulated chip, linked to module A of a fake XRF757 (node module C).
func dstarWebRig(t *testing.T) (*rig, *webXRF, *emu.Chip) {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	chip := &emu.Chip{}
	go chip.ServeUDP(pc)
	hw := ambe3000.New(ambe3000.Config{Server: pc.LocalAddr().String()})
	t.Cleanup(func() { hw.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := hw.WaitReady(ctx); err != nil {
		t.Fatal(err)
	}
	g, r := dstarWebRigOn(t, hw)
	return g, r, chip
}

// dstarWebRigOn is dstarWebRig with the vocoder ambe, nil for none.
func dstarWebRigOn(t *testing.T, ambe vocoder.AMBE) (*rig, *webXRF) {
	t.Helper()
	r := newWebXRF(t)
	refl := []mode.Target{{ID: "XRF757", Name: "XRF757", Host: "127.0.0.1", Port: r.conn.LocalAddr().(*net.UDPAddr).Port}}
	cfg := quietConfig()
	cfg.Modes[mode.DStar] = mode.Settings{Values: map[string]string{}}
	g := &rig{t: t, r: radio.NewFake(), now: t0, fakes: map[string]*modetest.Fake{}}
	e, err := New(cfg, Options{Radio: g.r, Now: g.clock,
		Build: func(n string, _ mode.Env, _ mode.Settings) (mode.Mode, error) {
			if n != mode.DStar {
				g.mu.Lock()
				defer g.mu.Unlock()
				f := modetest.New(n)
				g.fakes[n] = f
				return f, nil
			}
			s := mode.Settings{Values: map[string]string{"node_module": "c"}, Reflectors: refl}
			return dv.New(n, mode.Env{Callsign: "n0call", AMBE: ambe}, s, dv.Options{
				NewNetwork: func(cfg ctl.NetConfig, id ctl.Identity) (network.Network, error) {
					if cfg.Options == nil {
						cfg.Options = map[string]string{}
					}
					cfg.Options[dstarnet.OptDiscWaitMS] = "50" // the fake does not answer unlinks
					cfg.Options[dstarnet.OptTickMS] = "10"
					return dstarnet.New(cfg, id)
				},
				RxSilence: 80 * time.Millisecond, TxTimeout: time.Hour, Tick: 5 * time.Millisecond,
			})
		}})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	g.e = e
	g.sel(mode.DStar, &mode.Target{ID: "xrf757 a"})
	waitFor(t, func() bool { return r.linked('A') && e.dstarState() == mode.StateConnected })
	return g, r
}

// dstarState is the state of the D-Star mode.
func (e *Engine) dstarState() mode.State {
	e.mu.Lock()
	in := e.modes[mode.DStar]
	e.mu.Unlock()
	if in == nil {
		return ""
	}
	return in.m.Status().State
}

// dstarSpeech is a frame of browser audio that is not silence.
func dstarSpeech() audio.Frame {
	var f audio.Frame
	for i := range f {
		f[i] = int16(i*37 - 900)
	}
	return f
}

// With no AMBE-3000 chip the browser's push-to-talk on D-Star is taken, and
// its speech reaches the reflector, coded in software.
func TestWebTxDStarNoChip(t *testing.T) {
	g, r := dstarWebRigOn(t, nil)
	o := NewWebOwner()
	wantWeb(t, g.e.WebKey(o, 0), WebTX, "")
	for range 20 {
		g.e.WebFrame(o, 0, dstarSpeech())
		g.step(1)
	}
	waitFor(t, func() bool { _, fr, _ := r.sent('A'); return fr >= 10 })
	g.e.WebUnkey(o)
	for range 10 {
		g.step(1)
	}
	waitFor(t, func() bool { _, _, e := r.sent('A'); return e == 1 })
	if h, _, _ := r.sent('A'); len(h) == 0 || !strings.HasPrefix(h[0].MY, "N0CALL") {
		t.Fatalf("headers %+v", h)
	}
}

// Codex finding 2 on 241d745d: the browser keyed up on A and its prebuffer
// filled (three frames, none given to the mode yet), and the mode was
// retuned to B: all three went to B. The push-to-talk belongs to A's link:
// it ends ("mode") with the retune, before its first frame, and its
// buffered audio goes nowhere. The next key-up is on B, and goes there.
func TestWebTxDStarRetuneBeforeFirstFrame(t *testing.T) {
	g, r, chip := dstarWebRig(t)
	o := NewWebOwner()
	wantWeb(t, g.e.WebKey(o, 0), WebTX, "")
	f := dstarSpeech()
	for i := 0; i < webPrebuf; i++ {
		g.e.WebFrame(o, 0, f)
	}
	if err := g.e.Connect(context.Background(), mode.Target{ID: "xrf757 b"}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return r.linked('B') && g.e.dstarState() == mode.StateConnected })
	for i := 0; i < 10; i++ {
		g.e.WebFrame(o, 0, f)
		g.step(1)
	}
	time.Sleep(300 * time.Millisecond)
	if h, fr, e := r.sent('B'); len(h)+fr+e != 0 {
		t.Fatalf("audio keyed on A reached B: %d headers, %d frames, %d ends", len(h), fr, e)
	}
	if h, fr, e := r.sent('A'); len(h)+fr+e != 0 {
		t.Fatalf("went out on A after its link: %d headers, %d frames, %d ends", len(h), fr, e)
	}
	if n := chip.Encodes.Load(); n != 0 {
		t.Fatalf("%d frames of the browser's audio coded", n)
	}
	wantWeb(t, lastWeb(o), WebEnded, WebWhyMode)

	wantWeb(t, g.e.WebKey(o, 0), WebTX, "")
	for i := 0; i < 20; i++ {
		g.e.WebFrame(o, 0, f)
		g.step(1)
	}
	g.e.WebUnkey(o)
	waitFor(t, func() bool { _, _, e := r.sent('B'); return e == 1 })
	if h, fr, _ := r.sent('B'); len(h) == 0 || h[0].RPT2 != "XRF757 B" || fr < 10 {
		t.Fatalf("the call keyed on B: headers %+v, %d frames", h, fr)
	}
}
