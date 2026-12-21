package node

import (
	"bytes"
	"context"
	"net"
	"testing"
	"time"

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

// Review 7 on fd47cdc: the browser keys up on reflector A, a retune to B
// fails its validation before the first frame (an IPv6 host on an IPv4 NXDN
// socket, a bad P25 port), and the audio arrives after. The network is still
// on A's session, but the mode is on B: the transmission ends (mode) and
// none of it goes to A. With the session check alone, NXDN sent A 1 packet
// and P25 6, and the push-to-talk went on.
func TestWebFailedRetune(t *testing.T) {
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
			o := NewWebOwner()
			if st := e.WebKey(o, 0); st.PTT != WebTX {
				t.Fatalf("key %+v", st)
			}
			b := mode.Target{ID: "3003", Host: "::1", Port: a.Port}
			if name == mode.P25 {
				b.Host = "127.0.0.1"
				b.Port = 65536
			}
			if err = e.Select(ctx, name, &b); err == nil {
				t.Fatal("invalid tune unexpectedly worked")
			}
			t.Logf("retune error %v, state %v, reported target %+v", err, m.Status().State, m.Status().Target)
			for range 6 {
				e.WebFrame(o, 0, frame(1234))
			}
			g.step(6)
			time.Sleep(150 * time.Millisecond)
			st := lastWeb(o)
			t.Logf("web %+v, packets on A %d", st, len(got))
			if len(got) > 0 {
				t.Errorf("A received data after failed retune to B: %x", <-got)
			}
			wantWeb(t, st, WebEnded, WebWhyMode)
		})
	}
}
