package dv

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// An RF call with no target tuned is refused with ErrNotLoggedIn until a
// login network has logged in, then it passes on its own talkgroup.
func TestSendHeaderBeforeLogin(t *testing.T) {
	n := newChanNet(network.CodecAMBE)
	m, err := New(mode.BM, mode.Env{Callsign: "N0CALL"}, mode.Settings{Values: base[mode.BM]}, Options{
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
	sink := recvT(t, n.ran, "network run")
	err = m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 9})
	if !errors.Is(err, ErrNotLoggedIn) || errors.Is(err, ErrNotLinked) || !errors.Is(err, mode.ErrNothingLinked) {
		t.Fatalf("SendHeader before login: %v", err)
	}
	if !strings.Contains(err.Error(), "not logged in yet") {
		t.Fatalf("message %q", err)
	}
	sink.Login(ctl.LoginOK, "")
	waitFor(t, "logged in", func() bool { m.mu.Lock(); defer m.mu.Unlock(); return m.loggedIn })
	if err := m.SendHeader(network.CallHeader{SrcID: 1234567, TG: 9}); err != nil {
		t.Fatalf("SendHeader after login: %v", err)
	}
	if h := recvT(t, n.starts, "StartTX"); h.TG != 9 {
		t.Errorf("StartTX %+v", h)
	}
	// The RF call to TG 9 tuned the mode to it. Unlinked, there is nothing to send on.
	_ = m.EndFrames()
	if err := m.Disconnect(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := m.SendHeader(network.CallHeader{SrcID: 1234567}); !errors.Is(err, ErrNotLinked) {
		t.Errorf("SendHeader with no talkgroup: %v", err)
	}
}

// A login that stays pending says why it may: another device on the same ID.
func TestLoginLateHint(t *testing.T) {
	for _, tc := range []struct{ name, want string }{
		{mode.BM, "BrandMeister keeps the first login"},
		{mode.TGIF, "the master keeps the first login"},
		{mode.DMR, "the master keeps the first login"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fn := &fakeNet{codec: network.CodecAMBE, login: true, ran: make(chan struct{})}
			m, err := New(tc.name, mode.Env{Callsign: "N0CALL"}, mode.Settings{Values: base[tc.name]}, Options{
				NewNetwork: func(ctl.NetConfig, ctl.Identity) (network.Network, error) { return fn, nil },
				AMBE:       fakeAMBE{}, LoginWait: 20 * time.Millisecond, Tick: 5 * time.Millisecond,
			})
			if err != nil {
				t.Fatal(err)
			}
			_ = m.Start(context.Background())
			<-fn.ran
			_ = m.Connect(context.Background(), mode.Target{ID: "91"})
			waitFor(t, "login wait error", func() bool { return strings.Contains(m.Status().Error, "not logged in yet") })
			e := m.Status().Error
			if !strings.Contains(e, "is another device logged in with the same DMR ID?") || !strings.Contains(e, tc.want) {
				t.Fatalf("error %q", e)
			}
			if tc.name != mode.BM && strings.Contains(e, "BrandMeister") {
				t.Fatalf("error %q names BrandMeister", e)
			}
			_ = m.Stop()
		})
	}
}
