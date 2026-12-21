package mmdvm_test

import (
	"bytes"
	"context"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
	_ "github.com/w1jar/nodespot/internal/dv/network/nxdn"
	"github.com/w1jar/nodespot/internal/dv/network/p25"
	"github.com/w1jar/nodespot/internal/dv/nxdn"
	"github.com/w1jar/nodespot/internal/dv/p25air"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm/fake"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// Pause the encoder after a previous call has ended on A. Real network
// clients still handle every packet, Tune, StartTX and WriteVoice.
type queueSlowEnd struct {
	network.Network
	entered, resume chan struct{}
	once            sync.Once
	ctx             context.Context
}

func (g *queueSlowEnd) EndTX(call uint64) error {
	err := g.Network.EndTX(call)
	g.once.Do(func() {
		close(g.entered)
		select {
		case <-g.resume:
		case <-g.ctx.Done():
		}
	})
	return err
}

// Observe the RF endpoint finishing queueing the held call.
type queueSeen struct {
	*dv.Mode
	queued chan struct{}
}

func (q *queueSeen) EndFrames() error {
	err := q.Mode.EndFrames()
	select {
	case q.queued <- struct{}{}:
	default:
	}
	return err
}

// A held call whose header was taken while linked to reflector A, but
// that waits in the encoder (behind the end of an earlier call) until
// after a retune to B, goes nowhere: it belongs to A's link session
// (network.SessionTX), on NXDN and P25 as on D-Star. Real network
// clients and two loopback reflectors; from the 53825e8 review.
//
// Delay the encoder so that key-up, header acceptance and all voice
// frames precede the retune, but the new StartTX follows it.
func TestHatRXRetuneWithQueuedCall(t *testing.T) {
	for _, name := range []string{mode.NXDN, mode.P25} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			t.Cleanup(cancel)

			open := func() (int, <-chan []byte) {
				c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { c.Close() })
				packets := make(chan []byte, 128)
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
						select {
						case packets <- b:
						case <-ctx.Done():
							return
						}
					}
				}()

				return c.LocalAddr().(*net.UDPAddr).Port, packets
			}
			portA, _ := open()
			portB, after := open()
			g := &queueSlowEnd{entered: make(chan struct{}), resume: make(chan struct{}), ctx: ctx}
			makeNet := func(c ctl.NetConfig, id ctl.Identity) (network.Network, error) {
				n, err := network.New(c, id)
				if err != nil {
					return nil, err
				}
				g.Network = n
				if sn, ok := n.(network.SessionTX); ok {
					return struct {
						network.Network
						network.SessionTX
					}{g, sn}, nil
				}
				return g, nil
			}
			m, err := dv.New(name, mode.Env{Callsign: "N0CALL", DMRID: 1234567, NXDNID: 1997}, mode.Settings{}, dv.Options{NewNetwork: makeNet, TxTimeout: time.Hour})
			if err != nil {
				t.Fatal(err)
			}
			if err = m.Start(ctx); err != nil {
				t.Fatal(err)
			}
			defer m.Stop()
			defer cancel() // unblock the encoder before Stop if the test fails

			tune := func(id string, port int) {
				if err = m.Connect(ctx, mode.Target{ID: id, Host: "127.0.0.1", Port: port}); err != nil {
					t.Fatal(err)
				}
				for m.Status().State != mode.StateConnected {
					select {
					case <-ctx.Done():
						t.Fatalf("link %+v", m.Status())
					case <-time.After(time.Millisecond):
					}
				}

			}
			tune("2002", portA)
			modem := fake.New(fake.Options{AnyFrequency: true})
			s := fastSettings(modem, false)
			s.Freq = rxFreq
			s.AllowTX = false
			s.RXOnly = true
			s.P25NAC = 0x293
			s.Hat = mmdvm.ModeNXDN
			codec := network.CodecAMBE
			if name == mode.P25 {
				s.Hat = mmdvm.ModeP25
				codec = network.CodecIMBE
			}
			d := mmdvm.New(s)
			ep := rf.New(d, rf.Config{ReceiveOnly: true, Codec: codec})
			q := &queueSeen{Mode: m, queued: make(chan struct{}, 1)}
			if err := ep.Link(2, q); err != nil {
				t.Fatal(err)
			}
			run, stop := context.WithCancel(ctx)
			done := make(chan error, 1)
			go func() { done <- ep.Run(run) }()
			defer func() { stop(); <-done }()
			if err := modem.Wait(ctx, func() bool { return d.Status().Open }); err != nil {
				t.Fatal(err)
			}

			if err := m.SendHeader(network.CallHeader{SrcID: 4321, TG: 2002}); err != nil {
				t.Fatal(err)
			}
			if err := m.EndFrames(); err != nil {
				t.Fatal(err)
			}
			select {
			case <-g.entered:
			case <-ctx.Done():
				t.Fatal("encoder did not reach EndTX")
			}
			if name == mode.NXDN {
				if err := modem.InjectNXDN(mmdvm.PayloadToRF(nxNoID(0))); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := modem.InjectP25(p25LDU1(p25Grant(), 0)); err != nil {
					t.Fatal(err)
				}
			}
			time.Sleep(80 * time.Millisecond)

			if name == mode.NXDN {
				if err := modem.InjectNXDN(mmdvm.PayloadToRF(nxdn.BuildHeader(nxdn.NewVCall(1997, 2002, true).TxRel(), 0))); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := modem.InjectP25(p25air.EncodeTDU(mmdvm.DefaultP25NAC)); err != nil {
					t.Fatal(err)
				}
			}
			select {
			case <-q.queued:
			case <-ctx.Done():
				t.Fatal("held call did not queue")
			}
			tune("3003", portB)
			close(g.resume)
			timeout := time.After(650 * time.Millisecond)
			n := 0
			for {
				select {
				case b := <-after:
					if name == mode.NXDN {
						if len(b) != 43 {
							continue
						}
						p, err := nxdn.ParsePayload(b[10:])
						if err != nil {
							t.Fatal(err)
						}
						for _, v := range p.Frames {
							if !bytes.Equal(v[:], ambeN(n)) {
								t.Fatal("unexpected voice")
							}
							n++
						}
					} else if _, v, ok := p25.ParseRecord(b, nil); ok {
						if !bytes.Equal(v[:], imbeN(n)) {
							t.Fatal("unexpected voice")
						}
						n++
					}
				case <-timeout:
					if n != 0 {
						t.Errorf("reflector B received %d pre-retune voice frames meant for reflector A", n)
					}
					return
				}
			}
		})
	}
}
