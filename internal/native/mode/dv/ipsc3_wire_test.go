package dv

import (
	"context"
	"net"
	"reflect"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/network/homebrew"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// Over the real Homebrew client and a local master: after a link lapses and
// the master makes the node log in again, nothing is keyed up.
func TestIPSC3NoRelinkOnWire(t *testing.T) {
	c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	streams := make(chan *net.UDPAddr, 20)
	go func() {
		buf := make([]byte, 2048)
		for {
			n, a, e := c.ReadFromUDP(buf)
			if e != nil {
				return
			}
			if n < 8 {
				continue
			}
			switch string(buf[:4]) {
			case "RPTL", "RPTK", "RPTC", "RPTO":
				c.WriteToUDP(append([]byte("RPTACK"), buf[4:8]...), a)
			case "DMRD":
				if n >= 16 && buf[15]&0x3f == 0x22 && buf[8] == 0 && buf[9] == 12 && buf[10] == 48 { // voice terminator for TG 3120
					streams <- a
				}
			}
		}
	}()
	srv := mode.IPSC3Server{ID: "ipsc3-local", Hosts: []string{"127.0.0.1"}, Talkgroups: []mode.IPSC3Talkgroup{{TG: 3120, Slot: 1, CampTimeout: 3}}}
	opts := Options{AMBE: noAMBE{t}, NewNetwork: func(cfg ctl.NetConfig, id ctl.Identity) (network.Network, error) { return homebrew.New(cfg, id) }}
	m, err := New(mode.DMR, ipsc3Env(srv), mode.Settings{Values: ipsc3Vals(map[string]string{KeyAddress: c.LocalAddr().String(), KeyPassword: "example", KeyOptions: "backoff_min_ms=80"})}, opts)
	if err != nil {
		t.Fatal(err)
	}
	if err = m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	waitFor(t, "ready", func() bool { return m.Status().State == mode.StateReady })
	if err := m.Connect(context.Background(), mode.Target{ID: "3120"}); err != nil {
		t.Fatal(err)
	}
	peer := recvT(t, streams, "key-up")
	waitFor(t, "expired", func() bool { return m.Status().Note == LinkLapsedNote(3120) })
	c.WriteToUDP([]byte("MSTNAK\x00\x00\x00\x00"), peer)
	select {
	case <-streams:
		t.Fatal("new key-up on wire after expired link and relogin")
	case <-time.After(2 * time.Second):
		if m.Status().State != mode.StateConnected {
			t.Fatal("did not reconnect")
		}
	}
}

// A tune to TG 400 asked for while the mode logs in is the operator's own:
// the login sends its key-up (second review of try/ipsc3, at 14744fb).
func TestIPSC3ExplicitTuneDuringLogin(t *testing.T) {
	c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	opts := Options{AMBE: noAMBE{t}, NewNetwork: func(cfg ctl.NetConfig, id ctl.Identity) (network.Network, error) { return homebrew.New(cfg, id) }}
	m, err := New(mode.DMR, mode.Env{Callsign: "N0CALL"}, mode.Settings{Values: ipsc3Vals(map[string]string{KeyServer: ServerIPSC3, KeyAddress: c.LocalAddr().String(), KeyPassword: "example"})}, opts)
	if err != nil {
		t.Fatal(err)
	}
	if err = m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	if err = m.Connect(context.Background(), mode.Target{ID: "400"}); err != nil {
		t.Fatal(err)
	}
	if err = c.SetReadDeadline(time.Now().Add(1500 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 2048)
	for {
		n, a, e := c.ReadFromUDP(b)
		if e != nil {
			t.Fatalf("waiting for TG 400 after login: %v, state %v, target %s", e, m.Status().State, targetID(m))
		}
		if n < 8 {
			continue
		}
		switch string(b[:4]) {
		case "RPTL", "RPTK", "RPTC", "RPTO":
			if _, err := c.WriteToUDP(append([]byte("RPTACK"), b[4:8]...), a); err != nil {
				t.Fatal(err)
			}
		case "DMRD":
			if n >= 16 && b[8] == 0 && b[9] == 1 && b[10] == 144 { // destination 400
				return
			}
		}
	}
}

// A tune made during a new login, while the old link is still up, is the
// only key-up after it: the talkgroup it replaced is not linked first (third
// review of try/ipsc3, at b9b3f66). A tune to the talkgroup still linked is
// keyed once, as without a tune.
func TestIPSC3ReplaceDuringRelogin(t *testing.T) {
	for _, tc := range []struct {
		id string
		tg int
	}{{"400", 400}, {"3121", 3121}, {"3120", 3120}} {
		t.Run(tc.id, func(t *testing.T) {
			c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			opts := Options{AMBE: noAMBE{t}, NewNetwork: func(cfg ctl.NetConfig, id ctl.Identity) (network.Network, error) { return homebrew.New(cfg, id) }}
			s := mode.Settings{Values: ipsc3Vals(map[string]string{KeyServer: ServerIPSC3, KeyAddress: c.LocalAddr().String(), KeyPassword: "example", KeyOptions: "backoff_min_ms=100"})}
			m, err := New(mode.DMR, mode.Env{Callsign: "N0CALL"}, s, opts)
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			if err := m.Start(ctx); err != nil {
				t.Fatal(err)
			}
			defer m.Stop()
			var logins int
			var got []int
			if err := c.SetReadDeadline(time.Now().Add(4 * time.Second)); err != nil {
				t.Fatal(err)
			}
			buf := make([]byte, 2048)
			for {
				n, peer, err := c.ReadFromUDP(buf)
				if err != nil {
					if len(got) > 0 && err.(net.Error).Timeout() {
						break
					}
					t.Fatal(err)
				}
				if n < 8 || string(buf[:5]) == "RPTCL" {
					continue
				}
				switch string(buf[:4]) {
				case "RPTL", "RPTK", "RPTC", "RPTO":
					if string(buf[:4]) == "RPTL" {
						logins++
						if logins == 2 {
							waitFor(t, "reconnecting", func() bool { return m.Status().State == mode.StateStarting })
							if err := m.Connect(ctx, mode.Target{ID: tc.id}); err != nil {
								t.Fatal(err)
							}
						}
					}
					if _, err := c.WriteToUDP(append([]byte("RPTACK"), buf[4:8]...), peer); err != nil {
						t.Fatal(err)
					}
					if logins == 1 && string(buf[:4]) == "RPTC" {
						waitFor(t, "initial login", func() bool { return m.Status().State == mode.StateReady })
						if err := m.Connect(ctx, mode.Target{ID: "3120"}); err != nil {
							t.Fatal(err)
						}
					}
				case "DMRD":
					if n < 16 || buf[15]&0x3f != 0x22 {
						continue
					}
					tg := int(buf[8])<<16 | int(buf[9])<<8 | int(buf[10])
					if logins == 1 {
						if tg != 3120 {
							t.Fatalf("initial target %d", tg)
						}
						if _, err := c.WriteToUDP([]byte("MSTNAK\x00\x00\x00\x00"), peer); err != nil {
							t.Fatal(err)
						}
					} else {
						got = append(got, tg)
						if err := c.SetReadDeadline(time.Now().Add(350 * time.Millisecond)); err != nil {
							t.Fatal(err)
						}
					}
				}
			}
			if !reflect.DeepEqual(got, []int{tc.tg}) {
				t.Errorf("key-ups after login %v, want [%d]", got, tc.tg)
			}
		})
	}
}
