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

// Change the target during a second login while the old camp is still live.
// The only stream on the new socket should be the operator's latest request.
func TestIPSC3PrivateDuringRelogin(t *testing.T) {
	for _, tc := range []struct {
		id string
		tg int
	}{{"2345678", 2345678}} {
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
							if err := m.Connect(ctx, mode.Target{ID: tc.id, Private: true}); err != nil {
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
