package dv

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// dmrModes are the modes that retune from an RF call.
var dmrModes = []string{mode.BM, mode.TGIF, mode.DMR}

func quiet[T any](t *testing.T, ch <-chan T, what string) {
	t.Helper()
	select {
	case v := <-ch:
		t.Errorf("unexpected %s: %v", what, v)
	case <-time.After(100 * time.Millisecond):
	}
}

func targetID(m *Mode) string {
	if tg := m.Status().Target; tg != nil {
		return tg.ID
	}
	return ""
}

// An RF group call to another talkgroup retunes first, then sends to it.
func TestRFRetune(t *testing.T) {
	for _, name := range dmrModes {
		t.Run(name, func(t *testing.T) {
			m, n, _ := startFrames(t, name, mode.Target{ID: "91"}, network.CodecAMBE)
			var mu sync.Mutex
			var told []*mode.Target
			m.OnRetune(func(tg *mode.Target) { mu.Lock(); told = append(told, tg); mu.Unlock() })
			if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 3100, Slot: 2}); err != nil {
				t.Fatal(err)
			}
			// The tune is complete before the header is queued.
			if tu := recvT(t, n.tunes, "retune"); tu.TG != 3100 || tu.Private {
				t.Errorf("retune %+v", tu)
			}
			if h := recvT(t, n.starts, "StartTX"); h.TG != 3100 || h.Private {
				t.Errorf("StartTX %+v", h)
			}
			if got := targetID(m); got != "3100" {
				t.Errorf("target %q after retune", got)
			}
			if st := m.Status(); st.State != mode.StateConnected || st.Detail != "TG 3100" && st.Detail != "TG 3100 · tuned 15 min" {
				t.Errorf("status %+v", st)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(told) != 1 || told[0] == nil || told[0].ID != "3100" {
				t.Errorf("OnRetune %+v", told)
			}
			// The next call, without a talkgroup, goes to the new target.
			_ = m.EndFrames()
			recvT(t, n.ends, "EndTX")
			if err := m.SendHeader(network.CallHeader{SrcID: 1234567}); err != nil {
				t.Fatal(err)
			}
			if h := recvT(t, n.starts, "StartTX"); h.TG != 3100 {
				t.Errorf("StartTX %+v", h)
			}
			quiet(t, n.tunes, "tune")
		})
	}
}

func TestRFSameTalkgroupDoesNotRetune(t *testing.T) {
	m, n, _ := startFrames(t, mode.BM, mode.Target{ID: "91"}, network.CodecAMBE)
	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 91}); err != nil {
		t.Fatal(err)
	}
	if h := recvT(t, n.starts, "StartTX"); h.TG != 91 {
		t.Errorf("StartTX %+v", h)
	}
	quiet(t, n.tunes, "tune")
}

func TestRFPrivateCallDoesNotRetune(t *testing.T) {
	m, n, _ := startFrames(t, mode.BM, mode.Target{ID: "91"}, network.CodecAMBE)
	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 2345, Private: true}); err != nil {
		t.Fatal(err)
	}
	if h := recvT(t, n.starts, "StartTX"); h.TG != 2345 || !h.Private {
		t.Errorf("StartTX %+v", h)
	}
	// The parrot, even keyed as a group call, is left as it is.
	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 9990}); err != nil {
		t.Fatal(err)
	}
	if h := recvT(t, n.starts, "StartTX"); h.TG != 9990 || !h.Private {
		t.Errorf("StartTX %+v", h)
	}
	quiet(t, n.tunes, "tune")
	if got := targetID(m); got != "91" {
		t.Errorf("target %q", got)
	}
}

func TestRFUnlink(t *testing.T) {
	for _, name := range dmrModes {
		t.Run(name, func(t *testing.T) {
			m, n, _ := startFrames(t, name, mode.Target{ID: "91"}, network.CodecAMBE)
			var mu sync.Mutex
			calls, last := 0, &mode.Target{}
			m.OnRetune(func(tg *mode.Target) { mu.Lock(); calls, last = calls+1, tg; mu.Unlock() })
			err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 4000})
			if !errors.Is(err, mode.ErrCallConsumed) {
				t.Fatalf("SendHeader: %v", err)
			}
			recvT(t, n.unl, "Unlink")
			if got := targetID(m); got != "" {
				t.Errorf("target %q after unlink", got)
			}
			if st := m.Status(); st.State != mode.StateReady {
				t.Errorf("state %v", st.State)
			}
			mu.Lock()
			if calls != 1 || last != nil {
				t.Errorf("OnRetune %d %+v", calls, last)
			}
			mu.Unlock()
			// Nothing was sent: the next call is the first transmission.
			if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 3100}); err != nil {
				t.Fatal(err)
			}
			if h := recvT(t, n.starts, "StartTX"); h.TG != 3100 {
				t.Errorf("first StartTX %+v", h)
			}
			// With nothing linked, TG 4000 has nothing to unlink and is still not passed on.
			_ = m.EndFrames()
			if err := m.Disconnect(context.Background()); err != nil {
				t.Fatal(err)
			}
			recvT(t, n.unl, "Unlink")
			if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 4000}); !errors.Is(err, mode.ErrCallConsumed) {
				t.Errorf("SendHeader: %v", err)
			}
			quiet(t, n.unl, "second unlink")
		})
	}
}

// A private call to TG 4000 unlinks like a group call to it; a private call to
// any other number retunes nothing.
func TestRFPrivateUnlink(t *testing.T) {
	for _, name := range dmrModes {
		t.Run(name, func(t *testing.T) {
			m, n, _ := startFrames(t, name, mode.Target{ID: "91"}, network.CodecAMBE)
			err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 4000, Private: true})
			if !errors.Is(err, mode.ErrCallConsumed) {
				t.Fatalf("SendHeader: %v", err)
			}
			recvT(t, n.unl, "Unlink")
			if got := targetID(m); got != "" {
				t.Errorf("target %q after unlink", got)
			}
			quiet(t, n.starts, "StartTX")
		})
	}
}

// A network call that is playing is not cut into a retune: the call keeps the
// old behavior (it goes out with its own talkgroup, the target stays).
func TestRFCallDuringNetworkRXDoesNotRetune(t *testing.T) {
	m, n, sink := startFrames(t, mode.BM, mode.Target{ID: "91"}, network.CodecAMBE)
	sink.Header(network.CallHeader{Call: 50, SrcID: 2345678, TG: 91})
	waitFor(t, "rx", m.Talking)
	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 3100}); err != nil {
		t.Fatal(err)
	}
	if h := recvT(t, n.starts, "StartTX"); h.TG != 3100 {
		t.Errorf("StartTX %+v", h)
	}
	quiet(t, n.tunes, "tune")
	if got := targetID(m); got != "91" {
		t.Errorf("target %q", got)
	}
	// TG 4000 during network audio does not unlink either.
	_ = m.EndFrames()
	recvT(t, n.ends, "EndTX")
	sink.Header(network.CallHeader{Call: 51, SrcID: 2345678, TG: 91})
	waitFor(t, "rx", m.Talking)
	_ = m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 4000})
	quiet(t, n.unl, "unlink")
}

// settleNet is a network that tunes in the background.
type settleNet struct {
	*chanNet
	release chan struct{}
	waited  chan struct{}
}

func (n *settleNet) WaitTuned(ctx context.Context) error {
	n.waited <- struct{}{}
	select {
	case <-n.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// A network that finishes its tune in the background (DMR - Other logs in
// again) holds the call's header until it has.
func TestRFRetuneWaitsForSettlingNetwork(t *testing.T) {
	n := &settleNet{chanNet: newChanNet(network.CodecAMBE), release: make(chan struct{}), waited: make(chan struct{}, 4)}
	m, err := New(mode.DMR, mode.Env{Callsign: "N0CALL"}, mode.Settings{Values: base[mode.DMR]}, Options{
		NewNetwork: func(ctl.NetConfig, ctl.Identity) (network.Network, error) { return n, nil },
		AMBE:       noAMBE{t}, TxTimeout: time.Hour, RxSilence: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Stop() })
	sink := recvT(t, n.ran, "run")
	if err := m.Connect(context.Background(), mode.Target{ID: "91"}); err != nil {
		t.Fatal(err)
	}
	sink.Login(ctl.LoginOK, "")
	recvT(t, n.tunes, "tune")

	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 3100}); err != nil {
		t.Fatal(err)
	}
	recvT(t, n.tunes, "retune")
	recvT(t, n.waited, "WaitTuned")
	quiet(t, n.starts, "StartTX before the network settled")
	// The master logs in again: the mode is pending for a moment.
	sink.Login(ctl.LoginPending, "")
	close(n.release)
	if h := recvT(t, n.starts, "StartTX"); h.TG != 3100 {
		t.Errorf("StartTX %+v", h)
	}
}

// The talk-through talkgroup has no meaning on a DMR network: a group call to
// TG 7 tunes the mode to TG 7 like any other.
func TestRFTalkThroughTalkgroupIsAnOrdinaryTG(t *testing.T) {
	for _, name := range dmrModes {
		t.Run(name, func(t *testing.T) {
			m, n, _ := startFrames(t, name, mode.Target{ID: "91"}, network.CodecAMBE)
			if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: mode.DefaultTalkTG, Slot: 2}); err != nil {
				t.Fatal(err)
			}
			if tu := recvT(t, n.tunes, "retune"); tu.TG != mode.DefaultTalkTG {
				t.Errorf("retune %+v", tu)
			}
			if got := targetID(m); got != "7" {
				t.Errorf("target %q", got)
			}
		})
	}
}

// A BrandMeister tune to the Parrot is a private call, whatever the favorite says.
func TestBMParrotTuneIsPrivate(t *testing.T) {
	m, n, _ := startFrames(t, mode.BM, mode.Target{ID: "91"}, network.CodecAMBE)
	if err := m.Connect(context.Background(), mode.Target{ID: "9990"}); err != nil {
		t.Fatal(err)
	}
	if tu := recvT(t, n.tunes, "tune"); tu.TG != 9990 || !tu.Private {
		t.Errorf("tune %+v", tu)
	}
	if tg := m.Status().Target; tg == nil || !tg.Private {
		t.Errorf("target %+v", tg)
	}
	d := def{name: mode.TGIF, target: targetTG}
	if nt, err := d.netTarget(mode.Settings{}, ctl.NetConfig{}, mode.Target{ID: "9990"}); err != nil || nt.Private {
		t.Errorf("TGIF %+v %v", nt, err)
	}
}
