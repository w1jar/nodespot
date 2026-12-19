// SPDX-License-Identifier: GPL-3.0-or-later

package m17

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	proto "github.com/w1jar/nodespot/internal/dv/m17"
	"github.com/w1jar/nodespot/internal/dv/network"
)

// ---- fake reflector ----

type fakeRef struct {
	t    *testing.T
	conn *net.UDPConn
	mu   sync.Mutex
	mode string // "ack", "nack", "silent"
	ackD bool   // answer DISC with the 4-byte ack
	peer *net.UDPAddr
	got  chan []byte
}

func newFakeRef(t *testing.T) *fakeRef {
	t.Helper()
	c, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeRef{t: t, conn: c, mode: "ack", ackD: true, got: make(chan []byte, 4096)}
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
			mode, ackD := f.mode, f.ackD
			f.mu.Unlock()
			// record before replying: once the client has the reply, a test
			// may drain got and must find this packet already there
			select {
			case f.got <- p:
			default:
			}
			if l == proto.ConnLen && string(p[:4]) == "CONN" {
				switch mode {
				case "ack":
					c.WriteToUDP([]byte("ACKN"), from)
				case "nack":
					c.WriteToUDP([]byte("NACK"), from)
				}
			}
			if l == proto.AddrLen && string(p[:4]) == "DISC" && ackD {
				c.WriteToUDP([]byte("DISC"), from)
			}
		}
	}()
	return f
}

func (f *fakeRef) port() int { return f.conn.LocalAddr().(*net.UDPAddr).Port }

func (f *fakeRef) setMode(m string) {
	f.mu.Lock()
	f.mode = m
	f.mu.Unlock()
}

func (f *fakeRef) send(p []byte) {
	f.mu.Lock()
	peer := f.peer
	f.mu.Unlock()
	if peer == nil {
		f.t.Fatal("no peer yet")
	}
	f.conn.WriteToUDP(p, peer)
}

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

func kindIs(k string) func([]byte) bool {
	return func(p []byte) bool { return len(p) >= 4 && string(p[:4]) == k }
}

func (f *fakeRef) noneFor(k string, d time.Duration) bool {
	tm := time.After(d)
	for {
		select {
		case p := <-f.got:
			if kindIs(k)(p) {
				return false
			}
		case <-tm:
			return true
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

func newSink() *sink                        { return &sink{ch: make(chan event, 4096)} }
func (s *sink) Header(h network.CallHeader) { s.ch <- event{kind: "header", h: h} }
func (s *sink) Voice(f network.VoiceFrame)  { s.ch <- event{kind: "voice", f: f} }
func (s *sink) End(c uint64)                { s.ch <- event{kind: "end", call: c} }
func (s *sink) Login(l ctl.LoginState, d string) {
	s.ch <- event{kind: "login", login: l, det: d}
}

func (s *sink) wait(t *testing.T, match func(event) bool, d time.Duration) event {
	t.Helper()
	tm := time.After(d)
	for {
		select {
		case e := <-s.ch:
			if match(e) {
				return e
			}
		case <-tm:
			t.Fatal("timeout waiting for event")
			return event{}
		}
	}
}

func loginIs(st ctl.LoginState, sub string) func(event) bool {
	return func(e event) bool {
		return e.kind == "login" && e.login == st && strings.Contains(e.det, sub)
	}
}

func kind(k string) func(event) bool { return func(e event) bool { return e.kind == k } }

// ---- setup ----

// waitLong bounds waits for something that should happen. They return as
// soon as it does; the bound only has to outlast a slow, loaded CI runner.
const waitLong = 10 * time.Second

// fastOpts keeps the timers short enough for quick tests but long enough
// that a stall under -race on a loaded machine does not fire a retry, the
// watchdog or the RX timeout in the middle of a test. Tests about those
// timers set their own.
var fastOpts = map[string]string{
	OptAckTimeoutMS: "250", OptTimeoutMS: "5000", OptRxTimeoutMS: "300", OptTickMS: "5", OptDiscWaitMS: "200", OptCAN: "3",
}

// withOpts returns fastOpts with the given options replaced.
func withOpts(kv ...string) map[string]string {
	o := map[string]string{}
	for k, v := range fastOpts {
		o[k] = v
	}
	for i := 0; i+1 < len(kv); i += 2 {
		o[kv[i]] = kv[i+1]
	}
	return o
}

type rig struct {
	n   *Net
	ref *fakeRef
	s   *sink
	ctx context.Context
}

func newRig(t *testing.T, mode string, opts map[string]string) *rig {
	t.Helper()
	ref := newFakeRef(t)
	ref.setMode(mode)
	if opts == nil {
		opts = fastOpts
	}
	n, err := New(ctl.NetConfig{Mode: ctl.ModeM17, Enabled: true, Options: opts}, ctl.Identity{Callsign: "N0CALL"})
	if err != nil {
		t.Fatal(err)
	}
	s := newSink()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { n.Run(ctx, s); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return &rig{n: n, ref: ref, s: s, ctx: ctx}
}

func (r *rig) tune(t *testing.T, room string) {
	t.Helper()
	if err := r.n.Tune(r.ctx, ctl.Target{Room: room, Host: "127.0.0.1", Port: r.ref.port()}); err != nil {
		t.Fatal(err)
	}
}

func linked(t *testing.T) *rig {
	t.Helper()
	r := newRig(t, "ack", nil)
	r.tune(t, "M17-XXX C")
	r.s.wait(t, loginIs(ctl.LoginOK, "M17-XXX C"), waitLong)
	return r
}

func me(t *testing.T) proto.Address {
	a, err := proto.EncodeCallsign("N0CALL")
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// ---- link ----

func TestRegistered(t *testing.T) {
	if _, err := network.New(ctl.NetConfig{Mode: ctl.ModeM17}, ctl.Identity{Callsign: "N0CALL"}); err != nil {
		t.Fatal(err)
	}
	if _, err := New(ctl.NetConfig{}, ctl.Identity{}); err == nil {
		t.Fatal("no callsign accepted")
	}
}

func TestConnectAckn(t *testing.T) {
	r := newRig(t, "ack", nil)
	if st := r.n.Status(); st.Login != ctl.LoginOff {
		t.Fatalf("status %+v", st)
	}
	r.tune(t, "M17-XXX C")
	p := r.ref.next(kindIs("CONN"), waitLong)
	c, err := proto.UnmarshalControl(p)
	if err != nil || c.Module != 'C' || c.Addr != me(t) {
		t.Fatalf("conn %+v %v", c, err)
	}
	r.s.wait(t, loginIs(ctl.LoginOK, ""), waitLong)
	if st := r.n.Status(); st.Login != ctl.LoginOK || ctl.NotAnswering(st.Login, st.Detail) {
		t.Fatalf("status %+v", st)
	}
}

func TestNack(t *testing.T) {
	r := newRig(t, "nack", nil)
	r.tune(t, "M17-XXX C")
	r.s.wait(t, loginIs(ctl.LoginFailed, "NACK"), waitLong)
	r.ref.next(kindIs("CONN"), waitLong)
	for len(r.ref.got) > 0 {
		<-r.ref.got
	}
	if !r.ref.noneFor("CONN", 600*time.Millisecond) { // past two ack timeouts
		t.Fatal("CONN resent after NACK")
	}
	if st := r.n.Status(); st.Login != ctl.LoginFailed {
		t.Fatalf("status %+v", st)
	}
	// a new tune tries again
	r.ref.setMode("ack")
	r.tune(t, "M17-XXX D")
	r.s.wait(t, loginIs(ctl.LoginOK, ""), waitLong)
}

func TestConnRetryBackoff(t *testing.T) {
	r := newRig(t, "silent", withOpts(OptAckTimeoutMS, "100"))
	r.tune(t, "M17-XXX C")
	var at []time.Time
	for i := 0; i < 4; i++ {
		r.ref.next(kindIs("CONN"), waitLong)
		at = append(at, time.Now())
	}
	// retries come 100, 200 and 400 ms apart; compare the first gap with
	// the last so scheduling jitter on a loaded runner cannot invert them
	if d1, d3 := at[1].Sub(at[0]), at[3].Sub(at[2]); d3 <= d1 {
		t.Fatalf("no backoff: %v then %v", d1, d3)
	}
	e := r.s.wait(t, loginIs(ctl.LoginPending, "no reply from"), waitLong)
	if !ctl.NotAnswering(e.login, e.det) {
		t.Fatalf("%+v", e)
	}
	r.ref.setMode("ack")
	r.s.wait(t, loginIs(ctl.LoginOK, ""), waitLong)
}

func TestPingPong(t *testing.T) {
	r := linked(t)
	ping := append([]byte("PING"), func() []byte { b := proto.Address(0x1234).Bytes(); return b[:] }()...)
	r.ref.send(ping)
	p := r.ref.next(kindIs("PONG"), waitLong)
	c, err := proto.UnmarshalControl(p)
	if err != nil || c.Addr != me(t) || len(p) != 10 {
		t.Fatalf("pong %x %v", p, err)
	}
}

func TestWatchdogReconnect(t *testing.T) {
	r := newRig(t, "ack", withOpts(OptTimeoutMS, "300"))
	r.tune(t, "M17-XXX C")
	r.s.wait(t, loginIs(ctl.LoginOK, "M17-XXX C"), waitLong)
	r.ref.setMode("silent")
	e := r.s.wait(t, loginIs(ctl.LoginPending, "no reply from"), waitLong)
	_ = e
	r.ref.next(kindIs("CONN"), waitLong)
	r.ref.setMode("ack")
	r.s.wait(t, loginIs(ctl.LoginOK, ""), waitLong)
}

// PINGs keep the link past the watchdog.
func TestPingsKeepLink(t *testing.T) {
	r := newRig(t, "ack", withOpts(OptTimeoutMS, "500"))
	r.tune(t, "M17-XXX C")
	r.s.wait(t, loginIs(ctl.LoginOK, "M17-XXX C"), waitLong)
	ping := append([]byte("PING"), make([]byte, 6)...)
	end := time.Now().Add(1200 * time.Millisecond)
	for time.Now().Before(end) {
		r.ref.send(ping)
		time.Sleep(50 * time.Millisecond)
	}
	if st := r.n.Status(); st.Login != ctl.LoginOK {
		t.Fatalf("status %+v", st)
	}
}

func TestServerDisc(t *testing.T) {
	r := linked(t)
	b := proto.Address(0x1234).Bytes()
	r.ref.send(append([]byte("DISC"), b[:]...))
	r.s.wait(t, loginIs(ctl.LoginFailed, "disconnected by"), waitLong)
	for len(r.ref.got) > 0 {
		<-r.ref.got
	}
	if !r.ref.noneFor("CONN", 400*time.Millisecond) {
		t.Fatal("reconnected after being kicked")
	}
}

func TestClientUnlink(t *testing.T) {
	// a long DISC wait, so an Unlink that waited for it rather than for
	// the ack stands out even on a slow runner
	r := newRig(t, "ack", withOpts(OptDiscWaitMS, "5000"))
	r.tune(t, "M17-XXX C")
	r.s.wait(t, loginIs(ctl.LoginOK, "M17-XXX C"), waitLong)
	t0 := time.Now()
	if err := r.n.Unlink(r.ctx); err != nil {
		t.Fatal(err)
	}
	if time.Since(t0) > 2500*time.Millisecond {
		t.Fatalf("unlink waited for the ack timeout: %v", time.Since(t0))
	}
	p := r.ref.next(kindIs("DISC"), waitLong)
	if c, err := proto.UnmarshalControl(p); err != nil || c.Short || c.Addr != me(t) {
		t.Fatalf("disc %x %v", p, err)
	}
	if st := r.n.Status(); st.Login != ctl.LoginOff {
		t.Fatalf("status %+v", st)
	}
}

func TestUnlinkNoAckTimesOut(t *testing.T) {
	r := linked(t)
	r.ref.mu.Lock()
	r.ref.ackD = false
	r.ref.mu.Unlock()
	t0 := time.Now()
	r.n.Unlink(r.ctx)
	if d := time.Since(t0); d < 150*time.Millisecond || d > 5*time.Second {
		t.Fatalf("unlink took %v", d)
	}
	if st := r.n.Status(); st.Login != ctl.LoginOff {
		t.Fatalf("status %+v", st)
	}
}

func TestRetuneModule(t *testing.T) {
	r := linked(t)
	r.tune(t, "M17-XXX D")
	r.ref.next(kindIs("DISC"), waitLong)
	p := r.ref.next(func(p []byte) bool { return kindIs("CONN")(p) && p[10] == 'D' }, waitLong)
	if len(p) != proto.ConnLen {
		t.Fatalf("conn %x", p)
	}
	r.s.wait(t, loginIs(ctl.LoginOK, "M17-XXX D"), waitLong)
}

func TestTuneErrors(t *testing.T) {
	n, _ := New(ctl.NetConfig{}, ctl.Identity{Callsign: "N0CALL"})
	for _, tg := range []ctl.Target{
		{Room: "M17-XXX C"},                    // no host
		{Host: "192.0.2.1"},                    // no room, no module option
		{Room: "m17-xxx c", Host: "192.0.2.1"}, // bad room
		{Room: "M17-XXX C", Host: "192.0.2.1", Port: 70000},
	} {
		if err := n.Tune(context.Background(), tg); err == nil {
			t.Fatalf("tune %+v succeeded", tg)
		}
	}
}

func TestConfigFallbackTarget(t *testing.T) {
	ref := newFakeRef(t)
	opts := map[string]string{OptModule: "K", OptReflector: "M17-XXX", OptTickMS: "5"}
	n, err := New(ctl.NetConfig{Mode: ctl.ModeM17, Enabled: true, Address: "127.0.0.1", Port: ref.port(), Options: opts}, ctl.Identity{Callsign: "N0CALL"})
	if err != nil {
		t.Fatal(err)
	}
	s := newSink()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { n.Run(ctx, s); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	time.Sleep(100 * time.Millisecond)
	if len(ref.got) != 0 {
		t.Fatal("linked at start")
	}
	if err := n.Tune(ctx, ctl.Target{}); err != nil {
		t.Fatal(err)
	}
	if p := ref.next(kindIs("CONN"), waitLong); p[10] != 'K' {
		t.Fatalf("conn %x", p)
	}
}

func TestShutdownSendsDisc(t *testing.T) {
	ref := newFakeRef(t)
	n, _ := New(ctl.NetConfig{Mode: ctl.ModeM17, Enabled: true, Options: fastOpts}, ctl.Identity{Callsign: "N0CALL"})
	s := newSink()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { n.Run(ctx, s); close(done) }()
	n.Tune(ctx, ctl.Target{Room: "M17-XXX C", Host: "127.0.0.1", Port: ref.port()})
	s.wait(t, loginIs(ctl.LoginOK, ""), waitLong)
	cancel()
	<-done
	ref.next(kindIs("DISC"), waitLong)
}

// ---- RX ----

func rxPacket(sid uint16, fn uint16, a, b byte) proto.Stream {
	dst, _ := proto.EncodeCallsign("M17-XXX C")
	src, _ := proto.EncodeCallsign("N1CALL")
	ty, _ := proto.VoiceType(0)
	s := proto.Stream{StreamID: sid, FN: fn, LSF: proto.LSF{Dst: dst, Src: src, Type: ty}}
	for i := 0; i < 8; i++ {
		s.Payload[i], s.Payload[8+i] = a+byte(i), b+byte(i)
	}
	return s
}

func (r *rig) sendStream(s proto.Stream) {
	b := s.Marshal()
	r.ref.send(b[:])
}

func TestRxCall(t *testing.T) {
	r := linked(t)
	r.sendStream(rxPacket(0x4242, 0, 0x10, 0x20))
	h := r.s.wait(t, kind("header"), waitLong).h
	if h.Src != "N1CALL" || h.Room != "M17-XXX C" {
		t.Fatalf("header %+v", h)
	}
	r.sendStream(rxPacket(0x4242, 1, 0x30, 0x40))
	r.sendStream(rxPacket(0x4242, 2|proto.LastFrame, 0x50, 0x60))
	var got [][]byte
	for len(got) < 6 {
		e := r.s.wait(t, kind("voice"), waitLong)
		if e.f.Codec != network.CodecC2 || len(e.f.Data) != 8 || e.f.Call != h.Call || e.f.Seq != uint32(len(got)) {
			t.Fatalf("frame %+v", e.f)
		}
		got = append(got, e.f.Data)
	}
	for i, base := range []byte{0x10, 0x20, 0x30, 0x40, 0x50, 0x60} {
		if got[i][0] != base || got[i][7] != base+7 {
			t.Fatalf("frame %d = %x", i, got[i])
		}
	}
	if e := r.s.wait(t, kind("end"), waitLong); e.call != h.Call {
		t.Fatalf("end %+v", e)
	}
	// next call gets a new id
	r.sendStream(rxPacket(0x4243, 0, 1, 2))
	if h2 := r.s.wait(t, kind("header"), waitLong).h; h2.Call == h.Call {
		t.Fatal("call id reused")
	}
}

func TestRxCRCErrorCounted(t *testing.T) {
	r := linked(t)
	s := rxPacket(7, 0, 1, 2)
	b := s.Marshal()
	b[53] ^= 0xFF
	r.ref.send(b[:])
	r.s.wait(t, kind("header"), waitLong)
	r.s.wait(t, kind("voice"), waitLong)
	if r.n.CRCErrors() != 1 {
		t.Fatalf("crc errors %d", r.n.CRCErrors())
	}
	// garbage of the right length and a short one are ignored
	r.ref.send(append([]byte("M17 "), make([]byte, 10)...))
	r.ref.send(bytes.Repeat([]byte{1}, 54))
	time.Sleep(50 * time.Millisecond)
}

func TestRxTimeoutEnd(t *testing.T) {
	r := linked(t)
	r.sendStream(rxPacket(9, 0, 1, 2))
	h := r.s.wait(t, kind("header"), waitLong).h
	e := r.s.wait(t, kind("end"), waitLong)
	if e.call != h.Call {
		t.Fatalf("end %+v", e)
	}
}

func TestRxDuplicateAndSecondStream(t *testing.T) {
	r := linked(t)
	r.sendStream(rxPacket(1, 0, 1, 2))
	r.sendStream(rxPacket(1, 0, 1, 2)) // duplicate
	r.sendStream(rxPacket(2, 0, 9, 9)) // other stream while the first is active
	r.s.wait(t, kind("header"), waitLong)
	n := 0
	for {
		select {
		case e := <-r.s.ch:
			if e.kind == "voice" {
				n++
			}
			if e.kind == "header" {
				t.Fatal("second stream started a call")
			}
			continue
		case <-time.After(40 * time.Millisecond):
		}
		break
	}
	if n < 1 {
		t.Fatal("no voice")
	}
}

func TestRxIgnoredWhenNotLinked(t *testing.T) {
	r := newRig(t, "silent", nil)
	r.tune(t, "M17-XXX C")
	r.ref.next(kindIs("CONN"), waitLong)
	r.sendStream(rxPacket(1, 0, 1, 2))
	select {
	case e := <-r.s.ch:
		if e.kind == "header" || e.kind == "voice" {
			t.Fatalf("event %+v", e)
		}
	case <-time.After(60 * time.Millisecond):
	}
}

func TestRxEncryptedIgnored(t *testing.T) {
	r := linked(t)
	s := rxPacket(5, 0, 1, 2)
	s.LSF.Type |= 1 << 3
	r.sendStream(s)
	select {
	case e := <-r.s.ch:
		if e.kind == "header" {
			t.Fatal("encrypted stream played")
		}
	case <-time.After(60 * time.Millisecond):
	}
}

// ---- TX ----

func c2(i int) []byte {
	b := make([]byte, 8)
	for k := range b {
		b[k] = byte(i*8 + k + 1)
	}
	return b
}

func (r *rig) collect(t *testing.T, n int) []proto.Stream {
	t.Helper()
	var out []proto.Stream
	for len(out) < n {
		p := r.ref.next(proto.IsStream, waitLong)
		s, err := proto.UnmarshalStream(p)
		if err != nil {
			t.Fatalf("packet: %v", err)
		}
		out = append(out, s)
	}
	return out
}

func TestTxFramingOdd(t *testing.T) {
	r := linked(t)
	if err := r.n.StartTX(network.CallHeader{Call: 1, Src: "N0CALL"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		r.n.WriteVoice(network.VoiceFrame{Call: 1, Codec: network.CodecC2, Data: c2(i)})
	}
	r.n.EndTX(1)
	ps := r.collect(t, 3)
	dst, _ := proto.EncodeCallsign("M17-XXX C")
	ty, _ := proto.VoiceType(3)
	for i, s := range ps {
		if s.StreamID == 0 || s.StreamID != ps[0].StreamID {
			t.Fatalf("stream id %x", s.StreamID)
		}
		if s.LSF.Dst != dst || s.LSF.Src != me(t) || s.LSF.Type != ty || s.LSF.Meta != [14]byte{} {
			t.Fatalf("lsf %+v", s.LSF)
		}
		if s.Counter() != uint16(i) || s.Last() != (i == 2) {
			t.Fatalf("fn[%d] = %#x", i, s.FN)
		}
	}
	if !bytes.Equal(ps[0].Payload[:8], c2(0)) || !bytes.Equal(ps[1].Payload[8:], c2(3)) || !bytes.Equal(ps[2].Payload[:8], c2(4)) {
		t.Fatal("payload mismatch")
	}
	if !bytes.Equal(ps[2].Payload[8:], Silence[:]) {
		t.Fatalf("pad %x", ps[2].Payload[8:])
	}
	// a second call has a fresh stream id and FN restarts
	r.n.StartTX(network.CallHeader{Call: 2})
	r.n.WriteVoice(network.VoiceFrame{Call: 2, Data: c2(0)})
	r.n.WriteVoice(network.VoiceFrame{Call: 2, Data: c2(1)})
	r.n.EndTX(2)
	p2 := r.collect(t, 1)[0]
	if p2.Counter() != 0 || !p2.Last() {
		t.Fatalf("fn %#x", p2.FN)
	}
}

func TestTxEvenAndEmpty(t *testing.T) {
	r := linked(t)
	r.n.StartTX(network.CallHeader{Call: 1})
	for i := 0; i < 4; i++ {
		r.n.WriteVoice(network.VoiceFrame{Call: 1, Data: c2(i)})
	}
	r.n.EndTX(1)
	ps := r.collect(t, 2)
	if ps[0].Last() || !ps[1].Last() || ps[1].Counter() != 1 {
		t.Fatalf("fn %#x %#x", ps[0].FN, ps[1].FN)
	}
	r.n.StartTX(network.CallHeader{Call: 2})
	r.n.EndTX(2)
	if p := r.collect(t, 1)[0]; !p.Last() {
		t.Fatalf("fn %#x", p.FN)
	}
}

func TestTxErrors(t *testing.T) {
	n, _ := New(ctl.NetConfig{}, ctl.Identity{Callsign: "N0CALL"})
	if err := n.StartTX(network.CallHeader{Call: 1}); err == nil {
		t.Fatal("StartTX while unlinked")
	}
	r := linked(t)
	r.n.StartTX(network.CallHeader{Call: 1})
	if err := r.n.WriteVoice(network.VoiceFrame{Call: 1, Data: make([]byte, 7)}); err == nil {
		t.Fatal("short frame accepted")
	}
	if err := r.n.WriteVoice(network.VoiceFrame{Call: 9, Data: c2(0)}); err != nil {
		t.Fatal(err)
	}
}

func TestSuffixAndBroadcastDst(t *testing.T) {
	ref := newFakeRef(t)
	opts := map[string]string{OptSuffix: "B", OptModule: "C", OptTickMS: "5"}
	n, err := New(ctl.NetConfig{Mode: ctl.ModeM17, Enabled: true, Options: opts}, ctl.Identity{Callsign: "n0call"})
	if err != nil {
		t.Fatal(err)
	}
	s := newSink()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { n.Run(ctx, s); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	n.Tune(ctx, ctl.Target{Host: "127.0.0.1", Port: ref.port()})
	s.wait(t, loginIs(ctl.LoginOK, ""), waitLong)
	c, _ := proto.UnmarshalControl(ref.next(kindIs("CONN"), waitLong))
	if c.Addr.String() != "N0CALL B" {
		t.Fatalf("callsign %q", c.Addr)
	}
	n.StartTX(network.CallHeader{Call: 1})
	n.EndTX(1)
	st, _ := proto.UnmarshalStream(ref.next(proto.IsStream, waitLong))
	if st.LSF.Dst != proto.AddrBroadcast || st.LSF.Src.String() != "N0CALL B" {
		t.Fatalf("lsf %+v", st.LSF)
	}
}

// A stream the client joins mid-call (the first packet seen has a frame
// number above 0) starts a call from the LSF every packet carries, and the
// frames before it arriving late do not start a second one.
func TestRxLateEntry(t *testing.T) {
	r := linked(t)
	r.sendStream(rxPacket(0x5151, 7, 0x10, 0x20))
	h := r.s.wait(t, kind("header"), waitLong).h
	if h.Src != "N1CALL" || h.Room != "M17-XXX C" {
		t.Fatalf("header %+v", h)
	}
	r.sendStream(rxPacket(0x5151, 8, 0x30, 0x40))
	r.sendStream(rxPacket(0x5151, 3, 0x50, 0x60)) // an earlier packet, late
	r.sendStream(rxPacket(0x5151, 9|proto.LastFrame, 0x70, 0x80))
	for n := 0; n < 6; n++ {
		if e := r.s.wait(t, kind("voice"), waitLong); e.f.Call != h.Call {
			t.Fatalf("frame %+v", e.f)
		}
	}
	if e := r.s.wait(t, kind("end"), waitLong); e.call != h.Call {
		t.Fatalf("end %+v", e)
	}
	select {
	case e := <-r.s.ch:
		t.Fatalf("extra event %+v", e)
	case <-time.After(40 * time.Millisecond):
	}
}

func TestNewerFN(t *testing.T) {
	for _, c := range []struct {
		fn, last uint16
		newer    bool
	}{
		{5, 5, false},      // duplicate
		{4, 5, false},      // one late
		{0x7FE6, 5, false}, // 31 behind across the wrap
		{0x7FE5, 5, false}, // 32 behind
		{6, 5, true},       // next
		{40, 5, true},      // a gap
		{0, 0x7FFF, true},  // the 15-bit counter wraps
		{3, 0x7FFE, true},  // a gap across the wrap
		{0x7FFF, 1, false}, // two late across the wrap
		{0, 40, false},     // urfd starts counting again after a repeated header
		{0, 24, false},     // the same, early in the call
		{0x3FFF, 0, true},  // the most ahead that is newer
		{0x4000, 0, false}, // half the counter: behind
	} {
		if got := newerFN(c.fn, c.last); got != c.newer {
			t.Errorf("newerFN(%#x, %#x) = %v, want %v", c.fn, c.last, got, c.newer)
		}
	}
}

// fnRig feeds packets to a Net's receiver directly, 40 ms apart on a fake
// clock, as the reflector sends them.
type fnRig struct {
	n   *Net
	s   *sink
	now time.Time
}

func newFNRig() *fnRig {
	s := newSink()
	return &fnRig{n: &Net{sink: s, rxTO: DefaultRxTimeout}, s: s, now: time.Unix(1000, 0)}
}

func (f *fnRig) send(sid, fn uint16, mark byte) { f.sendFrom("N1CALL", sid, fn, mark) }

// sendFrom sends a packet from another caller (the payload depends on mark
// only, so another caller can send the same sound).
func (f *fnRig) sendFrom(src string, sid, fn uint16, mark byte) {
	p := rxPacket(sid, fn, mark, mark)
	p.LSF.Src, _ = proto.EncodeCallsign(src)
	b := p.Marshal()
	f.n.mu.Lock()
	f.n.onStream(b[:], f.now)
	f.n.unlock()
	f.now = f.now.Add(40 * time.Millisecond)
}

// events gives what reached the sink: "h" a header, "e" an end and the mark
// of each packet played (one per packet, its two frames checked).
func (f *fnRig) events(t *testing.T) []string {
	t.Helper()
	var out []string
	var half byte
	odd := false
	for len(f.s.ch) > 0 {
		e := <-f.s.ch
		switch e.kind {
		case "header":
			out = append(out, "h")
		case "end":
			out = append(out, "e")
		case "voice":
			if !odd {
				half = e.f.Data[0]
			} else {
				if e.f.Data[0] != half {
					t.Fatalf("frames of one packet differ: %x %x", half, e.f.Data[0])
				}
				out = append(out, fmt.Sprintf("%d", half))
			}
			odd = !odd
		}
	}
	return out
}

func marks(from, to int) []string {
	var out []string
	for i := from; i <= to; i++ {
		out = append(out, fmt.Sprintf("%d", i))
	}
	return out
}

// TestRxFNRestartEarly: the count starting again less than 32 packets into a
// call (24 -> 0) was taken for late packets: the rest of the call was
// silent, its last frame lost, and the next caller's header dropped. (A
// count that starts again 1 packet into a call overtakes the old one at
// once: its first 2 packets are taken for late ones and dropped.)
func TestRxFNRestartEarly(t *testing.T) {
	for _, last := range []int{2, 3, 24, 31, 32, 40} {
		f := newFNRig()
		for i := 0; i <= last; i++ {
			f.send(0x1111, uint16(i), byte(i))
		}
		f.events(t)
		for i := 0; i < 16; i++ {
			fn := uint16(i)
			if i == 15 {
				fn |= proto.LastFrame
			}
			f.send(0x1111, fn, byte(100+i))
		}
		want := append(marks(100, 115), "e")
		if got := f.events(t); !slices.Equal(got, want) {
			t.Errorf("%d -> 0: %v, want %v", last, got, want)
		}
		f.send(0x2222, 0, 50) // the next caller, 40 ms later
		if got := f.events(t); !slices.Equal(got, []string{"h", "50"}) {
			t.Errorf("%d -> 0, next caller: %v", last, got)
		}
	}
}

// TestRxFNLateCopyNotPlayed: one packet from behind (31 or 32 packets, or
// far) is a late copy while the count goes on, and is never played; a
// copy of an earlier stretch of up to restartRun-1 packets neither.
func TestRxFNLateCopyNotPlayed(t *testing.T) {
	for _, late := range [][]uint16{{101}, {100}, {50}, {100, 101}, {132}} {
		f := newFNRig()
		for i := 100; i <= 132; i++ {
			f.send(0x1111, uint16(i), byte(i))
		}
		f.events(t)
		for _, fn := range late {
			f.send(0x1111, fn, 0xEE)
		}
		f.send(0x1111, 133, 133)
		if got := f.events(t); !slices.Equal(got, []string{"133"}) {
			t.Errorf("late %v: %v, want only 133", late, got)
		}
	}
}

// TestRxFNRestartShortEnd: a count starting again with fewer than
// restartRun packets left still plays them and ends the call on the last
// frame.
func TestRxFNRestartShortEnd(t *testing.T) {
	f := newFNRig()
	for i := 0; i <= 50; i++ {
		f.send(0x1111, uint16(i), byte(i))
	}
	f.events(t)
	f.send(0x1111, 0, 200)
	f.send(0x1111, 1|proto.LastFrame, 201)
	if got, want := f.events(t), []string{"200", "201", "e"}; !slices.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}

// TestRxFNRestartWithLoss: a packet lost in the new count does not stop
// the restart; a duplicate in it does not count; stale packets held before
// the new start are not played.
func TestRxFNRestartWithLoss(t *testing.T) {
	f := newFNRig()
	for i := 0; i <= 60; i++ {
		f.send(0x1111, uint16(i), byte(i))
	}
	f.events(t)
	f.send(0x1111, 30, 0xEE) // a late copy, then the count starts again
	f.send(0x1111, 0, 200)
	f.send(0x1111, 0, 200) // duplicate
	f.send(0x1111, 2, 202) // 1 lost
	if got := f.events(t); len(got) != 0 {
		t.Fatalf("played before the restart is known: %v", got)
	}
	f.send(0x1111, 3, 203)
	f.send(0x1111, 4, 204)
	if got, want := f.events(t), []string{"200", "202", "203", "204"}; !slices.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}

// TestRxFNLoneOldEnd: one packet from behind with the last frame (an old
// end arriving late, or an earlier call's end on a reused stream ID) does
// not end the call that plays now.
func TestRxFNLoneOldEnd(t *testing.T) {
	f := newFNRig()
	for i := 100; i <= 132; i++ {
		f.send(0x1111, uint16(i), byte(i))
	}
	f.events(t)
	f.send(0x1111, 125|proto.LastFrame, 0xEE)
	f.send(0x1111, 133, 133)
	if got := f.events(t); !slices.Equal(got, []string{"133"}) {
		t.Errorf("late end: %v, want only 133", got)
	}

	f = newFNRig() // an earlier call's end, the stream ID used again
	for i := 0; i <= 10; i++ {
		fn := uint16(i)
		if i == 10 {
			fn |= proto.LastFrame
		}
		f.send(0x1111, fn, byte(i))
	}
	for i := 0; i <= 20; i++ {
		f.send(0x1111, uint16(i), byte(100+i))
	}
	f.events(t)
	f.send(0x1111, 10|proto.LastFrame, 10)
	f.send(0x1111, 21, 121)
	if got := f.events(t); !slices.Equal(got, []string{"121"}) {
		t.Errorf("old call's end: %v, want only 121", got)
	}
}

// TestRxFNOldCopyAfterRestart: after the count started again, a late copy
// of the old count (a forward jump to where it stopped, or before it) is not
// played between the new packets; a packet past where the old count stopped
// plays; a real gap of lost packets plays once the packets after it
// confirm it; and after oldWindow packets a jump plays at once again.
func TestRxFNOldCopyAfterRestart(t *testing.T) {
	restart := func() *fnRig { // 0 to 24, then the count starts again: 0, 1, 2
		f := newFNRig()
		for i := 0; i <= 24; i++ {
			f.send(0x1111, uint16(i), byte(i))
		}
		for i := 0; i <= 2; i++ {
			f.send(0x1111, uint16(i), byte(100+i))
		}
		if got := f.events(t); !slices.Equal(got[len(got)-3:], marks(100, 102)) {
			t.Fatalf("restart: %v", got)
		}
		return f
	}
	for _, old := range []uint16{24, 20, 5} {
		f := restart()
		f.send(0x1111, old, 0xEE)
		for i := 3; i <= 6; i++ {
			f.send(0x1111, uint16(i), byte(100+i))
		}
		if got, want := f.events(t), marks(103, 106); !slices.Equal(got, want) {
			t.Errorf("old copy of %d: %v, want %v", old, got, want)
		}
	}

	f := restart() // past where the old count stopped: not a copy
	f.send(0x1111, 25, 125)
	if got := f.events(t); !slices.Equal(got, []string{"125"}) {
		t.Errorf("25 after the restart: %v", got)
	}

	f = restart() // one lost packet (a step of restartGap) plays at once
	f.send(0x1111, 4, 104)
	if got := f.events(t); !slices.Equal(got, []string{"104"}) {
		t.Errorf("one lost: %v", got)
	}

	f = restart() // 7 lost: held until the packets after it confirm it
	var lw lockedWriter
	f.n.SetLogger(slog.New(slog.NewTextHandler(&lw, nil)))
	f.send(0x1111, 10, 110)
	f.send(0x1111, 11, 111)
	if got := f.events(t); len(got) != 0 {
		t.Fatalf("gap played before confirmed: %v", got)
	}
	f.send(0x1111, 12, 112)
	f.send(0x1111, 13, 113)
	if got, want := f.events(t), marks(110, 113); !slices.Equal(got, want) {
		t.Errorf("gap of 7: %v, want %v", got, want)
	}
	if strings.Contains(lw.String(), "went back") {
		t.Errorf("a gap logged as the count going back:\n%s", lw.String())
	}

	f = restart() // oldWindow packets later a jump plays at once
	for i := 3; i < oldWindow; i++ {
		f.send(0x1111, uint16(i), byte(i))
	}
	f.events(t)
	f.send(0x1111, oldWindow+5, 0xAA)
	if got := f.events(t); !slices.Equal(got, []string{fmt.Sprintf("%d", 0xAA)}) {
		t.Errorf("jump after the window: %v", got)
	}
}

// TestRxFNGapAfterRestart: soon after the count started again (0 to 24, then
// 0 again), two lost packets make the next ones jump to where the old count
// stopped: they were held as possible late copies and then dropped, or the
// call's end was held and the next caller refused.
func TestRxFNGapAfterRestart(t *testing.T) {
	for _, c := range []struct {
		fresh int      // the last new packet before the loss
		next  []uint16 // after 2 lost packets
		want  []string
	}{
		{18, []uint16{21, 22, 23}, marks(121, 123)},
		{20, []uint16{23, 24, 25}, marks(123, 125)},
		{20, []uint16{23, 24 | proto.LastFrame}, append(marks(123, 124), "e", "h", "200")},
		{21, []uint16{24 | proto.LastFrame}, []string{"124", "e", "h", "200"}},
	} {
		f := newFNRig()
		for i := 0; i <= 24; i++ {
			f.send(0x1111, uint16(i), byte(i))
		}
		for i := 0; i <= c.fresh; i++ {
			f.send(0x1111, uint16(i), byte(100+i))
		}
		f.events(t)
		f.now = f.now.Add(80 * time.Millisecond) // 2 lost
		ended := false
		for _, fn := range c.next {
			f.send(0x1111, fn, byte(100+fn&proto.FNMask))
			ended = fn&proto.LastFrame != 0
		}
		if ended {
			f.send(0x2222, 0, 200) // the next caller, 40 ms later
		}
		if got := f.events(t); !slices.Equal(got, c.want) {
			t.Errorf("after %d, 2 lost, %v: %v, want %v", c.fresh, c.next, got, c.want)
		}
	}
}

// TestRxFNCopyAndFreshSameFN: after a restart and lost packets, a late copy
// of an old packet and a fresh packet can have the same frame number. The
// fresh one plays and its last frame ends the call; the copy never plays,
// also when the fresh one is lost. A packet held for a jump forward that is
// a byte-for-byte copy of one played lately is the late copy (the review of
// 7900e49f: the copy played, or the fresh end was dropped as its duplicate).
func TestRxFNCopyAndFreshSameFN(t *testing.T) {
	type pkt struct {
		fn   uint16
		mark byte
	}
	const L uint16 = proto.LastFrame
	for _, c := range []struct {
		name  string
		first []pkt // in the slot of lost 3: the copy of old 5, or fresh 5 first
		next  []pkt // from the slot of 5, after lost 4
		want  []string
	}{
		{"copy, then 5 6 7", []pkt{{5, 5}}, []pkt{{5, 105}, {6, 106}, {7, 107}}, marks(105, 107)},
		{"copy, then 5-last", []pkt{{5, 5}}, []pkt{{5 | L, 105}}, []string{"105", "e", "h", "200"}},
		{"copy, 5 lost, then 6 7 8", []pkt{{5, 5}}, []pkt{{6, 106}, {7, 107}, {8, 108}}, marks(106, 108)},
		{"5 early, then its copy, 6 7", []pkt{{5, 105}, {5, 5}}, []pkt{{6, 106}, {7, 107}}, marks(105, 107)},
		{"copy, then 5-last sounding like 2", []pkt{{5, 5}}, []pkt{{5 | L, 102}}, []string{"102", "e", "h", "200"}},
		// The review of a5d110bd: only the last frame differs from the copy.
		{"copy, then 5-last same payload", []pkt{{5, 5}}, []pkt{{5 | L, 5}}, []string{"e", "h", "200"}},
	} {
		f := newFNRig()
		for i := 0; i <= 5; i++ {
			f.send(0x1111, uint16(i), byte(i))
		}
		for i := 0; i <= 2; i++ {
			f.send(0x1111, uint16(i), byte(100+i))
		}
		f.events(t)
		start := f.now
		for _, p := range c.first {
			f.send(0x1111, p.fn, p.mark)
		}
		f.now = start.Add(80 * time.Millisecond) // the slots of lost 3 and 4
		ended := false
		for _, p := range c.next {
			f.send(0x1111, p.fn, p.mark)
			ended = p.fn&L != 0
		}
		if ended {
			f.send(0x2222, 0, 200) // the next caller, 40 ms later
		}
		if got := f.events(t); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// TestRxFNSteadySoundAfterRestart: the same payload in packet after packet
// (a steady tone, silence) after a restart with lost packets plays, and the
// call does not end. Before, every packet held as a possible late copy (a
// jump forward after the restart) matched a payload played, under another
// frame number, so none played, the count stayed and the call timed out
// (the review of a5d110bd: 6 of 54 frames). The same sound under the same
// frame number before and after the restart costs those packets once.
func TestRxFNSteadySoundAfterRestart(t *testing.T) {
	same := func(k int, m string) []string { return slices.Repeat([]string{m}, k) }
	for _, c := range []struct {
		name    string
		old     [2]int // the old count's frame numbers
		oldMark int    // -1: each packet its own (its frame number)
		want    []string
	}{
		{"steady after restart", [2]int{16, 40}, -1, same(47, "50")},
		{"steady both sides", [2]int{0, 40}, 50, same(44, "50")}, // 5-7 dropped as copies
	} {
		f := newFNRig()
		for i := c.old[0]; i <= c.old[1]; i++ {
			m := byte(i)
			if c.oldMark >= 0 {
				m = byte(c.oldMark)
			}
			f.send(0x1111, uint16(i), m)
		}
		f.events(t)
		f.now = f.now.Add(240 * time.Millisecond)
		for i := 0; i <= 2; i++ {
			f.send(0x1111, uint16(i), 50)
		}
		f.now = f.now.Add(80 * time.Millisecond) // 3 and 4 lost
		for i := 5; i <= 48; i++ {               // 1.76 s: past the rx timeout
			f.send(0x1111, uint16(i), 50)
			f.n.housekeeping(context.Background(), f.now)
		}
		if got := f.events(t); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v (%d), want %d packets of the tone and no end", c.name, got, len(got), len(c.want))
		}
	}
}

// TestRxFNCopiesKeepNoCallOpen: late copies dropped after a restart do not
// keep the call open: another stream takes over 200 ms
// after the last packet played, and a call that plays nothing more ends at
// the rx timeout after it. (The review of e2ec0536: 3 copies confirmed as a
// run forward kept the call open, so the next caller lost 4 packets.)
func TestRxFNCopiesKeepNoCallOpen(t *testing.T) {
	for _, next := range []bool{true, false} {
		f := newFNRig()
		for i := 0; i <= 7; i++ {
			f.send(0x1111, uint16(i), byte(i))
		}
		for i := 0; i <= 2; i++ {
			f.send(0x1111, uint16(i), byte(100+i))
		}
		played := f.now.Add(-40 * time.Millisecond) // fresh 2
		f.events(t)
		f.now = played.Add(120 * time.Millisecond)
		for i := 5; i <= 7; i++ {
			f.send(0x1111, uint16(i), byte(i)) // old 5, 6, 7 at +120, +160, +200
		}
		if next {
			for i := 0; i <= 4; i++ { // from +240
				f.send(0x2222, uint16(i), byte(200+i))
			}
			want := append([]string{"e", "h"}, marks(200, 204)...)
			if got := f.events(t); !slices.Equal(got, want) {
				t.Errorf("next caller after 3 dropped copies: %v, want %v", got, want)
			}
			continue
		}
		f.n.housekeeping(context.Background(), played.Add(1520*time.Millisecond))
		if got := f.events(t); !slices.Equal(got, []string{"e"}) {
			t.Errorf("3 dropped copies, then the rx timeout after the last packet played: %v, want an end", got)
		}
	}
}

// TestRxFNCopiesDoNotMoveCount: late copies of the old count after a
// restart (3 in a row, ahead of the new count) are dropped and the new count
// goes on: its next packets play at once and its last frame ends the call.
// Before, the count moved up to the copies, so the new count's next packets
// were held as a possible restart, and its last frame alone was held as a
// lone old end: the call ran on to the rx timeout (the fuzz test, seeds
// 1692, 2168, 2196).
func TestRxFNCopiesDoNotMoveCount(t *testing.T) {
	for _, c := range []struct {
		name string
		next []uint16
		want []string
	}{
		{"then the last frame", []uint16{3 | proto.LastFrame}, []string{"103", "e"}},
		{"then 3, 4", []uint16{3, 4}, []string{"103", "104"}},
	} {
		f := newFNRig()
		for i := 0; i <= 40; i++ {
			f.send(0x1111, uint16(i), byte(i))
		}
		for i := 0; i <= 2; i++ {
			f.send(0x1111, uint16(i), byte(100+i))
		}
		f.events(t)
		for i := 38; i <= 40; i++ {
			f.send(0x1111, uint16(i), byte(i)) // late copies of old 38, 39, 40
		}
		for _, fn := range c.next {
			f.send(0x1111, fn, byte(100+fn&proto.FNMask))
		}
		if got := f.events(t); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// TestRxFNHeldCopyAtRestart: a copy of a packet played and a fresh packet
// at the same frame number behind the count, held as the count starting
// again: the fresh one plays, the copy does not (whichever came first).
func TestRxFNHeldCopyAtRestart(t *testing.T) {
	for _, copyFirst := range []bool{true, false} {
		f := newFNRig()
		for i := 0; i <= 4; i++ {
			f.send(0x1111, uint16(i), byte(i))
		}
		f.events(t)
		if copyFirst {
			f.send(0x1111, 0, 0)
		}
		f.send(0x1111, 0, 100)
		if !copyFirst {
			f.send(0x1111, 0, 0)
		}
		f.send(0x1111, 1, 101)
		f.send(0x1111, 2, 102)
		if got, want := f.events(t), marks(100, 102); !slices.Equal(got, want) {
			t.Errorf("copy first %v: %v, want %v", copyFirst, got, want)
		}
	}
}

// TestRxFNDoubleRestart: the count starting again at 0 twice in a row (two
// headers repeated close together) plays both packets at 0 and the rest. The
// second 0 was dropped as a copy of the first (the fuzz test, seeds 240,
// 151).
func TestRxFNDoubleRestart(t *testing.T) {
	for _, last := range []bool{false, true} {
		f := newFNRig()
		for i := 0; i <= 5; i++ {
			f.send(0x1111, uint16(i), byte(i))
		}
		f.events(t)
		f.send(0x1111, 0, 100)
		f.send(0x1111, 0, 110)
		f.send(0x1111, 1, 111)
		end := uint16(0)
		want := []string{"100", "110", "111", "112"}
		if last {
			end = proto.LastFrame
			want = append(want, "e")
		}
		f.send(0x1111, 2|end, 112)
		if got := f.events(t); !slices.Equal(got, want) {
			t.Errorf("last %v: %v, want %v", last, got, want)
		}
	}
}

// TestRxFNCopyAfterEnd: a copy of a packet played that arrives after its
// call ended (by its last frame, or the rx timeout) starts no call and plays
// nothing, and on its own stream ID ends no other caller after a pause, for
// the last keepEnded calls. Before, it started a call of its own and played
// again (the fuzz test, seeds 32, 15). A packet that is not such a copy
// still starts a call (stream IDs get reused), and so does a copy once the
// link is dropped (a new link, maybe to another reflector).
func TestRxFNCopyAfterEnd(t *testing.T) {
	for _, c := range []struct {
		name string
		run  func(f *fnRig)
		want []string
	}{
		{"after the last frame", func(f *fnRig) {
			f.now = f.now.Add(time.Second)
			f.send(0x1111, 2, 2)
		}, nil},
		{"after the rx timeout", func(f *fnRig) {
			f.now = f.now.Add(2 * time.Second)
			f.n.housekeeping(context.Background(), f.now)
			f.send(0x1111, 3, 3)
		}, nil},
		{"while another caller pauses", func(f *fnRig) {
			f.send(0x2222, 0, 200)
			f.now = f.now.Add(400 * time.Millisecond)
			f.send(0x1111, 1, 1)
			f.send(0x2222, 11, 211)
		}, []string{"h", "200", "211"}},
		{"not a copy", func(f *fnRig) {
			f.now = f.now.Add(time.Second)
			f.send(0x1111, 2, 50)
		}, []string{"h", "50"}},
		{"another caller, the same stream and sound", func(f *fnRig) {
			f.now = f.now.Add(time.Second)
			for i := 0; i <= 4; i++ {
				f.sendFrom("N2CALL", 0x1111, uint16(i), byte(i))
			}
		}, []string{"h", "0", "1", "2", "3", "4"}},
		{"just within endedAge", func(f *fnRig) {
			f.now = f.now.Add(endedAge - 40*time.Millisecond)
			f.send(0x1111, 2, 2)
		}, nil},
		{"past endedAge", func(f *fnRig) {
			f.now = f.now.Add(endedAge - 40*time.Millisecond + time.Millisecond)
			f.send(0x1111, 2, 2)
		}, []string{"h", "2"}},
		{"3 calls later", func(f *fnRig) {
			for sid := uint16(0x2222); sid <= 0x4444; sid += 0x1111 {
				f.now = f.now.Add(time.Second)
				f.send(sid, 0, 200)
				f.send(sid, 1|proto.LastFrame, 201)
			}
			f.events(t)
			f.now = f.now.Add(time.Second)
			f.send(0x1111, 2, 2)
		}, nil},
		{"after the link dropped", func(f *fnRig) {
			f.n.mu.Lock()
			f.n.dropLink()
			f.n.unlock()
			f.now = f.now.Add(time.Second)
			f.send(0x1111, 2, 2)
		}, []string{"h", "2"}},
	} {
		f := newFNRig()
		for i := 0; i <= 4; i++ {
			fn := uint16(i)
			if i == 4 && c.name != "after the rx timeout" {
				fn |= proto.LastFrame
			}
			f.send(0x1111, fn, byte(i))
		}
		f.events(t)
		c.run(f)
		got := f.events(t)
		if c.name == "after the rx timeout" {
			if len(got) == 0 || got[0] != "e" {
				t.Errorf("%s: %v, want the call ended", c.name, got)
				continue
			}
			got = got[1:]
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// TestRxFNOtherCallerSameStream: a call that reuses the stream ID of a call
// that ended, with the same sound at the same frame numbers (a steady tone,
// or silence), plays unless it is a late copy: the same caller, soon after.
func TestRxFNOtherCallerSameStream(t *testing.T) {
	all := []string{"h", "80", "80", "80", "80", "80", "80", "80", "80", "80", "80", "e"}
	for _, c := range []struct {
		name  string
		src   string
		sid   uint16
		mark  byte
		after time.Duration
		want  []string
	}{
		{"another caller, 10 minutes later", "N1CALL", 0x1234, 0x50, 10 * time.Minute, all},
		{"another caller, at once", "N1CALL", 0x1234, 0x50, 0, all},
		{"another stream ID", "N1CALL", 0x4321, 0x50, 10 * time.Minute, all},
		{"another sound", "N1CALL", 0x1234, 0x60, 10 * time.Minute, all},
		{"the same caller, 10 minutes later", "N0CALL", 0x1234, 0x50, 10 * time.Minute, all},
		{"the same caller at once: late copies", "N0CALL", 0x1234, 0x50, 0, nil},
	} {
		f := newFNRig()
		for i := 0; i < 10; i++ {
			fn := uint16(i)
			if i == 9 {
				fn |= proto.LastFrame
			}
			f.sendFrom("N0CALL", 0x1234, fn, 0x50)
		}
		if got := f.events(t); len(got) != 12 || got[11] != "e" {
			t.Fatalf("first call: %v", got)
		}
		f.now = f.now.Add(c.after)
		for i := 0; i < 10; i++ {
			fn := uint16(i)
			if i == 9 {
				fn |= proto.LastFrame
			}
			f.sendFrom(c.src, c.sid, fn, c.mark)
		}
		want := c.want
		if c.mark != 0x50 && want != nil {
			want = slices.Clone(want)
			for i := 1; i < len(want)-1; i++ {
				want[i] = fmt.Sprint(c.mark)
			}
		}
		if got := f.events(t); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", c.name, got, want)
		}
	}
}

// TestRxFNRejectedEndsCall: packets that are never played do not keep the
// call alive, and do not hold off another stream.
func TestRxFNRejectedEndsCall(t *testing.T) {
	f := newFNRig()
	for i := 0; i <= 40; i++ {
		f.send(0x1111, uint16(i), byte(i))
	}
	f.events(t)
	sent := 0
	for ; sent < 50 && len(f.s.ch) == 0; sent++ { // up to 2 s of the same late packet
		f.send(0x1111, 39, 0xEE)
		f.n.housekeeping(context.Background(), f.now)
	}
	if got := f.events(t); !slices.Equal(got, []string{"e"}) || sent > 40 {
		t.Fatalf("%v after %d late packets, want the call ended after the rx timeout", got, sent)
	}
	f = newFNRig()
	for i := 0; i <= 40; i++ {
		f.send(0x1111, uint16(i), byte(i))
	}
	f.events(t)
	for i := 0; i < 6; i++ { // 240 ms of late packets, then another caller
		f.send(0x1111, 39, 0xEE)
	}
	f.send(0x2222, 0, 50)
	if got := f.events(t); !slices.Equal(got, []string{"e", "h", "50"}) {
		t.Fatalf("%v, want the other stream to take over", got)
	}
}

// voiceMarks reads the voice frames until none comes for a while and gives
// the first byte of each, failing on a header or end.
func voiceMarks(t *testing.T, r *rig, want int) []byte {
	t.Helper()
	var got []byte
	dl := time.After(waitLong)
	for len(got) < want {
		select {
		case e := <-r.s.ch:
			switch e.kind {
			case "voice":
				got = append(got, e.f.Data[0])
			case "header", "end":
				t.Fatalf("unexpected %s after %x", e.kind, got)
			}
		case <-dl:
			t.Fatalf("got %d frames %x, want %d", len(got), got, want)
		}
	}
	select {
	case e := <-r.s.ch:
		if e.kind == "voice" {
			t.Fatalf("extra frame %x after %x", e.f.Data, got)
		}
	case <-time.After(50 * time.Millisecond):
	}
	return got
}

// TestRxFNRestartKeepsPlaying is the M17 dropout: urfd starts the frame
// number again at 0 when a header is repeated mid-stream. Every packet after
// that was dropped as late, so the rest of the transmission went silent.
func TestRxFNRestartKeepsPlaying(t *testing.T) {
	r := linked(t)
	var lw lockedWriter
	r.n.SetLogger(slog.New(slog.NewTextHandler(&lw, &slog.HandlerOptions{Level: slog.LevelDebug})))
	r.sendStream(rxPacket(0x5151, 0, 0x01, 0x02))
	r.s.wait(t, kind("header"), waitLong)
	r.s.wait(t, kind("voice"), waitLong)
	r.s.wait(t, kind("voice"), waitLong)
	for fn := uint16(1); fn <= 40; fn++ {
		r.sendStream(rxPacket(0x5151, fn, 0x03, 0x04))
		time.Sleep(time.Millisecond) // keep the UDP order
	}
	if got := voiceMarks(t, r, 80); got[0] != 0x03 {
		t.Fatalf("frames %x", got)
	}
	r.sendStream(rxPacket(0x5151, 0, 0x10, 0x11)) // restart
	time.Sleep(time.Millisecond)
	r.sendStream(rxPacket(0x5151, 1, 0x12, 0x13))
	time.Sleep(time.Millisecond)
	r.sendStream(rxPacket(0x5151, 2, 0x14, 0x15))
	time.Sleep(time.Millisecond)
	r.sendStream(rxPacket(0x5151, 2, 0x14, 0x15)) // duplicate after the restart
	if got := voiceMarks(t, r, 6); !bytes.Equal(got, []byte{0x10, 0x11, 0x12, 0x13, 0x14, 0x15}) {
		t.Fatalf("frames after the restart %x", got)
	}
	r.sendStream(rxPacket(0x5151, 3|proto.LastFrame, 0x16, 0x17))
	r.s.wait(t, kind("end"), waitLong)
	if l := lw.String(); !strings.Contains(l, "m17: frame number went back") || !strings.Contains(l, "fn=40 to=0") ||
		strings.Contains(l, "without its last frame") {
		t.Fatalf("log:\n%s", l)
	}
}

// TestRxTimeoutLogged: a call that ends without its last frame is logged.
func TestRxTimeoutLogged(t *testing.T) {
	r := linked(t)
	var lw lockedWriter
	r.n.SetLogger(slog.New(slog.NewTextHandler(&lw, nil)))
	r.sendStream(rxPacket(0x7171, 0, 1, 2))
	r.s.wait(t, kind("end"), waitLong)
	if l := lw.String(); !strings.Contains(l, "m17: call ended without its last frame") || !strings.Contains(l, "from=N1CALL") {
		t.Fatalf("log:\n%s", l)
	}
}

type lockedWriter struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (w *lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

func (w *lockedWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.String()
}

// TestRxFNWrap: the 15-bit counter wraps from 0x7FFF to 0 after about 22
// minutes of one stream (or sooner when a sender starts high); the packets
// after the wrap were dropped as late.
func TestRxFNWrap(t *testing.T) {
	r := linked(t)
	r.sendStream(rxPacket(0x6161, 0x7FFE, 0x01, 0x02))
	r.s.wait(t, kind("header"), waitLong)
	for i, fn := range []uint16{0x7FFF, 0, 1} {
		time.Sleep(time.Millisecond)
		r.sendStream(rxPacket(0x6161, fn, byte(0x10+2*i), byte(0x11+2*i)))
	}
	time.Sleep(time.Millisecond)
	r.sendStream(rxPacket(0x6161, 0x7FFF, 0x20, 0x21)) // late, across the wrap
	if got := voiceMarks(t, r, 8); !bytes.Equal(got, []byte{0x01, 0x02, 0x10, 0x11, 0x12, 0x13, 0x14, 0x15}) {
		t.Fatalf("frames %x", got)
	}
}
