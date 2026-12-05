package rf

import (
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// reflFake is a YSF or NXDN mode: a fakeMode with a link.
type reflFake struct {
	*fakeMode
	mu     sync.Mutex
	linked string
	fail   bool
}

func (m *reflFake) Status() mode.Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.linked == "" {
		return mode.Status{Mode: m.name}
	}
	return mode.Status{Mode: m.name, Target: &mode.Target{ID: m.linked}}
}

func (m *reflFake) set(ref string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail {
		return errors.New("not in the list")
	}
	m.linked = ref
	return nil
}
func (m *reflFake) ref() string { m.mu.Lock(); defer m.mu.Unlock(); return m.linked }

func newReflector(t *testing.T) (*Reflector, *reflFake) {
	t.Helper()
	m := &reflFake{fakeMode: newFakeMode("ysf"), linked: "12345"}
	r := NewReflector(ReflectorConfig{Mode: m, Slot: 2, Link: m.set, Unlink: func() error { return m.set("") },
		CallOf: func(id uint32) string {
			if id == 1234567 {
				return "N0CALL"
			}
			return ""
		},
		IDOf: func(c string) uint32 {
			if c == "N1CALL" {
				return 2345678
			}
			return 0
		},
		StationID: 7654321})
	r.SetFrames(true)
	t.Cleanup(func() { r.SetFrames(false) })
	return r, m
}

func rfCall(t *testing.T, r *Reflector, tg uint32, private bool) error {
	t.Helper()
	err := r.SendHeader(network.CallHeader{SrcID: 1234567, Src: "1234567", TG: tg, Private: private, Slot: 2})
	if err == nil {
		_ = r.SendFrame(network.VoiceFrame{Data: ambe(1)})
		_ = r.EndFrames()
	}
	return err
}

// An RF group call on any talkgroup goes to the linked reflector, named by
// the caller's callsign, with no DMR ID or talkgroup in it.
func TestReflectorAnyTalkgroup(t *testing.T) {
	r, m := newReflector(t)
	for _, tg := range []uint32{91, 7, 3100, 9} {
		if err := rfCall(t, r, tg, false); err != nil {
			t.Fatalf("TG %d: %v", tg, err)
		}
		if h := recv(t, m.hdrs, "header"); h.Src != "N0CALL" || h.SrcID != 0 || h.TG != 0 || h.Private {
			t.Fatalf("TG %d: reflector header %+v", tg, h)
		}
		if f := recv(t, m.voice, "voice"); string(f.Data) != string(ambe(1)) {
			t.Fatalf("frame changed: % x", f.Data)
		}
		recv(t, m.ends, "end")
	}
	if m.ref() != "12345" {
		t.Fatalf("link changed to %q", m.ref())
	}
	// A caller the list does not know: no callsign, the node's own is used.
	if err := r.SendHeader(network.CallHeader{SrcID: 99, TG: 91}); err != nil {
		t.Fatal(err)
	}
	if h := recv(t, m.hdrs, "header"); h.Src != "" {
		t.Fatalf("unknown caller %+v", h)
	}
}

// Prefix 7 and a five-digit number links that reflector and talks on it; the
// same number again does not link again; TG 4000 unlinks and is consumed.
func TestReflectorDialAndUnlink(t *testing.T) {
	r, m := newReflector(t)
	if err := rfCall(t, r, 754321, false); err != nil {
		t.Fatal(err)
	}
	if m.ref() != "54321" {
		t.Fatalf("dial linked %q", m.ref())
	}
	recv(t, m.hdrs, "dial header")
	recv(t, m.voice, "dial voice")
	recv(t, m.ends, "dial end")
	// Leading zeros: 700010 is reflector 10.
	if err := rfCall(t, r, 700010, false); err != nil {
		t.Fatal(err)
	}
	if m.ref() != "10" {
		t.Fatalf("dial linked %q", m.ref())
	}
	recv(t, m.hdrs, "header")
	// The linked reflector's number again: no relink.
	m.fail = true
	if err := rfCall(t, r, 700010, false); err != nil {
		t.Fatalf("same reflector: %v", err)
	}
	recv(t, m.hdrs, "header")
	// A reflector that cannot be linked: the call is refused and nothing goes out.
	if err := rfCall(t, r, 799999, false); err == nil {
		t.Fatal("link failure not reported")
	}
	none(t, m.hdrs, "header of a refused call")
	m.fail = false

	// TG 4000 unlinks and is consumed.
	if err := r.SendHeader(network.CallHeader{SrcID: 1234567, TG: 4000}); !errors.Is(err, mode.ErrCallConsumed) {
		t.Fatalf("unlink: %v", err)
	}
	if m.ref() != "" {
		t.Fatalf("still linked to %q", m.ref())
	}
	none(t, m.hdrs, "header of the unlink call")
	// Unlinked again: quiet, still consumed.
	if err := r.SendHeader(network.CallHeader{SrcID: 1234567, TG: 4000}); !errors.Is(err, mode.ErrCallConsumed) {
		t.Fatalf("second unlink: %v", err)
	}
	// With no reflector a plain talkgroup has nowhere to go.
	if err := rfCall(t, r, 91, false); !errors.Is(err, ErrNoReflector) {
		t.Fatalf("unlinked call: %v", err)
	}
	none(t, m.hdrs, "header with no reflector")
	// Dialing links one again.
	if err := rfCall(t, r, 712345, false); err != nil {
		t.Fatal(err)
	}
	if m.ref() != "12345" {
		t.Fatalf("relinked %q", m.ref())
	}
}

// Private calls and the echo test are not routed to the reflector.
func TestReflectorPrivateAndEchoNotRouted(t *testing.T) {
	r, m := newReflector(t)
	for _, c := range []struct {
		tg      uint32
		private bool
	}{{9990, true}, {9990, false}, {5000, true}, {4000, true}} {
		if err := rfCall(t, r, c.tg, c.private); !errors.Is(err, mode.ErrCallConsumed) {
			t.Fatalf("TG %d private %v: %v", c.tg, c.private, err)
		}
	}
	none(t, m.hdrs, "reflector header")
	if m.ref() != "12345" {
		t.Fatalf("a private call to 4000 unlinked: %q", m.ref())
	}
}

func (m *reflFake) call(id uint64, src string, codec network.Codec, data []byte, n int) {
	m.recv <- mode.FrameEvent{Kind: mode.FrameHeader, Call: id, Header: network.CallHeader{Call: id, Src: src}}
	for i := 0; i < n; i++ {
		m.recv <- mode.FrameEvent{Kind: mode.FrameVoice, Call: id,
			Frame: network.VoiceFrame{Call: id, Seq: uint32(i), Codec: codec, Data: data}}
	}
	m.end(id)
}

// A reflector call reaches the radio as a DMR group call on the mode's
// slot, on the talkgroup the radio last keyed, from the caller's DMR ID.
func TestReflectorToRadio(t *testing.T) {
	r, m := newReflector(t)
	m.call(5, "N1CALL", network.CodecAMBE, ambe(3), 3)
	h := recv(t, r.RecvFrames(), "header")
	if h.Kind != mode.FrameHeader || h.Call != 5 || h.Header.SrcID != 2345678 || h.Header.TG != DefaultListenTG ||
		h.Header.Slot != 2 || h.Header.Private || h.Header.Src != "N1CALL" {
		t.Fatalf("header %+v", h)
	}
	for i := 0; i < 3; i++ {
		if v := recv(t, r.RecvFrames(), "voice"); v.Kind != mode.FrameVoice || string(v.Frame.Data) != string(ambe(3)) {
			t.Fatalf("voice %+v", v)
		}
	}
	if e := recv(t, r.RecvFrames(), "end"); e.Kind != mode.FrameEnd || e.Call != 5 {
		t.Fatalf("end %+v", e)
	}

	// After the radio keyed TG 3100, the reflector's calls come back on it;
	// an unknown caller is the station.
	if err := rfCall(t, r, 3100, false); err != nil {
		t.Fatal(err)
	}
	m.call(6, "N9CALL", network.CodecAMBE, ambe(4), 1)
	if h := recv(t, r.RecvFrames(), "header"); h.Header.TG != 3100 || h.Header.SrcID != 7654321 {
		t.Fatalf("header %+v", h)
	}
	recv(t, r.RecvFrames(), "voice")
	recv(t, r.RecvFrames(), "end")

	// A dialed reflector's talkgroup is the one to listen on; unlinking resets it.
	if err := rfCall(t, r, 754321, false); err != nil {
		t.Fatal(err)
	}
	m.call(7, "N1CALL", network.CodecAMBE, ambe(5), 1)
	if h := recv(t, r.RecvFrames(), "header"); h.Header.TG != 754321 {
		t.Fatalf("header %+v", h)
	}
	recv(t, r.RecvFrames(), "voice")
	recv(t, r.RecvFrames(), "end")
	_ = r.SendHeader(network.CallHeader{TG: 4000})
	m.set("12345")
	m.call(8, "N1CALL", network.CodecAMBE, ambe(6), 1)
	if h := recv(t, r.RecvFrames(), "header"); h.Header.TG != DefaultListenTG {
		t.Fatalf("header after unlink %+v", h)
	}
}

// With ZeroFallback an unknown reflector caller carries source ID 0, and a
// known one keeps their ID.
func TestReflectorZeroFallback(t *testing.T) {
	r, m := newReflector(t)
	r.c.ZeroFallback = true
	m.call(5, "N9CALL", network.CodecAMBE, ambe(3), 1)
	if h := recv(t, r.RecvFrames(), "header"); h.Header.SrcID != 0 {
		t.Fatalf("header %+v", h)
	}
	recv(t, r.RecvFrames(), "voice")
	recv(t, r.RecvFrames(), "end")
	m.call(6, "N1CALL", network.CodecAMBE, ambe(3), 1)
	if h := recv(t, r.RecvFrames(), "header"); h.Header.SrcID != 2345678 {
		t.Fatalf("header %+v", h)
	}
}

// A frame that is not AMBE+2 (YSF Voice FR is IMBE) is skipped; a call of
// only such frames never reaches the radio, and in a mixed call the AMBE+2
// frames still pass.
func TestReflectorSkipsNonAMBE(t *testing.T) {
	r, m := newReflector(t)
	imbe := make([]byte, 11)
	m.call(1, "N1CALL", network.CodecIMBE, imbe, 4)
	// A later call proves the first produced nothing: the next event is its header.
	m.call(2, "N1CALL", network.CodecAMBE, ambe(1), 1)
	h := recv(t, r.RecvFrames(), "header")
	if h.Call != 2 {
		t.Fatalf("event of call %d first: %+v", h.Call, h)
	}
	recv(t, r.RecvFrames(), "voice")
	recv(t, r.RecvFrames(), "end")

	m.recv <- mode.FrameEvent{Kind: mode.FrameHeader, Call: 3, Header: network.CallHeader{Call: 3, Src: "N1CALL"}}
	m.recv <- mode.FrameEvent{Kind: mode.FrameVoice, Call: 3, Frame: network.VoiceFrame{Call: 3, Codec: network.CodecIMBE, Data: imbe}}
	m.recv <- mode.FrameEvent{Kind: mode.FrameVoice, Call: 3, Frame: network.VoiceFrame{Call: 3, Codec: network.CodecAMBE, Data: ambe(2)}}
	m.recv <- mode.FrameEvent{Kind: mode.FrameVoice, Call: 3, Frame: network.VoiceFrame{Call: 3, Codec: network.CodecAMBE, Data: []byte{1, 2}}}
	m.end(3)
	if h := recv(t, r.RecvFrames(), "header"); h.Call != 3 {
		t.Fatalf("header %+v", h)
	}
	if v := recv(t, r.RecvFrames(), "voice"); string(v.Frame.Data) != string(ambe(2)) {
		t.Fatalf("voice % x", v.Frame.Data)
	}
	recv(t, r.RecvFrames(), "end")
	none(t, r.RecvFrames(), "extra event")
}

func TestDial(t *testing.T) {
	if tg, ok := Dial(7, "12345"); !ok || tg != 712345 {
		t.Errorf("Dial %d %v", tg, ok)
	}
	if tg, ok := Dial(7, "10"); !ok || tg != 700010 {
		t.Errorf("Dial %d %v", tg, ok)
	}
	for _, bad := range []string{"", "0", "123456", "x"} {
		if _, ok := Dial(7, bad); ok {
			t.Errorf("Dial accepted %q", bad)
		}
	}
	if Dialed(7, 712345) != "12345" || Dialed(7, 700010) != "10" || Dialed(7, 700000) != "" || Dialed(7, 91) != "" || Dialed(7, 812345) != "" {
		t.Error("Dialed")
	}
}

// A non-default dial prefix and unlink talkgroup replace 7 and 4000: the old
// numbers no longer link or unlink, and the hint names the configured prefix.
func TestReflectorCustomNumbers(t *testing.T) {
	var logs strings.Builder
	m := &reflFake{fakeMode: newFakeMode("ysf")}
	r := NewReflector(ReflectorConfig{Mode: m, Slot: 2, Link: m.set, Unlink: func() error { return m.set("") },
		DialPrefix: 9, UnlinkTG: 5000, StationID: 7654321,
		Logger: slog.New(slog.NewTextHandler(&logs, nil))})
	r.SetFrames(true)
	t.Cleanup(func() { r.SetFrames(false) })
	// With nothing linked the hint says to dial 9.
	if err := rfCall(t, r, 91, false); !errors.Is(err, ErrNoReflector) {
		t.Fatalf("unlinked call: %v", err)
	}
	if s := logs.String(); !strings.Contains(s, "dial 9 and its number") {
		t.Errorf("hint does not name the prefix: %s", s)
	}
	// 7 is no longer a dial prefix; 9 is.
	if err := rfCall(t, r, 712345, false); !errors.Is(err, ErrNoReflector) || m.ref() != "" {
		t.Fatalf("old prefix linked %q: %v", m.ref(), err)
	}
	if err := rfCall(t, r, 912345, false); err != nil {
		t.Fatal(err)
	}
	if m.ref() != "12345" {
		t.Fatalf("dial linked %q", m.ref())
	}
	// 4000 is an ordinary talkgroup now; 5000 unlinks.
	if err := rfCall(t, r, 4000, false); err != nil || m.ref() != "12345" {
		t.Fatalf("TG 4000: %v, linked %q", err, m.ref())
	}
	if err := r.SendHeader(network.CallHeader{SrcID: 1234567, TG: 5000}); !errors.Is(err, mode.ErrCallConsumed) {
		t.Fatalf("unlink: %v", err)
	}
	if m.ref() != "" {
		t.Fatalf("still linked to %q", m.ref())
	}
}
