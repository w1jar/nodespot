package dv

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// An RF call whose header comes late (an MMDVM hat's late entry:
// network.CallHeader.Keyed) goes to the link it was keyed up on or
// nowhere: after a retune or an unlink since, the mode refuses it with
// mode.ErrLinkChanged (a quiet refusal, like ErrCallConsumed) and sends
// the network nothing. A call keyed up after the change goes out.
func TestRFCallKeyedBeforeLinkChange(t *testing.T) {
	for _, name := range []string{mode.NXDN, mode.P25} {
		for _, change := range []string{"retune", "unlink and link again"} {
			t.Run(name+" "+change, func(t *testing.T) {
				tg := targets[name]
				m, n, _ := startFrames(t, name, tg.t, tg.codec)
				m.SetFrames(true)
				ctx := context.Background()
				keyed := m.Now()
				time.Sleep(2 * time.Millisecond)
				if change != "retune" {
					if err := m.Disconnect(ctx); err != nil {
						t.Fatal(err)
					}
					recvT(t, n.unl, "unlink")
				}
				if err := m.Connect(ctx, tg.t); err != nil {
					t.Fatal(err)
				}
				recvT(t, n.tunes, "tune")

				err := m.SendHeader(network.CallHeader{Src: "N1CALL", SrcID: 1997, Keyed: keyed})
				if !errors.Is(err, mode.ErrLinkChanged) || !errors.Is(err, mode.ErrCallConsumed) {
					t.Fatalf("SendHeader keyed before the change: %v, want ErrLinkChanged", err)
				}
				if err := m.SendFrame(network.VoiceFrame{Data: make([]byte, tg.frameN)}); err == nil {
					t.Error("a frame of the refused call was taken")
				}
				select {
				case h := <-n.starts:
					t.Fatalf("StartTX %+v of a call keyed up before the change", h)
				case <-time.After(50 * time.Millisecond):
				}

				if err := m.SendHeader(network.CallHeader{Src: "N1CALL", SrcID: 1997, Keyed: m.Now()}); err != nil {
					t.Fatalf("SendHeader keyed after the change: %v", err)
				}
				if h := recvT(t, n.starts, "StartTX"); h.SrcID != 1997 {
					t.Errorf("StartTX %+v", h)
				}
				if err := m.EndFrames(); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
