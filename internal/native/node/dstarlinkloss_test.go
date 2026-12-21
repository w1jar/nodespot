// SPDX-License-Identifier: GPL-3.0-or-later

package node

import (
	"bytes"
	"context"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/dstar"
	"github.com/w1jar/nodespot/internal/dv/network"
	dstarnet "github.com/w1jar/nodespot/internal/dv/network/dstar"
	"github.com/w1jar/nodespot/internal/dv/vocoder/ambe3000"
	"github.com/w1jar/nodespot/internal/dv/vocoder/ambe3000/emu"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// The DPlus link-loss tests (dpluslinkloss_test.go) for DExtra and DCS:
// the review's two findings were in the D-Star client shared by all three
// protocols, and were there on DExtra and DCS before DPlus was added. A
// refused or unanswered link refuses the browser's push-to-talk at the
// key-up ("mode") with nothing coded; the reflector's unlink and the
// watchdog end a push-to-talk in progress ("mode") even when the watchdog
// links again, and the next key-up goes to the new link. All on loopback:
// XRF757 and DCS001 are names only.

// webDSR is a DExtra or DCS reflector. It answers link requests (11 bytes
// DExtra, 519 DCS) with an ACK, a NAK or nothing, and counts the voice
// packets (DSVT, or DCS "0001") it gets.
type webDSR struct {
	conn   *net.UDPConn
	mu     sync.Mutex
	answer string // "ACK", "NAK" or "" (none)
	peer   *net.UDPAddr
	links  int
	voice  int
}

func newWebDSR(t *testing.T, answer string) *webDSR {
	t.Helper()
	c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	r := &webDSR{conn: c, answer: answer}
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
			case (l == 11 || l == 519) && p[9] != ' ':
				r.links++
			case bytes.HasPrefix(p, []byte("DSVT")), bytes.HasPrefix(p, []byte("0001")):
				r.voice++
			}
			r.mu.Unlock()
			if (l == 11 || l == 519) && p[9] != ' ' && answer != "" {
				c.WriteToUDP(append(append([]byte(nil), p[:10]...), answer+"\x00"...), from)
			}
		}
	}()
	return r
}

func (r *webDSR) linkCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.links
}

func (r *webDSR) voiceCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.voice
}

func (r *webDSR) send(p []byte) {
	r.mu.Lock()
	peer := r.peer
	r.mu.Unlock()
	if peer != nil {
		r.conn.WriteToUDP(p, peer)
	}
}

// dvRig is an analog rig whose D-Star mode is the real one, with the
// emulated chip, tuned to room (module A of XRF757 or DCS001) of r, the
// node on module C. It does not wait for the link.
func dvRig(t *testing.T, r *webDSR, room string, opts map[string]string) (*rig, *emu.Chip) {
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

	port := r.conn.LocalAddr().(*net.UDPAddr).Port
	refl := []mode.Target{
		{ID: "XRF757", Name: "XRF757", Host: "127.0.0.1", Port: port},
		{ID: "DCS001", Name: "DCS001", Host: "127.0.0.1", Port: port},
	}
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
			return dv.New(n, mode.Env{Callsign: "n0call", AMBE: hw}, s, dv.Options{
				NewNetwork: func(cfg ctl.NetConfig, id ctl.Identity) (network.Network, error) {
					if cfg.Options == nil {
						cfg.Options = map[string]string{}
					}
					cfg.Options[dstarnet.OptDiscWaitMS] = "50" // the fake does not answer unlinks
					cfg.Options[dstarnet.OptTickMS] = "10"
					for k, v := range opts {
						cfg.Options[k] = v
					}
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
	g.sel(mode.DStar, &mode.Target{ID: room})
	return g, chip
}

var dvRooms = []struct {
	room string
	kick []byte // the reflector dropping N0CALL C
	poll []byte // the reflector's keepalive
}{
	{"xrf757 a", dstar.DExtraUnlink("XRF757 A"), dstar.DExtraPoll("XRF757 A")},
	{"dcs001 a",
		dstar.DCSUnlink("DCS001 A", dstar.Target{Proto: dstar.DCS, Reflector: "N0CALL", Module: 'C'}),
		dstar.DCSPoll("DCS001 A", dstar.Target{Proto: dstar.DCS, Reflector: "N0CALL", Module: 'C'})},
}

// dvTalking keys the browser up on a linked read/write room and waits for
// its frames to reach the reflector.
func dvTalking(t *testing.T, g *rig, r *webDSR) *WebOwner {
	t.Helper()
	o := NewWebOwner()
	wantWeb(t, g.e.WebKey(o, 0), WebTX, "")
	push(g, o, 20)
	waitFor(t, func() bool { return r.voiceCount() > 1 })
	return o
}

// dvAfterLoss is afterLoss for a DExtra or DCS reflector.
func dvAfterLoss(t *testing.T, g *rig, r *webDSR, chip *emu.Chip, o *WebOwner) {
	t.Helper()
	time.Sleep(100 * time.Millisecond) // frames queued before the loss
	coded, sent := chip.Encodes.Load(), r.voiceCount()
	push(g, o, 60)
	time.Sleep(300 * time.Millisecond)
	if webTransmitting(g.e, o) {
		t.Fatal("the push-to-talk is still on")
	}
	if st := lastState(o); st.PTT != WebEnded || st.Why != WebWhyMode {
		t.Fatalf("told %+v, want ended/mode", st)
	}
	if n := chip.Encodes.Load() - coded; n != 0 {
		t.Fatalf("%d more frames coded after the link was lost", n)
	}
	if n := r.voiceCount() - sent; n != 0 {
		t.Fatalf("%d more voice packets after the link was lost", n)
	}
}

func TestDVWebTxRefusedNotLinked(t *testing.T) {
	for _, rm := range dvRooms {
		for _, tc := range []struct {
			answer string
			state  mode.State
		}{
			{"NAK", mode.StateError},
			{"", mode.StateConnecting}, // no answer: the link is pending
		} {
			name := tc.answer
			if name == "" {
				name = "pending"
			}
			t.Run(rm.room+"/"+name, func(t *testing.T) {
				r := newWebDSR(t, tc.answer)
				g, chip := dvRig(t, r, rm.room, nil)
				waitFor(t, func() bool { return r.linkCount() > 0 && g.e.dstarState() == tc.state })
				o := NewWebOwner()
				wantWeb(t, g.e.WebKey(o, 0), WebDenied, WebWhyMode)
				push(g, o, 60)
				g.e.WebUnkey(o)
				time.Sleep(200 * time.Millisecond)
				if n := chip.Encodes.Load(); n != 0 {
					t.Fatalf("%d frames coded", n)
				}
				if n := r.voiceCount(); n != 0 {
					t.Fatalf("%d voice packets reached the reflector", n)
				}
			})
		}
	}
}

func TestDVWebTxEndsOnKick(t *testing.T) {
	for _, rm := range dvRooms {
		t.Run(rm.room, func(t *testing.T) {
			r := newWebDSR(t, "ACK")
			g, chip := dvRig(t, r, rm.room, nil)
			waitFor(t, func() bool { return g.e.dstarState() == mode.StateConnected })
			o := dvTalking(t, g, r)
			r.send(rm.kick)
			waitFor(t, func() bool { return g.e.dstarState() == mode.StateError })
			dvAfterLoss(t, g, r, chip, o)
			wantWeb(t, g.e.WebKey(NewWebOwner(), 0), WebDenied, WebWhyMode)
		})
	}
}

// The reflector goes quiet, the watchdog links again and the reflector
// takes it: the old push-to-talk has ended, a new one goes to the new link.
func TestDVWebTxEndsOnWatchdog(t *testing.T) {
	for _, rm := range dvRooms {
		t.Run(rm.room, func(t *testing.T) {
			r := newWebDSR(t, "ACK")
			g, chip := dvRig(t, r, rm.room, map[string]string{dstarnet.OptTimeoutMS: "400"})
			var quiet atomic.Bool // the reflector's keepalives stop
			done := make(chan struct{})
			stopped := make(chan struct{})
			go func() {
				defer close(stopped)
				tk := time.NewTicker(50 * time.Millisecond)
				defer tk.Stop()
				for {
					select {
					case <-done:
						return
					case <-tk.C:
						if !quiet.Load() {
							r.send(rm.poll)
						}
					}
				}
			}()
			t.Cleanup(func() { close(done); <-stopped })
			waitFor(t, func() bool { return g.e.dstarState() == mode.StateConnected })
			o := dvTalking(t, g, r)
			quiet.Store(true)
			waitFor(t, func() bool { return r.linkCount() >= 2 && g.e.dstarState() == mode.StateConnected })
			quiet.Store(false) // the reflector has the node again
			dvAfterLoss(t, g, r, chip, o)
			// a fresh key-up goes to the new link
			o2 := NewWebOwner()
			before := r.voiceCount()
			wantWeb(t, g.e.WebKey(o2, 0), WebTX, "")
			push(g, o2, 20)
			waitFor(t, func() bool { return r.voiceCount() > before })
			g.e.WebUnkey(o2)
		})
	}
}
