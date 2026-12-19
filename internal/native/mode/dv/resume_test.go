// SPDX-License-Identifier: GPL-3.0-or-later

package dv

import (
	"context"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
)

func newM17Mode(t *testing.T) (*Mode, *fakeNet) {
	t.Helper()
	fn := &fakeNet{codec: network.CodecC2, ran: make(chan struct{})}
	s := mode.Settings{Values: base[mode.M17], Reflectors: reflectors}
	m, err := New(mode.M17, mode.Env{Callsign: "n0call"}, s, Options{
		NewNetwork: func(ctl.NetConfig, ctl.Identity) (network.Network, error) { return fn, nil },
		AMBE:       fakeAMBE{}, RxSilence: 80 * time.Millisecond, TxTimeout: time.Hour,
		Tick: 5 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Stop() })
	<-fn.ran
	if err := m.Connect(context.Background(), targets[mode.M17].t); err != nil {
		t.Fatal(err)
	}
	fn.sink.Login(ctl.LoginOK, "linked")
	waitFor(t, "connected", func() bool { return m.Status().State == mode.StateConnected })
	return m, fn
}

func c2(call uint64) network.VoiceFrame {
	return network.VoiceFrame{Call: call, Codec: network.CodecC2, Data: make([]byte, 8)}
}

func drain(m *Mode) {
	for {
		select {
		case <-m.Recv():
		case <-time.After(30 * time.Millisecond):
			return
		}
	}
}

func gotAudio(m *Mode) bool {
	select {
	case <-m.Recv():
		return true
	case <-time.After(300 * time.Millisecond):
		return false
	}
}

// TestRxResumedAfterSilence is the M17 dropout: a pause in the packets
// longer than RxSilence ended the call here while the network, whose own
// silence timer runs separately, kept it. Its later frames belonged to a
// call that was no longer on and were dropped, so the rest of the
// transmission was silent on the radio and in the browser.
func TestRxResumedAfterSilence(t *testing.T) {
	m, fn := newM17Mode(t)
	fn.sink.Header(network.CallHeader{Call: 60, Src: "N1CALL", Room: "M17-XXX C"})
	waitFor(t, "talking", m.Talking)
	fn.sink.Voice(c2(60))
	if !gotAudio(m) {
		t.Fatal("no audio")
	}
	waitFor(t, "rx silence", func() bool { return !m.Talking() })
	drain(m)

	fn.sink.Voice(c2(60)) // the network is still in the call
	waitFor(t, "resumed", m.Talking)
	if !gotAudio(m) {
		t.Fatal("the frames after the pause were dropped")
	}
	if tk := m.Status().Talker; tk == nil || tk.Callsign != "N1CALL" || tk.Target != "M17-XXX C" {
		t.Fatalf("talker %+v", tk)
	}
	waitFor(t, "rx silence 2", func() bool { return !m.Talking() })
	drain(m)

	// The network ends the call: a stray frame of it does not start it again.
	fn.sink.End(60)
	time.Sleep(20 * time.Millisecond)
	fn.sink.Voice(c2(60))
	if gotAudio(m) || m.Talking() {
		t.Fatal("a call the network ended was started again")
	}
}

// A call cut by the node's own transmission is not resumed by its frames.
func TestRxCutByTxNotResumed(t *testing.T) {
	m, fn := newM17Mode(t)
	fn.sink.Header(network.CallHeader{Call: 61, Src: "N1CALL", Room: "M17-XXX C"})
	waitFor(t, "talking", m.Talking)
	var f audio.Frame
	m.Send(f)
	if m.Talking() {
		t.Fatal("transmission did not cut the received call")
	}
	m.EndTx()
	waitFor(t, "end tx", func() bool { _, _, _, e := fn.snapshot(); return len(e) == 1 })
	drain(m)
	fn.sink.Voice(c2(61))
	if gotAudio(m) || m.Talking() {
		t.Fatal("a call cut by transmission was started again")
	}
}
