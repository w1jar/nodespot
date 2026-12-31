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

// An RF group call to the linked reflector's number goes to it, named by the
// caller's callsign, with no DMR ID or talkgroup in it.
func TestReflectorTalkOnLinked(t *testing.T) {
	r, m := newReflector(t)
	for i := 0; i < 2; i++ {
		if err := rfCall(t, r, 12345, false); err != nil {
			t.Fatal(err)
		}
		if h := recv(t, m.hdrs, "header"); h.Src != "N0CALL" || h.SrcID != 0 || h.TG != 0 || h.Private {
			t.Fatalf("reflector header %+v", h)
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
	if err := r.SendHeader(network.CallHeader{SrcID: 99, TG: 12345}); err != nil {
		t.Fatal(err)
	}
	if h := recv(t, m.hdrs, "header"); h.Src != "" {
		t.Fatalf("unknown caller %+v", h)
	}
}

// A group call to a five-digit-or-shorter number links that reflector and
// talks on it; the same number again does not link again; any other number
// links another one, there is no talk-through talkgroup. A private call to
// TG 4000 unlinks and is consumed; a group call to it links reflector 4000.
func TestReflectorDialAndUnlink(t *testing.T) {
	r, m := newReflector(t)
	if err := rfCall(t, r, 54321, false); err != nil {
		t.Fatal(err)
	}
	if m.ref() != "54321" {
		t.Fatalf("dial linked %q", m.ref())
	}
	recv(t, m.hdrs, "dial header")
	recv(t, m.voice, "dial voice")
	recv(t, m.ends, "dial end")
	// Short numbers too: TG 10 is reflector 10, and so is TG 91 reflector 91.
	if err := rfCall(t, r, 10, false); err != nil {
		t.Fatal(err)
	}
	if m.ref() != "10" {
		t.Fatalf("dial linked %q", m.ref())
	}
	recv(t, m.hdrs, "header")
	// The linked reflector's number again: no relink.
	m.fail = true
	if err := rfCall(t, r, 10, false); err != nil {
		t.Fatalf("same reflector: %v", err)
	}
	recv(t, m.hdrs, "header")
	// Nor when it is linked with a DG-ID, which the radio cannot dial.
	m.fail = false
	_ = m.set("10#22")
	if err := rfCall(t, r, 10, false); err != nil || m.ref() != "10#22" {
		t.Fatalf("same reflector with a DG-ID: %v, now %q", err, m.ref())
	}
	recv(t, m.hdrs, "header")
	_ = m.set("10")
	m.fail = true
	// A reflector that cannot be linked: the call is refused and nothing goes out.
	if err := rfCall(t, r, 99999, false); err == nil {
		t.Fatal("link failure not reported")
	}
	none(t, m.hdrs, "header of a refused call")
	m.fail = false
	// A number that is no reflector number (more than five digits): refused.
	if err := rfCall(t, r, 712345, false); err == nil || errors.Is(err, mode.ErrCallConsumed) || m.ref() != "10" {
		t.Fatalf("TG 712345: %v, linked %q", err, m.ref())
	}
	none(t, m.hdrs, "header of a refused call")

	// A group call to TG 4000 links reflector 4000.
	if err := rfCall(t, r, 4000, false); err != nil || m.ref() != "4000" {
		t.Fatalf("group call to 4000: %v, linked %q", err, m.ref())
	}
	recv(t, m.hdrs, "header")
	// A private call to TG 4000 unlinks and is consumed.
	if err := r.SendHeader(network.CallHeader{SrcID: 1234567, TG: 4000, Private: true}); !errors.Is(err, mode.ErrCallConsumed) {
		t.Fatalf("unlink: %v", err)
	}
	if m.ref() != "" {
		t.Fatalf("still linked to %q", m.ref())
	}
	none(t, m.hdrs, "header of the unlink call")
	// Unlinked again: quiet, still consumed.
	if err := r.SendHeader(network.CallHeader{SrcID: 1234567, TG: 4000, Private: true}); !errors.Is(err, mode.ErrCallConsumed) {
		t.Fatalf("second unlink: %v", err)
	}
	// With no reflector a group call links the one it dials.
	if err := rfCall(t, r, 91, false); err != nil || m.ref() != "91" {
		t.Fatalf("unlinked call: %v, linked %q", err, m.ref())
	}
	recv(t, m.hdrs, "header")
}

// Private calls (but the unlink) and the echo test are not routed to the reflector.
func TestReflectorPrivateAndEchoNotRouted(t *testing.T) {
	r, m := newReflector(t)
	for _, c := range []struct {
		tg      uint32
		private bool
	}{{9990, true}, {9990, false}, {5000, true}} {
		if err := rfCall(t, r, c.tg, c.private); !errors.Is(err, mode.ErrCallConsumed) || errors.Is(err, mode.ErrNothingLinked) {
			t.Fatalf("TG %d private %v: %v", c.tg, c.private, err)
		}
	}
	none(t, m.hdrs, "reflector header")
	if m.ref() != "12345" {
		t.Fatalf("a private or echo call changed the link: %q", m.ref())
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
// slot, on the talkgroup of the linked reflector's number, from the caller's
// DMR ID, whoever linked it.
func TestReflectorToRadio(t *testing.T) {
	r, m := newReflector(t) // linked "12345" (from the web app: the radio dialed nothing)
	m.call(5, "N1CALL", network.CodecAMBE, ambe(3), 3)
	h := recv(t, r.RecvFrames(), "header")
	if h.Kind != mode.FrameHeader || h.Call != 5 || h.Header.SrcID != 2345678 || h.Header.TG != 12345 ||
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

	// Keying another number links it, and the calls come back on it; an
	// unknown caller is the station.
	if err := rfCall(t, r, 54321, false); err != nil {
		t.Fatal(err)
	}
	m.call(6, "N9CALL", network.CodecAMBE, ambe(4), 1)
	if h := recv(t, r.RecvFrames(), "header"); h.Header.TG != 54321 || h.Header.SrcID != 7654321 {
		t.Fatalf("header %+v", h)
	}
	recv(t, r.RecvFrames(), "voice")
	recv(t, r.RecvFrames(), "end")

	// A reflector linked elsewhere since is the one heard on, with its own number.
	m.set("00077")
	m.call(7, "N1CALL", network.CodecAMBE, ambe(5), 1)
	if h := recv(t, r.RecvFrames(), "header"); h.Header.TG != 77 {
		t.Fatalf("header %+v", h)
	}
	recv(t, r.RecvFrames(), "voice")
	recv(t, r.RecvFrames(), "end")

	// A reflector with no number of its own: the fallback talkgroup.
	m.set("lab")
	m.call(8, "N1CALL", network.CodecAMBE, ambe(6), 1)
	if h := recv(t, r.RecvFrames(), "header"); h.Header.TG != mode.FallbackTG {
		t.Fatalf("header %+v", h)
	}
	// An answer on it talks on that reflector.
	if err := rfCall(t, r, mode.FallbackTG, false); err != nil || r.Linked() != "lab" {
		t.Fatalf("answer: %v, linked %q", err, r.Linked())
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

func TestDialed(t *testing.T) {
	for tg, want := range map[uint32]string{12345: "12345", 10: "10", 91: "91", 99999: "99999", 0: "", 100000: "", 712345: ""} {
		if got := Dialed("ysf", tg); got != want {
			t.Errorf("Dialed(%d) = %q, want %q", tg, got, want)
		}
	}
	if Dialed("bm", 91) != "" {
		t.Error("a network has no reflector numbers")
	}
	if DefaultUnlinkTG != mode.DefaultUnlinkTG || EchoTG != mode.EchoTG {
		t.Error("constants differ")
	}
}

// A non-default unlink talkgroup replaces 4000: a private call to the old
// number no longer unlinks, and a group call to either links that number.
func TestReflectorCustomUnlink(t *testing.T) {
	var logs strings.Builder
	m := &reflFake{fakeMode: newFakeMode("ysf")}
	r := NewReflector(ReflectorConfig{Mode: m, Slot: 2, Link: m.set, Unlink: func() error { return m.set("") },
		UnlinkTG: 5000, StationID: 7654321,
		Logger: slog.New(slog.NewTextHandler(&logs, nil))})
	r.SetFrames(true)
	t.Cleanup(func() { r.SetFrames(false) })
	if err := rfCall(t, r, 12345, false); err != nil || m.ref() != "12345" {
		t.Fatalf("dial: %v, linked %q", err, m.ref())
	}
	if err := r.SendHeader(network.CallHeader{SrcID: 1234567, TG: 4000, Private: true}); !errors.Is(err, mode.ErrCallConsumed) || m.ref() != "12345" {
		t.Fatalf("private 4000: %v, linked %q", err, m.ref())
	}
	if err := r.SendHeader(network.CallHeader{SrcID: 1234567, TG: 5000, Private: true}); !errors.Is(err, mode.ErrCallConsumed) || m.ref() != "" {
		t.Fatalf("private 5000: %v, linked %q", err, m.ref())
	}
	if err := rfCall(t, r, 5000, false); err != nil || m.ref() != "5000" {
		t.Fatalf("group 5000: %v, linked %q", err, m.ref())
	}
	// A refused number says why in the log.
	if err := rfCall(t, r, 712345, false); err == nil {
		t.Fatal("TG 712345 accepted")
	}
	if s := logs.String(); !strings.Contains(s, "not a YSF reflector number") {
		t.Errorf("log: %s", s)
	}
}

// In both reflector modes the first call after a link (made from the web app
// or from the radio) reaches the radio on the linked number as the talkgroup.
func TestReflectorReceiveTGPerMode(t *testing.T) {
	for _, c := range []struct {
		name, web, radio string
		webTG, radioTG   uint32
	}{
		{mode.YSF, "00123", "54321", 123, 54321},
		{mode.NXDN, "20001", "31", 20001, 31},
	} {
		m := &reflFake{fakeMode: newFakeMode(c.name), linked: c.web}
		r := NewReflector(ReflectorConfig{Mode: m, Slot: 2, Link: m.set, Unlink: func() error { return m.set("") },
			CallOf: func(uint32) string { return "" }, IDOf: func(string) uint32 { return 2345678 }, StationID: 7654321})
		r.SetFrames(true)
		m.call(1, "N1CALL", network.CodecAMBE, ambe(1), 1) // first call after a web link
		if h := recv(t, r.RecvFrames(), "header"); h.Header.TG != c.webTG || h.Header.Private {
			t.Errorf("%s web-linked: header %+v, want TG %d", c.name, h.Header, c.webTG)
		}
		recv(t, r.RecvFrames(), "voice")
		recv(t, r.RecvFrames(), "end")
		if err := rfCall(t, r, c.radioTG, false); err != nil { // linked from the radio
			t.Fatal(err)
		}
		m.call(2, "N1CALL", network.CodecAMBE, ambe(1), 1)
		if h := recv(t, r.RecvFrames(), "header"); h.Header.TG != c.radioTG {
			t.Errorf("%s radio-linked: header %+v, want TG %d", c.name, h.Header, c.radioTG)
		}
		r.SetFrames(false)
	}
}

// A group call to the talk-through talkgroup goes to the reflector linked now
// (from the web app or the radio) and never relinks; with nothing linked it
// is not passed on; a custom talkgroup moves it, and 0 turns it off.
func TestReflectorTalkThrough(t *testing.T) {
	r, m := newReflector(t) // linked "12345", as from the web app
	r.c.TalkTG = 7
	m.fail = true // a relink would fail loudly
	if err := rfCall(t, r, 7, false); err != nil {
		t.Fatalf("talk-through: %v", err)
	}
	recv(t, m.hdrs, "header")
	recv(t, m.voice, "voice")
	recv(t, m.ends, "end")
	if m.ref() != "12345" {
		t.Fatalf("relinked to %q", m.ref())
	}
	m.fail = false
	// Linked by dialing, then talk-through keeps it.
	if err := rfCall(t, r, 54321, false); err != nil {
		t.Fatal(err)
	}
	recv(t, m.hdrs, "header")
	recv(t, m.voice, "voice")
	recv(t, m.ends, "end")
	if err := rfCall(t, r, 7, false); err != nil || m.ref() != "54321" {
		t.Fatalf("after dial: %v linked %q", err, m.ref())
	}
	recv(t, m.hdrs, "header")
	// Nothing linked: consumed, and nothing is linked.
	if err := m.set(""); err != nil {
		t.Fatal(err)
	}
	if err := r.SendHeader(network.CallHeader{SrcID: 1234567, TG: 7}); !errors.Is(err, mode.ErrCallConsumed) || !errors.Is(err, mode.ErrNothingLinked) || m.ref() != "" {
		t.Fatalf("unlinked: %v linked %q", err, m.ref())
	}
	none(t, m.hdrs, "header of a call with nothing linked")
	// Custom: 8 talks, 7 dials reflector 7.
	r.c.TalkTG = 8
	m.set("12345")
	if err := rfCall(t, r, 8, false); err != nil || m.ref() != "12345" {
		t.Fatalf("custom: %v linked %q", err, m.ref())
	}
	recv(t, m.hdrs, "header")
	if err := rfCall(t, r, 7, false); err != nil || m.ref() != "7" {
		t.Fatalf("7 as a number: %v linked %q", err, m.ref())
	}
	recv(t, m.hdrs, "header")
	// Off: 8 is just reflector 8.
	r.c.TalkTG = 0
	if err := rfCall(t, r, 8, false); err != nil || m.ref() != "8" {
		t.Fatalf("off: %v linked %q", err, m.ref())
	}
}
