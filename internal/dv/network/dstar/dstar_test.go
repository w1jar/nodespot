// SPDX-License-Identifier: GPL-3.0-or-later

package dstar

import (
	"bytes"
	"context"
	"errors"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	proto "github.com/w1jar/nodespot/internal/dv/dstar"
	"github.com/w1jar/nodespot/internal/dv/network"
)

// ---- fake reflector ----

type fakeRef struct {
	t     *testing.T
	conn  *net.UDPConn
	mu    sync.Mutex
	mode  string // "ack", "nak", "silent"
	peer  *net.UDPAddr
	links map[byte]*net.UDPAddr // where the last link request for a module came from
	got   chan []byte
}

func newFakeRef(t *testing.T) *fakeRef {
	t.Helper()
	c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeRef{t: t, conn: c, mode: "ack", links: map[byte]*net.UDPAddr{}, got: make(chan []byte, 4096)}
	t.Cleanup(func() { c.Close() })
	go func() {
		buf := make([]byte, 2048)
		for {
			l, from, err := c.ReadFromUDP(buf)
			if err != nil {
				return
			}
			p := append([]byte(nil), buf[:l]...)
			f.mu.Lock()
			f.peer = from
			if (l == 11 || l == 519) && p[9] != ' ' {
				f.links[p[9]] = from
			}
			mode := f.mode
			f.mu.Unlock()
			select {
			case f.got <- p:
			default:
			}
			if (l == 11 || l == 519) && p[9] != ' ' {
				r := append(append([]byte(nil), p[:10]...), "ACK\x00"...)
				switch mode {
				case "ack":
					c.WriteToUDP(r, from)
				case "nak":
					copy(r[10:], "NAK")
					c.WriteToUDP(r, from)
				}
			}
		}
	}()
	return f
}

func (f *fakeRef) setMode(m string) {
	f.mu.Lock()
	f.mode = m
	f.mu.Unlock()
}

func (f *fakeRef) port() int { return f.conn.LocalAddr().(*net.UDPAddr).Port }

func (f *fakeRef) send(p []byte) {
	f.mu.Lock()
	peer := f.peer
	f.mu.Unlock()
	if peer == nil {
		f.t.Fatal("no peer yet")
	}
	f.conn.WriteToUDP(p, peer)
}

// linkAddr is where the link request for module m came from: the socket
// of the session that linked it.
func (f *fakeRef) linkAddr(m byte) *net.UDPAddr {
	f.mu.Lock()
	defer f.mu.Unlock()
	a := f.links[m]
	if a == nil {
		f.t.Fatalf("no link request for module %c", m)
	}
	return a
}

// sendTo sends p to a, as a reflector sends to the client it has at a.
func (f *fakeRef) sendTo(a *net.UDPAddr, p []byte) { f.conn.WriteToUDP(p, a) }

func (f *fakeRef) next(match func([]byte) bool, d time.Duration) []byte {
	f.t.Helper()
	tm := time.After(d)
	for {
		select {
		case p := <-f.got:
			if match(p) {
				return p
			}
		case <-tm:
			f.t.Fatal("expected packet not received")
			return nil
		}
	}
}

// ---- recording sink ----

type event struct {
	kind  string
	h     network.CallHeader
	f     network.VoiceFrame
	call  uint64
	login ctl.LoginState
	det   string
}

type sink struct{ ch chan event }

func newSink() *sink                              { return &sink{ch: make(chan event, 4096)} }
func (s *sink) Header(h network.CallHeader)       { s.ch <- event{kind: "header", h: h} }
func (s *sink) Voice(f network.VoiceFrame)        { s.ch <- event{kind: "voice", f: f} }
func (s *sink) End(c uint64)                      { s.ch <- event{kind: "end", call: c} }
func (s *sink) Login(st ctl.LoginState, d string) { s.ch <- event{kind: "login", login: st, det: d} }
func (s *sink) wait(t *testing.T, kind string) event {
	t.Helper()
	tm := time.After(3 * time.Second)
	for {
		select {
		case e := <-s.ch:
			if e.kind == kind {
				return e
			}
		case <-tm:
			t.Fatalf("no %s event", kind)
			return event{}
		}
	}
}

func (s *sink) waitLogin(t *testing.T, st ctl.LoginState) event {
	t.Helper()
	tm := time.After(3 * time.Second)
	for {
		select {
		case e := <-s.ch:
			if e.kind == "login" && e.login == st {
				return e
			}
		case <-tm:
			t.Fatalf("no login %v", st)
			return event{}
		}
	}
}

func start(t *testing.T, opts map[string]string) (*Net, *sink) {
	t.Helper()
	o := map[string]string{OptTickMS: "10", OptAckTimeoutMS: "100", OptKeepaliveMS: "50", OptRxTimeoutMS: "300"}
	for k, v := range opts {
		o[k] = v
	}
	n, err := New(ctl.NetConfig{Mode: ctl.ModeDStar, Enabled: true, Options: o}, ctl.Identity{Callsign: "n0call"})
	if err != nil {
		t.Fatal(err)
	}
	s := newSink()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { n.Run(ctx, s); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return n, s
}

func tune(t *testing.T, n *Net, f *fakeRef, room string) {
	t.Helper()
	if err := n.Tune(context.Background(), ctl.Target{Host: "127.0.0.1", Port: f.port(), Room: room}); err != nil {
		t.Fatal(err)
	}
}

func TestNodeCallsign(t *testing.T) {
	if s, err := NodeCallsign("n0call", nil); err != nil || s != "N0CALL B" {
		t.Fatalf("%q %v", s, err)
	}
	if s, err := NodeCallsign("n0call", map[string]string{OptNodeModule: "c"}); err != nil || s != "N0CALL C" {
		t.Fatalf("%q %v", s, err)
	}
	if _, err := NodeCallsign("n0call", map[string]string{OptNodeModule: "1"}); err == nil {
		t.Fatal("module 1 accepted")
	}
	if _, err := New(ctl.NetConfig{}, ctl.Identity{Callsign: "TOOLONG1"}); err == nil {
		t.Fatal("8-character callsign accepted")
	}
}

func TestDExtraLinkRXTX(t *testing.T) {
	f := newFakeRef(t)
	n, s := start(t, nil)
	tune(t, n, f, "XRF757 A")
	link := f.next(func(p []byte) bool { return len(p) == 11 }, time.Second)
	if !bytes.Equal(link, []byte("N0CALL  BA\x00")) {
		t.Fatalf("link %q", link)
	}
	if e := s.waitLogin(t, ctl.LoginOK); e.det != "linked to XRF757 A" {
		t.Fatalf("detail %q", e.det)
	}
	// keepalives
	f.next(func(p []byte) bool { return bytes.Equal(p, []byte("N0CALL B\x00")) }, time.Second)

	// RX: header, frames 0..2, frame 4 (3 lost), last
	hdr := proto.Header{RPT2: "XRF757 A", RPT1: "XRF757 G", UR: proto.CQ, MY: "N0ABC  C", Suffix: "ID51"}
	f.send(proto.DSVTHeader(7, hdr))
	h := s.wait(t, "header").h
	if h.Src != "N0ABC" || h.Suffix != "" || h.Room != "XRF757 A" {
		t.Fatalf("header %+v", h)
	}
	var want [][proto.FrameLen]byte
	for i := 0; i < 5; i++ {
		fr := proto.NullFrame(i)
		fr[0] = byte(i + 1)
		if i != 3 {
			f.send(proto.DSVTData(7, byte(i), fr[:]))
			want = append(want, fr)
		} else {
			want = append(want, proto.NullFrame(3))
		}
	}
	for i, w := range want {
		v := s.wait(t, "voice").f
		if v.Codec != network.CodecDStar || v.Seq != uint32(i) || !bytes.Equal(v.Data, w[:]) {
			t.Fatalf("frame %d: % X (seq %d)", i, v.Data, v.Seq)
		}
		if i == 3 { // the silent frame in the place of the lost one
			if !v.Fill || v.Pkt != nil {
				t.Fatalf("frame %d: fill %v, info %+v", i, v.Fill, v.Pkt)
			}
			continue
		}
		lost := 0
		if i == 4 {
			lost = 1
		}
		if v.Fill || v.Pkt == nil || v.Pkt.Step != (network.Step{Lost: lost}) || v.Pkt.LostFrames != lost {
			t.Fatalf("frame %d: fill %v, info %+v", i, v.Fill, v.Pkt)
		}
	}
	// The lost one comes after all: too late, and counted with the next.
	late, fifth := proto.NullFrame(3), proto.NullFrame(5)
	fifth[0] ^= 0x80 // a bit error
	f.send(proto.DSVTData(7, 3, late[:]))
	f.send(proto.DSVTData(7, 5, fifth[:]))
	if v := s.wait(t, "voice").f; v.Seq != 5 || v.Pkt == nil || v.Pkt.Step != (network.Step{Stale: true}) || v.Pkt.BitErrs != 1 {
		t.Fatalf("after a late frame: seq %d, info %+v", v.Seq, v.Pkt)
	}
	f.send(proto.DSVTLast(7, 6))
	s.wait(t, "end")

	// TX
	if err := n.StartTX(network.CallHeader{Call: 9, Src: "n0xyz", Suffix: "ABCD"}); err != nil {
		t.Fatal(err)
	}
	hp := f.next(func(p []byte) bool { return len(p) == 56 }, time.Second)
	v, ok := proto.ParseDSVT(hp)
	if !ok || proto.Trim(v.Header.MY) != "N0XYZ" || v.Header.Suffix != "ABCD" ||
		v.Header.RPT1 != "N0CALL B" || v.Header.RPT2 != "XRF757 A" || v.Header.UR != proto.CQ {
		t.Fatalf("tx header %+v", v.Header)
	}
	for i := 0; i < 22; i++ {
		fr := proto.NullFrame(i)
		if err := n.WriteVoice(network.VoiceFrame{Call: 9, Codec: network.CodecDStar, Data: fr[:]}); err != nil {
			t.Fatal(err)
		}
	}
	n.EndTX(9)
	for i := 0; i < 22; i++ {
		p := f.next(func(p []byte) bool { return len(p) == 27 }, time.Second)
		v, _ := proto.ParseDSVT(p)
		if v.Stream != hp2stream(hp) || int(v.Seq) != i%21 || v.Last {
			t.Fatalf("packet %d: seq %d last %v", i, v.Seq, v.Last)
		}
	}
	p := f.next(func(p []byte) bool { return len(p) == 27 }, time.Second)
	if v, _ := proto.ParseDSVT(p); !v.Last || v.Seq != 1 {
		t.Fatalf("end packet seq %d last %v", v.Seq, v.Last)
	}
	if err := n.WriteVoice(network.VoiceFrame{Call: 9, Data: make([]byte, 7)}); err == nil {
		t.Fatal("AMBE+2 frame accepted")
	}

	// a reflector unlink kicks
	f.send(proto.DExtraUnlink("XRF757 A"))
	if e := s.waitLogin(t, ctl.LoginFailed); e.det != "disconnected by XRF757 A" {
		t.Fatalf("kick %q", e.det)
	}
}

func hp2stream(p []byte) uint16 { v, _ := proto.ParseDSVT(p); return v.Stream }

func TestDCS(t *testing.T) {
	f := newFakeRef(t)
	n, s := start(t, map[string]string{OptNodeModule: "C"})
	tune(t, n, f, "dcs001 c")
	link := f.next(func(p []byte) bool { return len(p) == 519 }, time.Second)
	if string(link[:19]) != "N0CALL  CC\x00DCS001  " {
		t.Fatalf("link %q", link[:19])
	}
	s.waitLogin(t, ctl.LoginOK)
	f.next(func(p []byte) bool { return string(p) == "N0CALL C\x00DCS001 C" }, time.Second)

	hdr := proto.Header{RPT2: "DCS001 C", RPT1: "DCS001 G", UR: proto.CQ, MY: "N0ABC/H", Suffix: "    "}
	for i := 0; i < 3; i++ {
		fr := proto.NullFrame(i)
		f.send(proto.DCSVoice(hdr, 5, byte(i), fr[:], uint32(i)))
	}
	if h := s.wait(t, "header").h; h.Src != "N0ABC" || h.Suffix != "" || h.Room != "DCS001 C" {
		t.Fatalf("header %+v", h)
	}
	for i := 0; i < 3; i++ {
		s.wait(t, "voice")
	}
	f.send(proto.DCSLast(hdr, 5, 3, 3))
	s.wait(t, "end")

	if err := n.StartTX(network.CallHeader{Call: 1}); err != nil {
		t.Fatal(err)
	}
	fr := proto.NullFrame(0)
	n.WriteVoice(network.VoiceFrame{Call: 1, Codec: network.CodecDStar, Data: fr[:]})
	n.EndTX(1)
	p := f.next(func(p []byte) bool { return len(p) == 100 }, time.Second)
	v, ok := proto.ParseDCS(p)
	if !ok || proto.Trim(v.Header.MY) != "N0CALL" || v.Header.RPT2 != "DCS001 C" || v.Seq != 0 || v.Last {
		t.Fatalf("tx %+v", v)
	}
	p = f.next(func(p []byte) bool { return len(p) == 100 }, time.Second)
	if v, _ := proto.ParseDCS(p); !v.Last || v.Seq != 1 || p[58] != 1 {
		t.Fatalf("end %+v", v)
	}

	// unlink sends both unlink forms
	go n.Unlink(context.Background())
	f.next(func(p []byte) bool { return len(p) == 19 && p[9] == ' ' }, time.Second)
	s.waitLogin(t, ctl.LoginOff)
}

func TestNAK(t *testing.T) {
	f := newFakeRef(t)
	f.setMode("nak")
	n, s := start(t, nil)
	tune(t, n, f, "XRF001 B")
	if e := s.waitLogin(t, ctl.LoginFailed); e.det != "refused by XRF001 B (NAK)" {
		t.Fatalf("detail %q", e.det)
	}
}

func TestRetryAndWatchdog(t *testing.T) {
	f := newFakeRef(t)
	f.setMode("silent")
	n, s := start(t, map[string]string{OptTimeoutMS: "200"})
	tune(t, n, f, "XRF001 B")
	e := s.waitLogin(t, ctl.LoginPending)
	for e.det == "linking to XRF001 B" {
		e = s.waitLogin(t, ctl.LoginPending)
	}
	if e.det != ctl.DetailNoReply+"XRF001 B, retrying" {
		t.Fatalf("detail %q", e.det)
	}
	// a keepalive from the reflector links
	f.next(func(p []byte) bool { return len(p) == 11 }, time.Second)
	f.send(proto.DExtraPoll("XRF001 B"))
	s.waitLogin(t, ctl.LoginOK)
	// then silence: the watchdog relinks
	e = s.waitLogin(t, ctl.LoginPending)
	if e.det == "" {
		t.Fatal("no detail")
	}
}

func linkState(n *Net) state {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.st
}

// retuned links n to room on f, then retunes to the same reflector's module
// B with f silent, so the test answers for it.
func retuned(t *testing.T, n *Net, s *sink, f *fakeRef, room string) {
	t.Helper()
	tune(t, n, f, room+" A")
	s.waitLogin(t, ctl.LoginOK)
	f.setMode("silent")
	tune(t, n, f, room+" B")
	f.next(func(p []byte) bool { return (len(p) == 11 || len(p) == 519) && p[9] == 'B' }, time.Second)
}

// stillConnecting fails unless n is still linking after what f sent.
func stillConnecting(t *testing.T, n *Net, what string) {
	t.Helper()
	time.Sleep(150 * time.Millisecond)
	if st := linkState(n); st != stConnecting {
		t.Fatalf("%s: state %d, want still linking", what, st)
	}
}

func reply(head, r string) []byte { return []byte(head + r + "\x00") }

// Codex finding: after a retune from module A to B of one reflector, late
// answers for A, or answers for another client, changed B's link. Answers
// on B's own socket with A's module or another client's callsign are
// dropped; A's late answers go to A's socket, closed with its session.
func TestLateRepliesAfterRetune(t *testing.T) {
	t.Run("DExtra", func(t *testing.T) {
		f := newFakeRef(t)
		n, s := start(t, map[string]string{OptDiscWaitMS: "50"})
		retuned(t, n, s, f, "XRF001")
		a := f.linkAddr('A')
		f.send(reply("N0CALL  BA", "ACK"))
		stillConnecting(t, n, "ACK for module A")
		f.send(reply("N0CALL  BA", "NAK"))
		stillConnecting(t, n, "NAK for module A")
		f.send(reply("N0XYZ   BB", "ACK"))
		stillConnecting(t, n, "ACK for another client")
		f.send(reply("N0CALL  BB", "NAK")[:13])
		stillConnecting(t, n, "short NAK")
		f.sendTo(a, reply("N0CALL  BA", "ACK"))
		f.sendTo(a, proto.DExtraUnlink("N0CALL B")) // its own unlink of A echoed late
		stillConnecting(t, n, "late answers to A's session")
		f.send(reply("N0CALL  BB", "ACK"))
		if e := s.waitLogin(t, ctl.LoginOK); e.det != "linked to XRF001 B" {
			t.Fatalf("detail %q", e.det)
		}
		// the reflector's own unlink still drops the link
		f.send(proto.DExtraUnlink("XRF001 B"))
		if e := s.waitLogin(t, ctl.LoginFailed); e.det != "disconnected by XRF001 B" {
			t.Fatalf("kick %q", e.det)
		}
	})
	t.Run("DCS", func(t *testing.T) {
		f := newFakeRef(t)
		n, s := start(t, map[string]string{OptDiscWaitMS: "50"})
		retuned(t, n, s, f, "DCS001")
		a := f.linkAddr('A')
		f.sendTo(a, reply("N0CALL  B ", "NAK")) // xlxd's answer to the unlink of A, late
		f.sendTo(a, reply("N0CALL  BA", "ACK"))
		stillConnecting(t, n, "late answers to A's session")
		f.send(reply("N0CALL  BA", "ACK"))
		stillConnecting(t, n, "ACK for module A")
		f.send(reply("N0CALL  BB", "ACK"))
		if e := s.waitLogin(t, ctl.LoginOK); e.det != "linked to DCS001 B" {
			t.Fatalf("detail %q", e.det)
		}
	})
}

// noEvent fails if s gets an event of kind within d.
func noEvent(t *testing.T, s *sink, kind string, d time.Duration) {
	t.Helper()
	tm := time.After(d)
	for {
		select {
		case e := <-s.ch:
			if e.kind == kind {
				t.Fatalf("unexpected %s event %+v", kind, e)
			}
		case <-tm:
			return
		}
	}
}

// Codex follow-up finding: after a retune from DCS module A to B, a late
// voice stream for A linked B and played as B's call, and B's NAK that
// came next was dropped.
func TestStaleVoiceAfterRetune(t *testing.T) {
	f := newFakeRef(t)
	n, s := start(t, map[string]string{OptDiscWaitMS: "50"})
	retuned(t, n, s, f, "DCS001")
	a := f.linkAddr('A')
	hdr := proto.Header{RPT2: "DCS001 A", RPT1: "DCS001 G", UR: proto.CQ, MY: "N0ABC", Suffix: "    "}
	for i := 0; i < 3; i++ {
		fr := proto.NullFrame(i)
		f.sendTo(a, proto.DCSVoice(hdr, 5, byte(i), fr[:], uint32(i)))
	}
	stillConnecting(t, n, "voice for A")
	noEvent(t, s, "header", 50*time.Millisecond)
	f.send(reply("N0CALL  BB", "NAK"))
	if e := s.waitLogin(t, ctl.LoginFailed); e.det != "refused by DCS001 B (NAK)" {
		t.Fatalf("detail %q", e.det)
	}
	noEvent(t, s, "header", 50*time.Millisecond)
}

// Codex follow-up finding: an echo of the unlink of A that came after B's
// ACK, once the wait for it was over, dropped B. It is dropped before and
// after the ACK; the reflector's own disconnect still drops B.
func TestLateUnlinkEchoAfterRetune(t *testing.T) {
	for _, c := range []struct {
		name   string
		room   string
		echoes [][]byte // the unlink of A as the reflector may send it back
		kick   []byte
	}{
		{"DExtra", "XRF001",
			[][]byte{proto.DExtraUnlink("N0CALL B")},
			proto.DExtraUnlink("XRF001 B")},
		{"DCS", "DCS001",
			[][]byte{
				proto.DCSUnlink("N0CALL B", proto.Target{Proto: proto.DCS, Reflector: "DCS001", Module: 'A'}),
				proto.DExtraUnlink("N0CALL B"),
				reply("N0CALL  B ", "NAK"),
				[]byte("N0CALL  B\x00DCS001  \x00"),
			},
			[]byte("N0CALL  B\x00DCS001  \x00")},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFakeRef(t)
			n, s := start(t, map[string]string{OptDiscWaitMS: "50"})
			retuned(t, n, s, f, c.room)
			a := f.linkAddr('A')
			time.Sleep(100 * time.Millisecond) // the wait for the answer is over
			for _, p := range c.echoes {
				f.sendTo(a, p)
			}
			stillConnecting(t, n, "echo before the ACK")
			f.send(reply("N0CALL  BB", "ACK"))
			s.waitLogin(t, ctl.LoginOK)
			for _, p := range c.echoes {
				f.sendTo(a, p)
			}
			time.Sleep(150 * time.Millisecond)
			if st := linkState(n); st != stLinked {
				t.Fatalf("echo after the ACK: state %d, want linked", st)
			}
			f.send(c.kick)
			if e := s.waitLogin(t, ctl.LoginFailed); e.det != "disconnected by "+c.room+" B" {
				t.Fatalf("kick %q", e.det)
			}
		})
	}
}

// An answer to a DCS unlink, xlxd's NAK with no module, ends the wait for it.
func TestDCSUnlinkAnswered(t *testing.T) {
	f := newFakeRef(t)
	n, s := start(t, map[string]string{OptDiscWaitMS: "3000"})
	tune(t, n, f, "DCS001 A")
	s.waitLogin(t, ctl.LoginOK)
	done := make(chan struct{})
	t0 := time.Now()
	go func() { n.Unlink(context.Background()); close(done) }()
	f.next(func(p []byte) bool { return len(p) == 19 }, time.Second)
	f.send(reply("N0CALL  B ", "NAK"))
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("unlink waited out its answer")
	}
	if d := time.Since(t0); d > time.Second {
		t.Fatalf("unlink took %v", d)
	}
}

// Codex finding: a DCS reflector's 19-byte disconnect left the node linked.
// Follow-up: one with the reflector's head but another client at 11
// dropped the node.
func TestDCSDisconnect(t *testing.T) {
	for _, c := range []struct {
		name   string
		p      []byte
		others [][]byte // someone else's
	}{
		// xlxd: the client and its module, a zero, the reflector
		{"xlxd", []byte("N0CALL  B\x00DCS001  \x00"), [][]byte{
			[]byte("N0XYZ   B\x00DCS001  \x00"),
			[]byte("N0CALL  B\x00DCS002  \x00"),
		}},
		// the DCS unlink's layout from the reflector's side
		{"reflector head", proto.DCSUnlink("DCS001 C", proto.Target{Proto: proto.DCS, Reflector: "N0CALL", Module: 'B'}), [][]byte{
			proto.DCSUnlink("DCS001 C", proto.Target{Proto: proto.DCS, Reflector: "N0XYZ", Module: 'B'}),
			proto.DCSUnlink("DCS001 D", proto.Target{Proto: proto.DCS, Reflector: "N0CALL", Module: 'B'}),
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if len(c.p) != 19 {
				t.Fatalf("test packet is %d bytes", len(c.p))
			}
			f := newFakeRef(t)
			n, s := start(t, nil)
			tune(t, n, f, "DCS001 C")
			s.waitLogin(t, ctl.LoginOK)
			for _, o := range c.others {
				f.send(o)
			}
			time.Sleep(150 * time.Millisecond)
			if st := linkState(n); st != stLinked {
				t.Fatalf("another client's disconnect: state %d", st)
			}
			f.send(c.p)
			if e := s.waitLogin(t, ctl.LoginFailed); e.det != "disconnected by DCS001 C" {
				t.Fatalf("detail %q", e.det)
			}
		})
	}
}

// Codex finding: an 11-byte unlink that named another client (N0XYZ)
// dropped the node, on DExtra and on DCS. xlxd's anonymous one (ten spaces
// and a zero) and the node's own name still drop it.
func TestUnlinkForAnotherClient(t *testing.T) {
	for _, c := range []struct{ name, room string }{
		{"DExtra", "XRF757 A"},
		{"DCS", "DCS001 A"},
	} {
		for _, k := range []struct {
			name string
			p    []byte
		}{
			{"anonymous", []byte("          \x00")},
			{"named", proto.DExtraUnlink("N0CALL B")},
		} {
			kick := k.p
			t.Run(c.name+" "+k.name, func(t *testing.T) {
				f := newFakeRef(t)
				n, s := start(t, nil)
				tune(t, n, f, c.room)
				s.waitLogin(t, ctl.LoginOK)
				f.send(proto.DExtraUnlink("N0XYZ  B"))
				f.send(proto.DExtraUnlink("N0CALL C"))
				time.Sleep(150 * time.Millisecond)
				if st := linkState(n); st != stLinked {
					t.Fatalf("another client's unlink: state %d, want linked", st)
				}
				f.send(kick)
				if e := s.waitLogin(t, ctl.LoginFailed); e.det != "disconnected by "+c.room {
					t.Fatalf("unlink %q: %q", kick, e.det)
				}
			})
		}
	}
}

// isVoice is a transmission's packet: DExtra's DSVT header, frame or end,
// or DCS's voice packet.
func isVoice(p []byte) bool {
	return bytes.HasPrefix(p, []byte("DSVT")) || bytes.HasPrefix(p, []byte("0001"))
}

// noVoice fails if f gets a transmission's packet within d.
func noVoice(t *testing.T, f *fakeRef, d time.Duration, what string) {
	t.Helper()
	tm := time.After(d)
	for {
		select {
		case p := <-f.got:
			if isVoice(p) {
				t.Fatalf("%s: % X reached the reflector", what, p)
			}
		case <-tm:
			return
		}
	}
}

// Codex finding (fd4a8924): a transmission keyed on module A whose header
// was held for its first coded frame started on module B after a retune.
// StartTXIn starts it only in the link session it was keyed in: after a
// Tune or an Unlink it sends nothing and says network.ErrSessionEnded, and
// its frames and end go nowhere. A transmission keyed on the new link
// starts there. Nothing starts while the node waits for the answer to its
// unlink.
func TestStartTXInSession(t *testing.T) {
	for _, room := range []string{"XRF757", "DCS001"} {
		t.Run(room, func(t *testing.T) {
			f := newFakeRef(t)
			n, s := start(t, map[string]string{OptDiscWaitMS: "50"})
			tune(t, n, f, room+" A")
			s.waitLogin(t, ctl.LoginOK)
			a := n.Session()
			tune(t, n, f, room+" B")
			s.waitLogin(t, ctl.LoginOK)
			b := n.Session()
			if a == b {
				t.Fatalf("session %d did not change with the retune", a)
			}
			if err := n.StartTXIn(a, network.CallHeader{Call: 9, Src: "n0call"}); !errors.Is(err, network.ErrSessionEnded) {
				t.Fatalf("keyed on A, started on B: %v", err)
			}
			fr := proto.NullFrame(0)
			fr[0] = 0x55
			n.WriteVoice(network.VoiceFrame{Call: 9, Codec: network.CodecDStar, Data: fr[:]})
			n.EndTX(9)
			noVoice(t, f, 100*time.Millisecond, "A's transmission")

			if err := n.StartTXIn(b, network.CallHeader{Call: 10, Src: "n0call"}); err != nil {
				t.Fatal(err)
			}
			if err := n.WriteVoice(network.VoiceFrame{Call: 10, Codec: network.CodecDStar, Data: fr[:]}); err != nil {
				t.Fatal(err)
			}
			p := f.next(isVoice, time.Second)
			if v, ok := proto.ParseDSVT(p); ok && v.Header.RPT2 != room+" B" {
				t.Fatalf("B's transmission went to %q", v.Header.RPT2)
			} else if !ok && !bytes.Contains(p, []byte(room+" B")) {
				t.Fatalf("B's transmission: % X", p)
			}
			n.EndTX(10)
			time.Sleep(50 * time.Millisecond)
			for len(f.got) > 0 {
				<-f.got // the rest of B's transmission
			}

			// Nothing starts during the unlink's wait, nor after it. A
			// transmission keyed on the link that is going has ended
			// (Codex finding on 241d745d: a generic "not linked" let the
			// mode start it again, on the next link).
			f.setMode("silent")
			n.discTO = 300 * time.Millisecond
			done := make(chan struct{})
			go func() { n.Unlink(context.Background()); close(done) }()
			waitUnlinking(t, n)
			if err := n.StartTX(network.CallHeader{Call: 11, Src: "n0call"}); err == nil {
				t.Fatal("started while the link was going")
			}
			if err := n.StartTXIn(b, network.CallHeader{Call: 13, Src: "n0call"}); !errors.Is(err, network.ErrSessionEnded) {
				t.Fatalf("keyed on B, started during its unlink: %v, want the session ended", err)
			}
			if n.Session() != b {
				t.Fatal("precondition: the session changed before the unlink was answered")
			}
			<-done
			if err := n.StartTXIn(b, network.CallHeader{Call: 12, Src: "n0call"}); !errors.Is(err, network.ErrSessionEnded) {
				t.Fatalf("keyed on B, started after its unlink: %v", err)
			}
			noVoice(t, f, 100*time.Millisecond, "during and after the unlink")
		})
	}
}

// A session number is never another Net's: a mode that builds its network
// again (Stop, Start) never matches a transmission keyed on the old one.
func TestSessionsUniqueAcrossNets(t *testing.T) {
	a, _ := start(t, nil)
	b, _ := start(t, nil)
	if a.Session() == b.Session() {
		t.Fatalf("two Nets share session %d", a.Session())
	}
}

// waitUnlinking waits until n has sent its unlink and waits for the answer.
func waitUnlinking(t *testing.T, n *Net) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		n.mu.Lock()
		w := n.discAck != nil
		n.mu.Unlock()
		if w {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("no unlink wait")
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// A received callsign loses its suffix, however it is written.
func TestBareCall(t *testing.T) {
	for my, want := range map[string]string{
		"N0ABC   ": "N0ABC", "N0ABC C ": "N0ABC", "N0ABC  C": "N0ABC", "N0ABCD C": "N0ABCD",
		"N0ABC/H ": "N0ABC", "N0ABC/P ": "N0ABC", "N0ABC-7 ": "N0ABC", "N0ABC/ ": "N0ABC",
		"N0ABC /H": "N0ABC", "N0A/P/H ": "N0A", "F/N0ABC ": "F/N0ABC", "F/N0AB/P": "F/N0AB",
		" N0ABC  ": "N0ABC", "N0ABC\x00\x00\x00": "N0ABC", "        ": "", "": "", "/H      ": "/H",
	} {
		if got := bareCall(my); got != want {
			t.Errorf("bareCall(%q) = %q, want %q", my, got, want)
		}
	}
}
