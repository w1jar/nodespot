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

// The DPlus packets in these tests are written out byte by byte from the
// layouts (ircDDBGateway's ConnectData, PollData, HeaderData and AMBEData),
// not made with package dstar's encoders, so a mistake the encoder and the
// decoder share cannot hide. REF050 is a name only: every reflector here is
// a loopback socket.

var (
	refConnect = []byte{0x05, 0x00, 0x18, 0x00, 0x01}
	refUnlink  = []byte{0x05, 0x00, 0x18, 0x00, 0x00}
	refPoll    = []byte{0x03, 0x60, 0x00}
	// the login of N0CALL: 1C C0 04 00, the callsign in 16 bytes, "DV019999"
	refLogin = []byte{
		0x1C, 0xC0, 0x04, 0x00, 'N', '0', 'C', 'A', 'L', 'L', 0, 0, 0, 0, 0, 0,
		0, 0, 0, 0, 'D', 'V', '0', '1', '9', '9', '9', '9',
	}
)

func refReply(r string) []byte { return append([]byte{0x08, 0xC0, 0x04, 0x00}, r...) }

// refHead is the 16 bytes before a DPlus voice packet's place or header:
// the length and type, "DSVT", the packet kind (0x10 header, 0x20 voice),
// three zeros, 20 00 01 02 and the stream, low byte first.
func refHead(first byte, kind byte, stream uint16) []byte {
	return []byte{first, 0x80, 'D', 'S', 'V', 'T', kind, 0, 0, 0, 0x20, 0, 0x01, 0x02, byte(stream), byte(stream >> 8)}
}

func pad8(s string) []byte { return []byte((s + "        ")[:8]) }

// dstarCRC is the D-Star header CRC (CCITT, reflected, 0xFFFF, inverted),
// low byte first, worked out here apart from package dstar.
func dstarCRC(b []byte) []byte {
	crc := uint16(0xFFFF)
	for _, c := range b {
		crc ^= uint16(c)
		for i := 0; i < 8; i++ {
			if crc&1 != 0 {
				crc = crc>>1 ^ 0x8408
			} else {
				crc >>= 1
			}
		}
	}
	crc = ^crc
	return []byte{byte(crc), byte(crc >> 8)}
}

// refHeader is a 58-byte DPlus header: flags 00 00 00, RPT2, RPT1, UR
// CQCQCQ, MY, suffix. crc false writes FF FF, as ircDDBGateway does when
// it does not check it.
func refHeader(stream uint16, rpt2, rpt1, my, sfx string, crc bool) []byte {
	p := append(refHead(0x3A, 0x10, stream), 0x80, 0, 0, 0)
	p = append(p, pad8(rpt2)...)
	p = append(p, pad8(rpt1)...)
	p = append(p, pad8("CQCQCQ")...)
	p = append(p, pad8(my)...)
	p = append(p, (sfx + "    ")[:4]...)
	if crc {
		return append(p, dstarCRC(p[17:56])...)
	}
	return append(p, 0xFF, 0xFF)
}

// refData is a 29-byte DPlus voice packet: the place and 12 bytes of frame.
func refData(stream uint16, seq byte, fr []byte) []byte {
	return append(append(refHead(0x1D, 0x20, stream), seq), fr...)
}

// refEnd is ircDDBGateway's 32-byte end: the place with the last flag
// (0x40), a silent AMBE frame and 55 55 55 55 C8 7A.
func refEnd(stream uint16, seq byte) []byte {
	return append(append(refHead(0x20, 0x20, stream), seq|0x40),
		0x9E, 0x8D, 0x32, 0x88, 0x26, 0x1A, 0x3F, 0x61, 0xE8, 0x55, 0x55, 0x55, 0x55, 0xC8, 0x7A)
}

// refEndXLX is xlxd's 29-byte end.
func refEndXLX(stream uint16, seq byte) []byte {
	return append(append(refHead(0x20, 0x20, stream), seq|0x40),
		0x55, 0xC8, 0x7A, 0, 0, 0, 0, 0, 0, 0x25, 0x1A, 0xC6)
}

// isRefVoice is a DPlus header, frame or end.
func isRefVoice(p []byte) bool { return len(p) >= 17 && string(p[2:6]) == "DSVT" }

// ---- fake REF reflector ----

type refPkt struct {
	p    []byte
	from *net.UDPAddr
}

// fakeREF is a REF reflector on loopback. It echoes the connect and the
// unlink and answers a login with answer; with answer "" it says nothing.
type fakeREF struct {
	t      *testing.T
	conn   *net.UDPConn
	mu     sync.Mutex
	answer string
	peer   *net.UDPAddr
	logins []*net.UDPAddr
	got    chan refPkt
}

func newFakeREF(t *testing.T, answer string) *fakeREF {
	t.Helper()
	c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeREF{t: t, conn: c, answer: answer, got: make(chan refPkt, 4096)}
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
			answer := f.answer
			if l == 28 && p[0] == 0x1C {
				f.logins = append(f.logins, from)
			}
			f.mu.Unlock()
			select {
			case f.got <- refPkt{p, from}:
			default:
			}
			if answer == "" {
				continue
			}
			switch {
			case bytes.Equal(p, refConnect), bytes.Equal(p, refUnlink):
				c.WriteToUDP(p, from)
			case l == 28 && p[0] == 0x1C:
				c.WriteToUDP(refReply(answer), from)
			}
		}
	}()
	return f
}

func (f *fakeREF) setAnswer(a string) {
	f.mu.Lock()
	f.answer = a
	f.mu.Unlock()
}

func (f *fakeREF) loginCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.logins)
}

func (f *fakeREF) lastLogin() *net.UDPAddr {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.logins) == 0 {
		f.t.Fatal("no login yet")
	}
	return f.logins[len(f.logins)-1]
}

func (f *fakeREF) port() int { return f.conn.LocalAddr().(*net.UDPAddr).Port }

// send sends p to the socket the reflector heard from last.
func (f *fakeREF) send(p []byte) {
	f.mu.Lock()
	peer := f.peer
	f.mu.Unlock()
	if peer == nil {
		f.t.Fatal("no peer yet")
	}
	f.conn.WriteToUDP(p, peer)
}

func (f *fakeREF) sendTo(a *net.UDPAddr, p []byte) { f.conn.WriteToUDP(p, a) }

func (f *fakeREF) next(match func([]byte) bool, d time.Duration) refPkt {
	f.t.Helper()
	tm := time.After(d)
	for {
		select {
		case r := <-f.got:
			if match(r.p) {
				return r
			}
		case <-tm:
			f.t.Fatal("expected packet not received")
			return refPkt{}
		}
	}
}

func (f *fakeREF) drain() {
	for {
		select {
		case <-f.got:
		default:
			return
		}
	}
}

// noRefVoice fails if f gets a voice packet within d.
func (f *fakeREF) noVoice(d time.Duration, what string) {
	f.t.Helper()
	tm := time.After(d)
	for {
		select {
		case r := <-f.got:
			if isRefVoice(r.p) {
				f.t.Fatalf("%s: % X reached the reflector", what, r.p)
			}
		case <-tm:
			return
		}
	}
}

func is(want []byte) func([]byte) bool { return func(p []byte) bool { return bytes.Equal(p, want) } }

func tuneREF(t *testing.T, n *Net, f *fakeREF, room string) {
	t.Helper()
	if err := n.Tune(context.Background(), ctl.Target{Host: "127.0.0.1", Port: f.port(), Room: room}); err != nil {
		t.Fatal(err)
	}
}

// linkREF tunes n to REF050 C on f and waits for the link.
func linkREF(t *testing.T, n *Net, s *sink, f *fakeREF) ctl.LoginState {
	t.Helper()
	tuneREF(t, n, f, "REF050 C")
	return s.waitLogin(t, ctl.LoginOK).login
}

// ---- tests ----

// The REF link: the connect, echoed; the login; OKRW links read/write, and
// keepalives go out.
func TestDPlusLoginReadWrite(t *testing.T) {
	f := newFakeREF(t, "OKRW")
	n, s := start(t, nil)
	tuneREF(t, n, f, "ref050c")
	f.next(is(refConnect), time.Second)
	f.next(is(refLogin), time.Second)
	if e := s.waitLogin(t, ctl.LoginOK); e.det != "linked to REF050 C (read/write)" {
		t.Fatalf("detail %q", e.det)
	}
	if st := n.Status(); st.Login != ctl.LoginOK || st.Detail != "linked to REF050 C (read/write)" {
		t.Fatalf("status %+v", st)
	}
	if n.ReceiveOnly() {
		t.Fatal("read/write link says receive-only")
	}
	f.next(is(refPoll), time.Second)
	f.next(is(refPoll), time.Second)
}

// The login's answer is shown, and OKRO is enforced: nothing goes out.
func TestDPlusReceiveOnly(t *testing.T) {
	f := newFakeREF(t, "OKRO")
	n, s := start(t, nil)
	tuneREF(t, n, f, "REF050 C")
	if e := s.waitLogin(t, ctl.LoginOK); e.det != "linked to REF050 C (receive only)" {
		t.Fatalf("detail %q", e.det)
	}
	if !n.ReceiveOnly() {
		t.Fatal("OKRO link not receive-only")
	}
	f.drain()
	if err := n.StartTX(network.CallHeader{Call: 9, Src: "n0call"}); !errors.Is(err, network.ErrReceiveOnly) {
		t.Fatalf("StartTX: %v", err)
	}
	if err := n.StartTXIn(n.Session(), network.CallHeader{Call: 10, Src: "n0call"}); !errors.Is(err, network.ErrReceiveOnly) {
		t.Fatalf("StartTXIn: %v", err)
	}
	fr := proto.NullFrame(0)
	n.WriteVoice(network.VoiceFrame{Call: 9, Codec: network.CodecDStar, Data: fr[:]})
	n.WriteVoice(network.VoiceFrame{Call: 10, Codec: network.CodecDStar, Data: fr[:]})
	n.EndTX(9)
	n.EndTX(10)
	f.noVoice(200*time.Millisecond, "receive-only link")

	// it still receives
	f.send(refHeader(0x0C0C, "REF050 C", "REF050 G", "N0ABC", "", false))
	if h := s.wait(t, "header").h; h.Src != "N0ABC" || h.Room != "REF050 C" {
		t.Fatalf("header %+v", h)
	}
}

// BUSY, FAIL and anything else refuse the link, say why, and unlink.
func TestDPlusRefused(t *testing.T) {
	for _, c := range []struct{ answer, want string }{
		{"BUSY", "refused by REF050 C (BUSY): the reflector is busy"},
		{"FAIL", "refused by REF050 C (FAIL): the reflector did not accept N0CALL; REF reflectors may need the callsign registered"},
		{"NO\x01!", "refused by REF050 C (NO?!)"},
	} {
		t.Run(c.answer, func(t *testing.T) {
			f := newFakeREF(t, c.answer)
			n, s := start(t, nil)
			tuneREF(t, n, f, "REF050 C")
			if e := s.waitLogin(t, ctl.LoginFailed); e.det != c.want {
				t.Fatalf("detail %q", e.det)
			}
			f.next(is(refUnlink), time.Second)
			if n.ReceiveOnly() {
				t.Fatal("refused link says receive-only")
			}
			if err := n.StartTX(network.CallHeader{Call: 9}); err == nil {
				t.Fatal("started on a refused link")
			}
			// a late OKRW does not link
			f.send(refReply("OKRW"))
			time.Sleep(150 * time.Millisecond)
			if st := linkState(n); st != stRefused {
				t.Fatalf("state %d after a late OKRW", st)
			}
			f.noVoice(100*time.Millisecond, "refused link")
		})
	}
}

// Nothing but the answer to the node's own login links: not a keepalive,
// not voice, not an OKRW before the login went out.
func TestDPlusNoLinkWithoutLogin(t *testing.T) {
	f := newFakeREF(t, "")                                       // says nothing by itself
	n, s := start(t, map[string]string{OptAckTimeoutMS: "5000"}) // no connect retries
	tuneREF(t, n, f, "REF050 C")
	f.next(is(refConnect), time.Second)
	f.send(refPoll)
	stillConnecting(t, n, "keepalive before the login")
	f.send(refReply("OKRW"))
	stillConnecting(t, n, "OKRW before the login")
	f.send(refHeader(0x0C0C, "REF050 C", "REF050 G", "N0ABC", "", false))
	stillConnecting(t, n, "voice before the login")
	noEvent(t, s, "header", 50*time.Millisecond)

	f.send(refConnect) // the echo: the login goes out
	f.next(is(refLogin), time.Second)
	if d := n.Status().Detail; d != "logging in to REF050 C as N0CALL" {
		t.Fatalf("detail %q", d)
	}
	f.send(refPoll)
	stillConnecting(t, n, "keepalive between the login and its answer")
	f.send(refReply("OKRW"))
	if e := s.waitLogin(t, ctl.LoginOK); e.det != "linked to REF050 C (read/write)" {
		t.Fatalf("detail %q", e.det)
	}
}

// A REF reflector may send every module: only module C's stream, picked
// by its header, is received; module B's packets and frames whose header
// never came are dropped. Both end forms end the call.
func TestDPlusModuleFilter(t *testing.T) {
	f := newFakeREF(t, "OKRW")
	n, s := start(t, nil)
	linkREF(t, n, s, f)

	frame := func(i int, mark byte) []byte {
		fr := proto.NullFrame(i)
		fr[0] = mark
		return fr[:]
	}
	// module B, and orphan frames
	f.send(refHeader(0x0B0B, "REF050 B", "REF050 G", "N0BBB", "", false))
	for i := 0; i < 3; i++ {
		f.send(refData(0x0B0B, byte(i), frame(i, 0xBB)))
		f.send(refData(0x0D0D, byte(i), frame(i, 0xDD)))
	}
	f.send(refEnd(0x0B0B, 3))
	noEvent(t, s, "header", 150*time.Millisecond)

	// module C, with B's frames in between
	f.send(refHeader(0x0C0C, "REF050 C", "REF050 G", "N0CCC", "ID51", false))
	h := s.wait(t, "header").h
	if h.Src != "N0CCC" || h.Suffix != "ID51" || h.Room != "REF050 C" {
		t.Fatalf("header %+v", h)
	}
	f.send(refHeader(0x0B0C, "REF050 B", "REF050 G", "N0BBB", "", false))
	for i := 0; i < 3; i++ {
		f.send(refData(0x0B0C, byte(i), frame(i, 0xBB)))
		f.send(refData(0x0C0C, byte(i), frame(i, 0xC0+byte(i))))
	}
	for i := 0; i < 3; i++ {
		v := s.wait(t, "voice").f
		if v.Codec != network.CodecDStar || v.Data[0] != 0xC0+byte(i) {
			t.Fatalf("frame %d: % X", i, v.Data)
		}
	}
	f.send(refEnd(0x0C0C, 3))
	s.wait(t, "end")
	noEvent(t, s, "voice", 100*time.Millisecond)

	// RPT1 naming the module, a checked CRC, and xlxd's short end
	f.send(refHeader(0x1C1C, "REF050 G", "REF050 C", "N0DDD", "", true))
	if h := s.wait(t, "header").h; h.Src != "N0DDD" {
		t.Fatalf("header %+v", h)
	}
	f.send(refData(0x1C1C, 0, frame(0, 0x77)))
	if v := s.wait(t, "voice").f; v.Data[0] != 0x77 {
		t.Fatalf("frame % X", v.Data)
	}
	f.send(refEndXLX(0x1C1C, 1))
	s.wait(t, "end")
}

// When the reflector goes quiet the access is gone: the link starts again
// with the connect, and only a fresh login links. A stale answer does not.
func TestDPlusWatchdogLogsInAgain(t *testing.T) {
	f := newFakeREF(t, "OKRW")
	n, s := start(t, map[string]string{OptTimeoutMS: "200"})
	linkREF(t, n, s, f)
	if f.loginCount() != 1 {
		t.Fatalf("%d logins", f.loginCount())
	}
	f.setAnswer("")
	s.waitLogin(t, ctl.LoginPending)
	if err := n.StartTX(network.CallHeader{Call: 9}); err == nil {
		t.Fatal("started after the watchdog")
	}
	f.send(refReply("OKRW")) // a late answer, no login sent since
	stillConnecting(t, n, "a stale OKRW after the watchdog")
	f.setAnswer("OKRO")
	if e := s.waitLogin(t, ctl.LoginOK); e.det != "linked to REF050 C (receive only)" {
		t.Fatalf("detail %q", e.det)
	}
	if f.loginCount() < 2 {
		t.Fatal("linked again without a login")
	}
	if !n.ReceiveOnly() {
		t.Fatal("the new login's access was not taken")
	}
}

// A retune from C to B is a new session: the old socket's late echo,
// answer and voice change nothing, B needs its own login, and B's link
// takes B's streams only.
func TestDPlusRetune(t *testing.T) {
	f := newFakeREF(t, "OKRW")
	n, s := start(t, map[string]string{OptDiscWaitMS: "50"})
	linkREF(t, n, s, f)
	old := f.lastLogin()
	f.setAnswer("")
	f.drain()
	tuneREF(t, n, f, "REF050 B")
	f.next(is(refUnlink), time.Second) // to C, from the old socket
	c := f.next(is(refConnect), time.Second)
	if c.from.String() == old.String() {
		t.Fatal("the retune kept the old socket")
	}
	f.sendTo(old, refConnect)
	f.sendTo(old, refReply("OKRW"))
	f.sendTo(old, refHeader(0x0C0C, "REF050 C", "REF050 G", "N0CCC", "", false))
	stillConnecting(t, n, "the old session's echo and answer")
	noEvent(t, s, "header", 50*time.Millisecond)

	f.sendTo(c.from, refConnect)
	if l := f.next(is(refLogin), time.Second); l.from.String() != c.from.String() {
		t.Fatal("login from the wrong socket")
	}
	f.sendTo(c.from, refReply("OKRW"))
	if e := s.waitLogin(t, ctl.LoginOK); e.det != "linked to REF050 B (read/write)" {
		t.Fatalf("detail %q", e.det)
	}
	f.sendTo(c.from, refHeader(0x0C0D, "REF050 C", "REF050 G", "N0CCC", "", false))
	noEvent(t, s, "header", 100*time.Millisecond)
	f.sendTo(c.from, refHeader(0x0B0D, "REF050 B", "REF050 G", "N0BBB", "", false))
	if h := s.wait(t, "header").h; h.Src != "N0BBB" || h.Room != "REF050 B" {
		t.Fatalf("header %+v", h)
	}
}

// Unlink sends the DPlus unlink, whose echo ends the wait; after it
// nothing goes out and a late answer does not link. The reflector's own
// unlink drops the link.
func TestDPlusUnlink(t *testing.T) {
	f := newFakeREF(t, "OKRW")
	n, s := start(t, map[string]string{OptDiscWaitMS: "3000"})
	linkREF(t, n, s, f)
	f.drain()
	t0 := time.Now()
	if err := n.Unlink(context.Background()); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(t0); d > time.Second {
		t.Fatalf("unlink waited %v: the echo did not end the wait", d)
	}
	f.next(is(refUnlink), time.Second)
	s.waitLogin(t, ctl.LoginOff)
	if err := n.StartTX(network.CallHeader{Call: 9}); err == nil {
		t.Fatal("started after the unlink")
	}

	linkREF(t, n, s, f)
	f.send(refUnlink)
	if e := s.waitLogin(t, ctl.LoginFailed); e.det != "disconnected by REF050 C" {
		t.Fatalf("kick %q", e.det)
	}
	if err := n.StartTX(network.CallHeader{Call: 9}); err == nil {
		t.Fatal("started after the reflector's unlink")
	}
	f.noVoice(100*time.Millisecond, "after the unlink")
}

// A transmission on a read/write link: the header five times, the frames
// and ircDDBGateway's end, byte for byte.
func TestDPlusTXFraming(t *testing.T) {
	f := newFakeREF(t, "OKRW")
	n, s := start(t, nil)
	linkREF(t, n, s, f)
	f.drain()
	if err := n.StartTX(network.CallHeader{Call: 9, Src: "n0xyz", Suffix: "ABCD"}); err != nil {
		t.Fatal(err)
	}
	var frames [][]byte
	for i := 0; i < 3; i++ {
		fr := proto.NullFrame(i)
		fr[0] = 0xA0 + byte(i)
		frames = append(frames, fr[:])
		if err := n.WriteVoice(network.VoiceFrame{Call: 9, Codec: network.CodecDStar, Data: fr[:]}); err != nil {
			t.Fatal(err)
		}
	}
	n.EndTX(9)

	first := f.next(isRefVoice, time.Second).p
	if len(first) != 58 {
		t.Fatalf("first packet is %d bytes: % X", len(first), first)
	}
	stream := uint16(first[14]) | uint16(first[15])<<8
	hdr := refHeader(stream, "REF050 C", "N0CALL B", "N0XYZ", "ABCD", true)
	if !bytes.Equal(first, hdr) {
		t.Fatalf("header\n got % X\nwant % X", first, hdr)
	}
	for i := 1; i < 5; i++ {
		if p := f.next(isRefVoice, time.Second).p; !bytes.Equal(p, hdr) {
			t.Fatalf("header %d: % X", i, p)
		}
	}
	for i, fr := range frames {
		if p, want := f.next(isRefVoice, time.Second).p, refData(stream, byte(i), fr); !bytes.Equal(p, want) {
			t.Fatalf("frame %d\n got % X\nwant % X", i, p, want)
		}
	}
	if p, want := f.next(isRefVoice, time.Second).p, refEnd(stream, 3); !bytes.Equal(p, want) {
		t.Fatalf("end\n got % X\nwant % X", p, want)
	}
}

// A REF target needs a module; DExtra's port is not DPlus's.
func TestDPlusTarget(t *testing.T) {
	n, _ := start(t, nil)
	if err := n.Tune(context.Background(), ctl.Target{Host: "127.0.0.1", Room: "REF050"}); err == nil {
		t.Fatal("REF050 with no module accepted")
	}
	tg, err := proto.ParseTarget("REF050C")
	if err != nil || tg.Proto != proto.DPlus || tg.Proto.Port() != 20001 {
		t.Fatalf("%+v %v", tg, err)
	}
}
