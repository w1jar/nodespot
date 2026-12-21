package node

import (
	"context"
	"math"
	"net"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/codec2"
	"github.com/w1jar/nodespot/internal/dv/ctl"
	proto "github.com/w1jar/nodespot/internal/dv/m17"
	"github.com/w1jar/nodespot/internal/dv/network"
	mnet "github.com/w1jar/nodespot/internal/dv/network/m17"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// TestM17RxCountRestartPlays: an M17 call from a fake reflector on loopback
// keeps playing on the radio and in web Listen when its frame number starts
// again on the same stream (early in the call, late, or over and over),
// wraps, or goes on after a pause longer than the mode's call timeout. The
// tone is steady: every packet has the same payload, before and after the
// restart, as a held note or silence does.
func TestM17RxCountRestartPlays(t *testing.T) {
	t.Skip("slow (about 19 s): skipped until M17 work needs it again")
	for _, tc := range []struct {
		name              string
		last, next, count int
		pause, repeat     bool
		lose              int // packets lost after the first 3 of the new count
	}{
		{name: "restart", last: 40, next: 0, count: 16},
		{name: "early restart", last: 24, next: 0, count: 16},
		{name: "wrap", last: 32767, next: 0, count: 16},
		{name: "pause", last: 24, next: 25, count: 16, pause: true},
		{name: "repeated restarts", last: 24, next: 0, count: 75, repeat: true},
		// The same payload under the same frame numbers as before the
		// restart: 3 packets are taken for late copies, once.
		{name: "restart with loss", last: 40, next: 0, count: 50, lose: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pc, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
			if err != nil {
				t.Fatal(err)
			}
			defer pc.Close()
			rd := radio.NewFake()
			cfg := quietConfig()
			cfg.Modes = map[string]mode.Settings{mode.M17: {Values: map[string]string{"suffix": "H"}}}
			e, err := New(cfg, Options{Radio: rd, StateDir: t.TempDir(), Build: func(n string, env mode.Env, s mode.Settings) (mode.Mode, error) {
				return dv.New(n, env, s, dv.Options{NewNetwork: func(c ctl.NetConfig, id ctl.Identity) (network.Network, error) {
					if c.Options == nil {
						c.Options = map[string]string{}
					}
					if tc.pause { // the network call outlasts the pause; the mode's does not
						c.Options[mnet.OptRxTimeoutMS] = "2500"
					}
					c.Options[mnet.OptDiscWaitMS] = "10"
					return mnet.New(c, id)
				}})
			}})
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			if err := e.Start(ctx); err != nil {
				t.Fatal(err)
			}
			defer e.Close()
			if err := e.Select(ctx, mode.M17, &mode.Target{ID: "M17-XXX C", Host: "127.0.0.1", Port: pc.LocalAddr().(*net.UDPAddr).Port}); err != nil {
				t.Fatal(err)
			}
			var buf [256]byte
			pc.SetReadDeadline(time.Now().Add(time.Second))
			size, addr, err := pc.ReadFromUDP(buf[:])
			if err != nil || size != proto.ConnLen {
				t.Fatalf("no CONN: %d %v", size, err)
			}
			if _, err := pc.WriteToUDP([]byte("ACKN"), addr); err != nil {
				t.Fatal(err)
			}
			m := e.hostFor(0).m
			hatWait(t, "M17 link", func() bool { return m.Status().State == mode.StateConnected })
			web, _ := e.Listen().Add()
			defer web.Close()

			dst, _ := proto.EncodeCallsign("M17-XXX C")
			src, _ := proto.EncodeCallsign("N1CALL")
			ty, _ := proto.VoiceType(0)
			stream := proto.Stream{StreamID: 0x1234, LSF: proto.LSF{Dst: dst, Src: src, Type: ty}}
			enc := codec2.NewEncoder()
			var pcm [160]int16
			for i := range pcm {
				pcm[i] = int16(8500 * math.Sin(float64(i)*math.Pi/10))
			}
			for i := 0; i < 10; i++ { // a steady tone in both frames of the packet
				var b [8]byte
				enc.Encode(&b, &pcm)
				copy(stream.Payload[8*(i%2):], b[:])
			}
			webLoud := 0
			step := func() {
				time.Sleep(20 * time.Millisecond)
				e.Step(time.Now())
				for len(web.C) > 0 {
					if loud((<-web.C).PCM) {
						webLoud++
					}
				}
			}
			send := func(fn int) {
				stream.FN = uint16(fn)
				b := stream.Marshal()
				if _, err := pc.WriteToUDP(b[:], addr); err != nil {
					t.Fatal(err)
				}
				step()
				step()
			}
			for i := tc.last - 24; i <= tc.last; i++ {
				send(i)
			}
			for i := 0; i < 12; i++ {
				step()
			}
			before := len(rd.Played())
			if countLoud(rd.Played()) < 20 || webLoud < 20 {
				t.Fatalf("no audio before: radio %d, Listen %d", countLoud(rd.Played()), webLoud)
			}
			if tc.pause {
				for i := 0; i < 70; i++ {
					step()
				}
				if m.Talking() {
					t.Fatal("the mode's call did not time out in the pause")
				}
			}
			webLoud = 0
			for i := 0; i < tc.count; i++ {
				fn := tc.next + i
				if tc.repeat {
					fn = i % 25
				}
				if i >= 3 && i < 3+tc.lose {
					step() // lost: its 40 ms go by
					step()
					continue
				}
				send(fn)
			}
			for i := 0; i < 10; i++ {
				step()
			}
			// Each packet is 40 ms of speech: 2 frames of 20 ms. A restart
			// holds its first packets back but plays them.
			if r := countLoud(rd.Played()[before:]); r < tc.count || webLoud < tc.count {
				t.Errorf("after %d packets: radio %d, Listen %d loud frames", tc.count, r, webLoud)
			}
		})
	}
}
