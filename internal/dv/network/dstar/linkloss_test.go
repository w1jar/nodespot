// SPDX-License-Identifier: GPL-3.0-or-later

package dstar

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	proto "github.com/w1jar/nodespot/internal/dv/dstar"
	"github.com/w1jar/nodespot/internal/dv/network"
)

// Review of dda88a1e, finding 1: a lost link ended the transmission on the
// network (tx dropped) but not its link session, so a browser push-to-talk
// bound to that session went on, its audio coded by the chip and sent
// nowhere, even across a relink. Losing the link ends the session: the
// reflector's own unlink, the watchdog, and a refused login. TxReady says
// whether a transmission could start now.

// sessionEnded fails unless the session keyed on, was, has ended.
func sessionEnded(t *testing.T, n *Net, was uint64, what string) {
	t.Helper()
	if n.Session() == was {
		t.Fatalf("%s: the session did not end", what)
	}
	if err := n.StartTXIn(was, network.CallHeader{Call: 77, Src: "n0call"}); !errors.Is(err, network.ErrSessionEnded) {
		t.Fatalf("%s: keyed before it, started after it: %v", what, err)
	}
}

func TestDPlusKickEndsSession(t *testing.T) {
	f := newFakeREF(t, "OKRW")
	n, s := start(t, nil)
	linkREF(t, n, s, f)
	if err := n.TxReady(); err != nil {
		t.Fatalf("read/write link: %v", err)
	}
	was := n.Session()
	f.send(refUnlink)
	s.waitLogin(t, ctl.LoginFailed)
	sessionEnded(t, n, was, "the reflector's unlink")
	if err := n.TxReady(); !errors.Is(err, network.ErrNotLinked) {
		t.Fatalf("kicked: %v", err)
	}
	f.noVoice(100*time.Millisecond, "after the reflector's unlink")
}

func TestDPlusWatchdogEndsSession(t *testing.T) {
	f := newFakeREF(t, "OKRW")
	n, s := start(t, map[string]string{OptTimeoutMS: "200"})
	linkREF(t, n, s, f)
	was := n.Session()
	f.setAnswer("")
	s.waitLogin(t, ctl.LoginPending)
	sessionEnded(t, n, was, "the watchdog")
	if err := n.TxReady(); !errors.Is(err, network.ErrNotLinked) {
		t.Fatalf("relinking: %v", err)
	}
	f.setAnswer("OKRO")
	s.waitLogin(t, ctl.LoginOK)
	sessionEnded(t, n, was, "the relink")
	if err := n.TxReady(); !errors.Is(err, network.ErrReceiveOnly) {
		t.Fatalf("relinked receive only: %v", err)
	}
}

func TestDPlusRefusedLoginNotReady(t *testing.T) {
	for _, answer := range []string{"FAIL", "BUSY"} {
		t.Run(answer, func(t *testing.T) {
			f := newFakeREF(t, "")
			n, s := start(t, nil)
			tuneREF(t, n, f, "REF050 C")
			f.next(is(refConnect), time.Second)
			if err := n.TxReady(); !errors.Is(err, network.ErrNotLinked) {
				t.Fatalf("connecting: %v", err)
			}
			was := n.Session()
			f.setAnswer(answer)
			s.waitLogin(t, ctl.LoginFailed)
			sessionEnded(t, n, was, answer)
			if err := n.TxReady(); !errors.Is(err, network.ErrNotLinked) {
				t.Fatalf("%s: %v", answer, err)
			}
		})
	}
}

func TestNAKEndsSession(t *testing.T) {
	f := newFakeRef(t)
	f.setMode("nak")
	n, s := start(t, nil)
	was := n.Session()
	tune(t, n, f, "XRF757 A")
	now := n.Session()
	if now == was {
		t.Fatal("precondition: the tune did not start a session")
	}
	s.waitLogin(t, ctl.LoginFailed)
	sessionEnded(t, n, now, "a NAK")
}

// Review of dda88a1e, finding 2: a transmission in progress kept sending to
// the reflector while the node waited for the answer to its unlink (a
// retune or an unlink), up to disc_wait_ms. From the moment the unlink is
// sent, neither its frames nor its end go out.
func TestNoVoiceDuringUnlinkWait(t *testing.T) {
	frame := func() []byte {
		fr := proto.NullFrame(1)
		fr[0] = 0x55
		return fr[:]
	}
	for _, tc := range []struct {
		room  string
		dplus bool
	}{{"XRF757 A", false}, {"DCS001 A", false}, {"REF050 C", true}} {
		t.Run(tc.room, func(t *testing.T) {
			var (
				n       *Net
				s       *sink
				noVoice func(string)
				drain   func()
				gotOne  func()
				silence func()
			)
			if tc.dplus {
				f := newFakeREF(t, "OKRW")
				n, s = start(t, nil)
				linkREF(t, n, s, f)
				noVoice = func(w string) { f.noVoice(150*time.Millisecond, w) }
				drain = f.drain
				gotOne = func() { f.next(isRefVoice, time.Second) }
				silence = func() { f.setAnswer("") }
			} else {
				f := newFakeRef(t)
				n, s = start(t, nil)
				tune(t, n, f, tc.room)
				s.waitLogin(t, ctl.LoginOK)
				noVoice = func(w string) { noVoiceRef(t, f, 150*time.Millisecond, w) }
				drain = func() {
					for len(f.got) > 0 {
						<-f.got
					}
				}
				gotOne = func() { f.next(isVoice, time.Second) }
				silence = func() { f.setMode("silent") }
			}
			if err := n.StartTX(network.CallHeader{Call: 9, Src: "n0call"}); err != nil {
				t.Fatal(err)
			}
			if err := n.WriteVoice(network.VoiceFrame{Call: 9, Codec: network.CodecDStar, Data: frame()}); err != nil {
				t.Fatal(err)
			}
			gotOne()
			time.Sleep(20 * time.Millisecond)
			drain()

			silence()
			n.mu.Lock()
			n.discTO = 400 * time.Millisecond
			n.mu.Unlock()
			done := make(chan struct{})
			go func() { n.Unlink(context.Background()); close(done) }()
			waitUnlinking(t, n)
			for i := 0; i < 6; i++ {
				n.WriteVoice(network.VoiceFrame{Call: 9, Codec: network.CodecDStar, Data: frame()})
			}
			n.EndTX(9)
			noVoice("during the unlink's wait")
			<-done
		})
	}
}

// noVoiceRef is noVoice for a DExtra or DCS reflector.
func noVoiceRef(t *testing.T, f *fakeRef, d time.Duration, what string) {
	t.Helper()
	noVoice(t, f, d, what)
}

// The same for DExtra and DCS: the review's findings were in the client
// all three protocols share.
var lossRooms = []struct {
	room string
	kick []byte // the reflector dropping N0CALL B
}{
	{"XRF757 A", proto.DExtraUnlink("XRF757 A")},
	{"DCS001 A", proto.DCSUnlink("DCS001 A", proto.Target{Proto: proto.DCS, Reflector: "N0CALL", Module: 'B'})},
}

func TestKickEndsSession(t *testing.T) {
	for _, rm := range lossRooms {
		t.Run(rm.room, func(t *testing.T) {
			f := newFakeRef(t)
			n, s := start(t, nil)
			tune(t, n, f, rm.room)
			s.waitLogin(t, ctl.LoginOK)
			if err := n.TxReady(); err != nil {
				t.Fatalf("linked: %v", err)
			}
			was := n.Session()
			f.send(rm.kick)
			s.waitLogin(t, ctl.LoginFailed)
			sessionEnded(t, n, was, "the reflector's unlink")
			if err := n.TxReady(); !errors.Is(err, network.ErrNotLinked) {
				t.Fatalf("kicked: %v", err)
			}
		})
	}
}

// The fake sends no keepalives: the watchdog drops the link and links
// again, and the fake takes it.
func TestWatchdogEndsSession(t *testing.T) {
	for _, rm := range lossRooms {
		t.Run(rm.room, func(t *testing.T) {
			f := newFakeRef(t)
			n, s := start(t, map[string]string{OptTimeoutMS: "200"})
			tune(t, n, f, rm.room)
			s.waitLogin(t, ctl.LoginOK)
			was := n.Session()
			s.waitLogin(t, ctl.LoginPending)
			sessionEnded(t, n, was, "the watchdog")
			s.waitLogin(t, ctl.LoginOK)
			sessionEnded(t, n, was, "the relink")
		})
	}
}

func TestRefusedNotReady(t *testing.T) {
	for _, rm := range lossRooms {
		t.Run(rm.room, func(t *testing.T) {
			f := newFakeRef(t)
			f.setMode("silent")
			n, s := start(t, nil)
			tune(t, n, f, rm.room)
			f.next(func(p []byte) bool { return len(p) == 11 || len(p) == 519 }, time.Second)
			if err := n.TxReady(); !errors.Is(err, network.ErrNotLinked) {
				t.Fatalf("connecting: %v", err)
			}
			was := n.Session()
			f.setMode("nak")
			s.waitLogin(t, ctl.LoginFailed)
			sessionEnded(t, n, was, "a NAK")
			if err := n.TxReady(); !errors.Is(err, network.ErrNotLinked) {
				t.Fatalf("refused: %v", err)
			}
		})
	}
}
