package node

import (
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
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// D-Star on a REF reflector (DPlus) end to end on this machine: the
// engine, the real D-Star mode and network logged in to a fake REF050 on
// 127.0.0.1, and the AMBE-3000 client against the emulated chip (emu). No
// radio, no real reflector: REF050 is a name only.

// webREF is a REF reflector: it echoes the connect, answers the login with
// answer (with "" it does not answer) and keeps the voice packets the node
// sent.
type webREF struct {
	conn   *net.UDPConn
	mu     sync.Mutex
	answer string
	peer   *net.UDPAddr
	logins int
	voice  [][]byte
}

func newWebREF(t *testing.T, answer string) *webREF {
	t.Helper()
	c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	r := &webREF{conn: c, answer: answer}
	go func() {
		buf := make([]byte, 2048)
		for {
			l, from, err := c.ReadFromUDP(buf)
			if err != nil {
				return
			}
			p := append([]byte(nil), buf[:l]...)
			r.mu.Lock()
			r.peer = from
			answer := r.answer
			switch {
			case dstar.IsDPlusConnect(p), dstar.IsDPlusUnlink(p):
				c.WriteToUDP(p, from)
			case l == 28 && p[0] == 0x1C:
				r.logins++
				if answer != "" {
					c.WriteToUDP(append([]byte{0x08, 0xC0, 0x04, 0x00}, answer...), from)
				}
			case l >= 17 && string(p[2:6]) == "DSVT":
				r.voice = append(r.voice, p)
			}
			r.mu.Unlock()
		}
	}()
	return r
}

func (r *webREF) port() int { return r.conn.LocalAddr().(*net.UDPAddr).Port }

func (r *webREF) loggedIn() bool { return r.loginCount() > 0 }

func (r *webREF) loginCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.logins
}

func (r *webREF) setAnswer(a string) {
	r.mu.Lock()
	r.answer = a
	r.mu.Unlock()
}

func (r *webREF) sent() [][]byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([][]byte(nil), r.voice...)
}

func (r *webREF) send(p []byte) {
	r.mu.Lock()
	peer := r.peer
	r.mu.Unlock()
	r.conn.WriteToUDP(p, peer)
}

// call sends a received call on module m: the header, frames and the end.
func (r *webREF) call(m byte, stream uint16, frames int) {
	r.send(dstar.DPlusHeader(stream, dstar.Header{
		RPT2: "REF050 " + string(m), RPT1: "REF050 G", UR: dstar.CQ, MY: "N0ABC", Suffix: "    ",
	}))
	for i := 0; i < frames; i++ {
		fr := dstar.NullFrame(i % dstar.SuperFrame)
		fr[0] = 0x5A // not silence
		r.send(dstar.DPlusData(stream, byte(i%dstar.SuperFrame), fr[:]))
		time.Sleep(2 * time.Millisecond)
	}
	r.send(dstar.DPlusLast(stream, byte(frames%dstar.SuperFrame)))
}

// dplusRig is an analog rig whose D-Star mode is the real one, linked to
// REF050 C on a fake REF reflector that answers the login with answer;
// with chip false the node has no AMBE chip.
func dplusRig(t *testing.T, answer string, chip bool) (*rig, *webREF, *emu.Chip) {
	t.Helper()
	g, r, c := dplusRigTuned(t, answer, chip, nil)
	waitFor(t, func() bool { return r.loggedIn() && g.e.dstarState() == mode.StateConnected })
	return g, r, c
}

// dplusRigTuned is dplusRig without waiting for the link, the D-Star
// network's options set from opts. The node has no analog radio, unless set
// says so.
func dplusRigTuned(t *testing.T, answer string, chip bool, opts map[string]string, set ...func(*Options)) (*rig, *webREF, *emu.Chip) {
	t.Helper()
	var hw vocoder.AMBE
	var c *emu.Chip
	if chip {
		pc, err := net.ListenPacket("udp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { pc.Close() })
		c = &emu.Chip{}
		go c.ServeUDP(pc)
		h := ambe3000.New(ambe3000.Config{Server: pc.LocalAddr().String()})
		t.Cleanup(func() { h.Close() })
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := h.WaitReady(ctx); err != nil {
			t.Fatal(err)
		}
		hw = h
	}

	r := newWebREF(t, answer)
	refl := []mode.Target{{ID: "REF050", Name: "REF050", Host: "127.0.0.1", Port: r.port()}}
	cfg := quietConfig()
	cfg.Modes[mode.DStar] = mode.Settings{Values: map[string]string{}}
	g := &rig{t: t, r: radio.NewFake(), now: t0, fakes: map[string]*modetest.Fake{}}
	o := Options{Radio: g.r, RadioAbsent: true, Now: g.clock,
		Build: func(n string, _ mode.Env, _ mode.Settings) (mode.Mode, error) {
			if n != mode.DStar {
				g.mu.Lock()
				defer g.mu.Unlock()
				f := modetest.New(n)
				g.fakes[n] = f
				return f, nil
			}
			s := mode.Settings{Values: map[string]string{}, Reflectors: refl}
			return dv.New(n, mode.Env{Callsign: "n0call", AMBE: hw}, s, dv.Options{
				NewNetwork: func(cfg ctl.NetConfig, id ctl.Identity) (network.Network, error) {
					if cfg.Options == nil {
						cfg.Options = map[string]string{}
					}
					cfg.Options[dstarnet.OptDiscWaitMS] = "50"
					cfg.Options[dstarnet.OptTickMS] = "10"
					for k, v := range opts {
						cfg.Options[k] = v
					}
					return dstarnet.New(cfg, id)
				},
				RxSilence: 80 * time.Millisecond, TxTimeout: time.Hour, Tick: 5 * time.Millisecond,
			})
		}}
	for _, f := range set {
		f(&o)
	}
	e, err := New(cfg, o)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	g.e = e
	g.sel(mode.DStar, &mode.Target{ID: "REF050C"})
	return g, r, c
}

func dstarStatus(e *Engine) mode.Status {
	e.mu.Lock()
	in := e.modes[mode.DStar]
	e.mu.Unlock()
	return in.m.Status()
}

// The link shows REF050 C and its access; only module C reaches Listen,
// and nothing is decoded while nobody listens.
func TestDPlusListenModuleC(t *testing.T) {
	g, r, chip := dplusRig(t, "OKRW", true)
	st := dstarStatus(g.e)
	if st.Target == nil || st.Target.ID != "REF050 C" {
		t.Fatalf("target %+v", st.Target)
	}
	if !strings.Contains(st.Detail, "REF050 C · read/write") {
		t.Fatalf("detail %q", st.Detail)
	}

	r.call('C', 0x0C01, 30)
	time.Sleep(300 * time.Millisecond)
	if n := chip.Decodes.Load(); n != 0 {
		t.Fatalf("%d frames decoded with nobody listening", n)
	}

	l, ok := g.e.listen.Add()
	if !ok {
		t.Fatal("no listener")
	}
	defer l.Close()
	r.call('B', 0x0B01, 30)
	time.Sleep(300 * time.Millisecond)
	if n := chip.Decodes.Load(); n != 0 {
		t.Fatalf("module B: %d frames decoded", n)
	}
	select {
	case f := <-l.C:
		t.Fatalf("module B reached Listen: %+v", f.PCM[:4])
	default:
	}

	r.call('C', 0x0C02, 30)
	select {
	case <-l.C:
	case <-time.After(3 * time.Second):
		t.Fatal("module C did not reach Listen")
	}
	if n := chip.Decodes.Load(); n == 0 {
		t.Fatal("module C not decoded")
	}
}

// On a node with an analog radio a reflector call plays on it, decoded by the
// chip or in software, with nobody listening; another module's does not.
func TestDPlusPlaysOnAnalogRadio(t *testing.T) {
	for name, withChip := range map[string]bool{"chip": true, "software": false} {
		t.Run(name, func(t *testing.T) {
			g, r, _ := dplusRigTuned(t, "OKRW", withChip, nil, func(o *Options) { o.RadioAbsent = false })
			waitFor(t, func() bool { return r.loggedIn() && g.e.dstarState() == mode.StateConnected })
			run := func() (played int) {
				for range 100 {
					time.Sleep(5 * time.Millisecond)
					g.step(1)
				}
				return len(g.r.Played())
			}
			r.call('B', 0x0B01, 30)
			if n := run(); n != 0 || keyings(g.r.PTTLog()) != 0 {
				t.Fatalf("module B: %d frames played", n)
			}
			r.call('C', 0x0C01, 30)
			if n := run(); n < 30 || keyings(g.r.PTTLog()) != 1 {
				t.Fatalf("module C: %d frames played, keyed %d times", n, keyings(g.r.PTTLog()))
			}
		})
	}
}

// With no chip the link still logs in; an OKRO link shows receive-only.
func TestDPlusLoginWithoutChip(t *testing.T) {
	g, r, _ := dplusRig(t, "OKRO", false)
	if !r.loggedIn() {
		t.Fatal("no login")
	}
	if d := dstarStatus(g.e).Detail; !strings.Contains(d, "REF050 C · receive only") {
		t.Fatalf("detail %q", d)
	}
}

// A receive-only link refuses the browser's push-to-talk: nothing is
// coded, nothing reaches the reflector.
func TestDPlusWebTxReceiveOnly(t *testing.T) {
	g, r, chip := dplusRig(t, "OKRO", true)
	o := NewWebOwner()
	wantWeb(t, g.e.WebKey(o, 0), WebDenied, WebWhyRO)
	f := dstarSpeech()
	for i := 0; i < 20; i++ {
		g.e.WebFrame(o, 0, f)
		g.step(1)
	}
	g.e.WebUnkey(o)
	time.Sleep(200 * time.Millisecond)
	if v := r.sent(); len(v) != 0 {
		t.Fatalf("%d voice packets reached the reflector", len(v))
	}
	if n := chip.Encodes.Load(); n != 0 {
		t.Fatalf("%d frames coded", n)
	}
}

// A read/write link takes the browser's push-to-talk as a DPlus stream
// for REF050 C.
func TestDPlusWebTxReadWrite(t *testing.T) {
	g, r, _ := dplusRig(t, "OKRW", true)
	o := NewWebOwner()
	wantWeb(t, g.e.WebKey(o, 0), WebTX, "")
	f := dstarSpeech()
	for i := 0; i < 20; i++ {
		g.e.WebFrame(o, 0, f)
		g.step(1)
	}
	g.e.WebUnkey(o)
	var hdrs, frames, ends int
	waitFor(t, func() bool {
		hdrs, frames, ends = 0, 0, 0
		for _, p := range r.sent() {
			v, ok := dstar.ParseDPlus(p)
			switch {
			case !ok:
			case v.HasHeader:
				if v.Header.RPT2 != "REF050 C" || v.Header.RPT1 != "N0CALL B" {
					t.Fatalf("header %+v", v.Header)
				}
				hdrs++
			case v.Last:
				ends++
			default:
				frames++
			}
		}
		return ends == 1
	})
	if hdrs != 5 || frames < 10 {
		t.Fatalf("%d headers, %d frames", hdrs, frames)
	}
}
