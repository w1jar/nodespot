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

// Hold the network goroutine immediately before or after posting LoginOK.
// This chooses a scheduling order without changing the client's tune or relink code.
type pausedNetwork struct {
	*homebrew.Net
	after          bool
	paused, resume chan struct{}
}
type pausedSink struct {
	network.Sink
	client *pausedNetwork
	ctx    context.Context
}

func (r *pausedNetwork) Run(ctx context.Context, s network.Sink) error {
	return r.Net.Run(ctx, &pausedSink{s, r, ctx})
}
func (s *pausedSink) Login(st ctl.LoginState, detail string) {
	if st != ctl.LoginOK {
		s.Sink.Login(st, detail)
		return
	}
	if s.client.after {
		s.Sink.Login(st, detail)
	}
	select {
	case s.client.paused <- struct{}{}:
	case <-s.ctx.Done():
		return
	}
	select {
	case <-s.client.resume:
	case <-s.ctx.Done():
		return
	}
	if !s.client.after {
		s.Sink.Login(st, detail)
	}
}

func TestIPSC3LoginBoundary(t *testing.T) {
	for _, tc := range []struct {
		id    string
		tg    int
		after bool
	}{{"400", 400, false}, {"3120", 3120, true}} {
		t.Run(tc.id, func(t *testing.T) {
			c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			pause, resume := make(chan struct{}, 1), make(chan struct{})
			opts := Options{AMBE: noAMBE{t}, NewNetwork: func(cfg ctl.NetConfig, id ctl.Identity) (network.Network, error) {
				n, err := homebrew.New(cfg, id)
				if err != nil {
					return nil, err
				}
				return &pausedNetwork{n, tc.after, pause, resume}, nil
			}}
			m, err := New(mode.DMR, mode.Env{Callsign: "N0CALL"}, mode.Settings{Values: ipsc3Vals(map[string]string{KeyServer: ServerIPSC3, KeyAddress: c.LocalAddr().String(), KeyPassword: "example"})}, opts)
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			if err = m.Start(ctx); err != nil {
				t.Fatal(err)
			}
			defer m.Stop()
			if err = c.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
				t.Fatal(err)
			}
			var got []int
			buf := make([]byte, 2048)
			for {
				n, a, e := c.ReadFromUDP(buf)
				if e != nil {
					if len(got) > 0 && e.(net.Error).Timeout() {
						break
					}
					t.Fatal(e)
				}
				if n < 8 {
					continue
				}
				kind := string(buf[:4])
				switch kind {
				case "RPTL", "RPTK", "RPTC", "RPTO":
					if _, err = c.WriteToUDP(append([]byte("RPTACK"), buf[4:8]...), a); err != nil {
						t.Fatal(err)
					}
					if kind == "RPTC" {
						select {
						case <-pause:
						case <-time.After(2 * time.Second):
							t.Fatal("no login")
						}
						if tc.after {
							waitFor(t, "ready", func() bool { return m.Status().State == mode.StateReady })
						}
						if err = m.Connect(ctx, mode.Target{ID: tc.id}); err != nil {
							t.Fatal(err)
						}
						close(resume)
					}
				case "DMRD":
					if n < 16 || buf[15]&0x3f != 0x22 {
						continue
					}
					tg := int(buf[8])<<16 | int(buf[9])<<8 | int(buf[10])
					got = append(got, tg)
					if err = c.SetReadDeadline(time.Now().Add(350 * time.Millisecond)); err != nil {
						t.Fatal(err)
					}
				}
			}
			if !reflect.DeepEqual(got, []int{tc.tg}) {
				t.Errorf("one tune produced key-ups %v, want [%d]", got, tc.tg)
			}
		})
	}
}
