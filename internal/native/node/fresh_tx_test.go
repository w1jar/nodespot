package node

import (
	"bytes"
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	_ "github.com/w1jar/nodespot/internal/dv/network/nxdn"
	"github.com/w1jar/nodespot/internal/dv/network/p25"
	"github.com/w1jar/nodespot/internal/dv/nxdn"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/dv/vocoder/fake"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// Review 8 on 141f0d1: a new transmission starts only AFTER a failed
// retune. The network is still on A, but the node reports B (with an
// error). The browser's key-up is refused (mode) and a radio's header gets
// dv.ErrNotLinked, so nothing reaches A; a good retune lifts it. With the
// session and destination checks alone A got 2 NXDN and 9 P25 packets.
func TestFreshTXAfterFailedRetune(t *testing.T) {
	for _, input := range []string{"web", "RF"} {
		t.Run(input, func(t *testing.T) {
			for _, name := range []string{mode.NXDN, mode.P25} {
				t.Run(name, func(t *testing.T) {
					ctx := context.Background()
					c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
					if err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() { c.Close() })
					got := make(chan []byte, 128)
					go func() {
						for {
							b := make([]byte, 512)
							n, addr, err := c.ReadFromUDP(b)
							if err != nil {
								return
							}
							b = b[:n]
							if bytes.HasPrefix(b, []byte("NXDNP")) || n > 0 && b[0] == p25.TypePoll {
								c.WriteToUDP(b, addr)
								continue
							}
							if name == mode.NXDN && len(b) == 43 && bytes.HasPrefix(b, []byte("NXDND")) {
								p, err := nxdn.ParsePayload(b[10:])
								if err == nil && len(p.Frames) > 0 {
									got <- b
								}
							}
							if name == mode.P25 && n > 0 && b[0] >= 0x62 && b[0] <= 0x73 {
								got <- b
							}
						}
					}()
					srv, err := fake.New("127.0.0.1:0")
					if err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() { srv.Close() })
					voc := vocoder.NewMD380(srv.Addr(), 100*time.Millisecond)
					t.Cleanup(func() { voc.Close() })
					cfg := quietConfig()
					cfg.Modes[name] = mode.Settings{Values: map[string]string{dv.KeyDMRID: "1234567", dv.KeyNXDNID: "1997"}}
					g := &rig{t: t, r: radio.NewFake(), now: t0, fakes: map[string]*modetest.Fake{}}
					e, err := New(cfg, Options{Radio: g.r, Now: g.clock, Build: func(n string, _ mode.Env, _ mode.Settings) (mode.Mode, error) {
						if n != name {
							return modetest.New(n), nil
						}
						return dv.New(n, mode.Env{Callsign: "N0CALL", NXDNID: 1997, DMRID: 1234567}, mode.Settings{}, dv.Options{AMBE: voc, TxTimeout: time.Hour})
					}})
					if err != nil {
						t.Fatal(err)
					}
					if err = e.Start(ctx); err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() { e.Close() })
					g.e = e
					a := mode.Target{ID: "2002", Host: "127.0.0.1", Port: c.LocalAddr().(*net.UDPAddr).Port}
					if err = e.Select(ctx, name, &a); err != nil {
						t.Fatal(err)
					}
					m := e.modeNamed(name).m
					waitDV(t, "link", func() bool { return m.Status().State == mode.StateConnected })
					b := mode.Target{ID: "3003", Host: "::1", Port: a.Port}
					if name == mode.P25 {
						b.Host = "127.0.0.1"
						b.Port = 65536
					}
					if err = e.Select(ctx, name, &b); err == nil {
						t.Fatal("invalid tune unexpectedly worked")
					}
					t.Logf("retune error %v, state %v, reported target %+v", err, m.Status().State, m.Status().Target)

					if st := m.Status(); st.State != mode.StateError || st.Target == nil || st.Target.ID != b.ID {
						t.Fatalf("after the failed retune: %s %+v", st.State, st.Target)
					}
					// try starts a transmission of 8 frames and reports
					// whether it was taken.
					try := func() bool {
						switch input {
						case "web":
							o := NewWebOwner()
							st := e.WebKey(o, 0)
							if st.PTT != WebTX {
								wantWeb(t, st, WebDenied, WebWhyMode)
								return false
							}
							for range 8 {
								e.WebFrame(o, 0, frame(1234))
							}
							g.step(8)
							e.WebUnkey(o)
							return true
						default:
							fm := m.(mode.FrameMode)
							codec, ok := fm.FrameCodec()
							if !ok {
								t.Fatal("missing codec")
							}
							n := 7
							if name == mode.P25 {
								n = 11
							}
							if err := fm.SendHeader(network.CallHeader{SrcID: 1997, TG: 3003, Slot: 2, Keyed: time.Now()}); err != nil {
								if !errors.Is(err, dv.ErrNotLinked) {
									t.Fatalf("header refused: %v, want dv.ErrNotLinked", err)
								}
								return false
							}
							for range 8 {
								if err := fm.SendFrame(network.VoiceFrame{Codec: codec, Data: make([]byte, n)}); err != nil {
									t.Fatal(err)
								}
							}
							if err := fm.EndFrames(); err != nil {
								t.Fatal(err)
							}
							return true
						}
					}
					if try() {
						t.Fatal("a transmission was taken after the failed retune")
					}
					time.Sleep(250 * time.Millisecond)
					if len(got) > 0 {
						t.Fatalf("old reflector 2002 received %d voice packets after failed change to 3003", len(got))
					}
					// A good retune (back to A) lifts it.
					if err = e.Select(ctx, name, &a); err != nil {
						t.Fatal(err)
					}
					waitDV(t, "relink", func() bool { return m.Status().State == mode.StateConnected })
					if !try() {
						t.Fatal("a transmission was refused after the good retune")
					}
					waitDV(t, "voice on A", func() bool { return len(got) > 0 })
				})
			}
		})
	}
}

// TestFreshTXAfterFailedRetune on D-Star, from the browser (A got 8 voice
// frames).
func TestDStarFreshKeyAfterFailedRetune(t *testing.T) {
	g, r, _ := dstarWebRig(t)
	bad := mode.Target{ID: "xrf757 b", Host: "127.0.0.1", Port: 65536}
	if err := g.e.Connect(context.Background(), bad); err == nil {
		t.Fatal("invalid tune unexpectedly worked")
	}
	st := g.e.modeNamed(mode.DStar).m.Status()
	if st.State != mode.StateError || st.Target == nil || st.Target.ID != "XRF757 B" {
		t.Fatalf("after the failed retune: %s %+v", st.State, st.Target)
	}
	o := NewWebOwner()
	wantWeb(t, g.e.WebKey(o, 0), WebDenied, WebWhyMode)
	g.step(8)
	time.Sleep(300 * time.Millisecond)
	if h, fr, en := r.sent('A'); len(h)+fr+en > 0 {
		t.Errorf("A got %d headers, %d voice frames, %d ends after failed retune to B", len(h), fr, en)
	}
}
