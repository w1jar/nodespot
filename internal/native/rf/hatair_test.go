package rf

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
)

func nameID(id uint32) string {
	if id == 1234567 {
		return "N1CALL"
	}
	return ""
}

var (
	ysfAir  = HatAir{Name: "YSF", Calls: true, Src: "N0CALL", NameID: nameID}
	nxdnAir = HatAir{Name: "NXDN", OwnIDs: true, MaxTG: 65535, GroupUnlink: true, NameID: nameID}
	p25Air  = HatAir{Name: "P25", Codec: network.CodecIMBE, MaxTG: 65535, GroupUnlink: true, NameID: nameID}
)

func TestAirSrc(t *testing.T) {
	for _, c := range []struct {
		src  string
		id   uint32
		want string
	}{{"N2CALL", 5, "N2CALL"}, {"", 1234567, "N1CALL"}, {"1234567", 1234567, "N1CALL"}, {"", 99, "99"}, {"", 0, "N0CALL"}} {
		if got := ysfAir.airSrc(c.src, c.id); got != c.want {
			t.Errorf("airSrc(%q, %d) = %q, want %q", c.src, c.id, got, c.want)
		}
	}
	if got := (HatAir{}).airSrc("", 1234567); got != "" {
		t.Errorf("a DMR radio's source changed to %q", got)
	}
}

func TestFitTG(t *testing.T) {
	for _, c := range []struct{ tg, talk, want uint32 }{{65535, 7, 65535}, {310000, 7, 7}, {310000, 0, mode.FallbackTG}, {310000, 70000, mode.FallbackTG}} {
		if got := nxdnAir.fitTG(c.tg, c.talk); got != c.want {
			t.Errorf("fitTG(%d, %d) = %d, want %d", c.tg, c.talk, got, c.want)
		}
	}
	if (HatAir{}).fitTG(310000, 7) != 310000 {
		t.Error("a DMR radio's talkgroup changed")
	}
}

// bridgeOn is a Bridge of mode name for radio air.
func bridgeOn(t *testing.T, name string, air HatAir) (*Bridge, *modetest.Fake) {
	t.Helper()
	m := modetest.New(name)
	b := NewBridge(BridgeConfig{Mode: m, Air: air, AMBE: &fakeAMBE{}, Slot: 2, Pace: time.Millisecond, TalkTG: 7,
		Target: func(n uint32) (mode.Target, error) { return mode.DialTarget(name, n) },
		Link:   func(tg mode.Target) error { return m.Connect(context.Background(), tg) },
		Unlink: func() error { return m.Disconnect(context.Background()) }, StationID: 111})
	b.SetFrames(true)
	t.Cleanup(func() { b.SetFrames(false) })
	return b, m
}

func nextEvent(t *testing.T, ch <-chan mode.FrameEvent) mode.FrameEvent {
	t.Helper()
	select {
	case ev := <-ch:
		return ev
	case <-time.After(2 * time.Second):
		t.Fatal("no event")
	}
	return mode.FrameEvent{}
}

// A YSF radio sends no talkgroup: it talks on what is linked, and with
// nothing linked the call goes nowhere.
func TestBridgeYSFTalksOnLinked(t *testing.T) {
	b, m := bridgeOn(t, mode.AllStar, ysfAir)
	h := network.CallHeader{Src: "N1CALL"}
	if err := b.SendHeader(h); !errors.Is(err, mode.ErrCallConsumed) {
		t.Fatalf("nothing linked: %v", err)
	}
	if err := m.Connect(context.Background(), mode.Target{ID: "2000"}); err != nil {
		t.Fatal(err)
	}
	if err := b.SendHeader(h); err != nil {
		t.Fatal(err)
	}
	if got := m.Connects(); len(got) != 1 {
		t.Fatalf("connects %v", got)
	}
}

// What each radio is sent for a call from the mode.
func TestBridgeHeaderPerRadio(t *testing.T) {
	for _, c := range []struct {
		what   string
		air    HatAir
		mode   string
		target string
		talker mode.Talker
		src    string
		id, tg uint32
	}{
		{"YSF names the ID", ysfAir, mode.P25, "10100", mode.Talker{ID: 1234567}, "N1CALL", 1234567, 10100},
		{"NXDN never gets a DMR ID", nxdnAir, mode.P25, "10100", mode.Talker{ID: 1234567}, "", 111, 10100},
		{"NXDN talkgroup too large", nxdnAir, mode.EchoLink, "123456", mode.Talker{Callsign: "N2CALL"}, "N2CALL", 111, 7},
		{"P25 gets the DMR ID and the call's talkgroup", p25Air, mode.TGIF, "91", mode.Talker{ID: 1234567, Target: "93"}, "", 1234567, 93},
		{"P25, the linked talkgroup", p25Air, mode.TGIF, "91", mode.Talker{ID: 1234567}, "", 1234567, 91},
		{"P25, a Beacon room", p25Air, mode.Beacon, "1234", mode.Talker{ID: 1234567, Target: "9"}, "", 1234567, 1234},
	} {
		b, m := bridgeOn(t, c.mode, c.air)
		if err := m.Connect(context.Background(), mode.Target{ID: c.target}); err != nil {
			t.Fatal(err)
		}
		m.KeyTalker(c.talker)
		m.Deliver(audio.Frame{})
		ev := nextEvent(t, b.RecvFrames())
		if h := ev.Header; ev.Kind != mode.FrameHeader || h.Src != c.src || h.SrcID != c.id || h.TG != c.tg {
			t.Errorf("%s: %+v", c.what, h)
		}
		m.Unkey()
	}
}

// On a P25 hat the built-in IMBE coder carries the audio both ways, and the
// AMBE vocoder is not asked.
func TestBridgeIMBE(t *testing.T) {
	b, m := bridgeOn(t, mode.AllStar, p25Air)
	voc := b.c.AMBE.(*fakeAMBE)
	if c, _ := b.FrameCodec(); c != network.CodecIMBE {
		t.Fatalf("codec %v", c)
	}
	if err := b.SendHeader(network.CallHeader{SrcID: 1234567, TG: 2000}); err != nil {
		t.Fatal(err)
	}
	_ = b.SendFrame(network.VoiceFrame{Data: make([]byte, 7)}) // not IMBE: dropped, so 5 frames are sent below
	var tone audio.Frame
	for i := range tone {
		tone[i] = int16(8000 * (i % 20) / 20)
	}
	m.KeyTalker(mode.Talker{Callsign: "N1CALL"})
	for range 5 {
		m.Deliver(tone)
	}
	var voice [][]byte
	for len(voice) < 5 {
		if ev := nextEvent(t, b.RecvFrames()); ev.Kind == mode.FrameVoice {
			if ev.Frame.Codec != network.CodecIMBE || len(ev.Frame.Data) != 11 {
				t.Fatalf("frame %+v", ev.Frame)
			}
			voice = append(voice, ev.Frame.Data)
		}
	}
	m.Unkey()
	for _, d := range voice {
		if err := b.SendFrame(network.VoiceFrame{Codec: network.CodecIMBE, Data: d}); err != nil {
			t.Fatal(err)
		}
	}
	_ = b.EndFrames()
	waitFor(t, "audio", func() bool { _, _, _, ends := m.Counts(); return len(m.Sent()) == 5 && ends >= 1 })
	loud := false
	for _, f := range m.Sent() {
		for _, s := range f {
			loud = loud || s > 1000
		}
	}
	if !loud {
		t.Error("the decoded audio is silent")
	}
	if voc.enc+voc.dec != 0 {
		t.Errorf("the AMBE vocoder was asked %d times", voc.enc+voc.dec)
	}
}

// A YSF radio's call goes to the NXDN reflector linked now under its
// callsign, and the reflector's callers reach it by name.
func TestReflectorYSFRadio(t *testing.T) {
	m := &reflFake{fakeMode: newFakeMode(mode.NXDN)}
	r := NewReflector(ReflectorConfig{Mode: m, Air: ysfAir, TalkTG: 7, Link: m.set, Unlink: func() error { return m.set("") }})
	r.SetFrames(true)
	defer r.SetFrames(false)
	h := network.CallHeader{Src: "N2CALL"}
	if err := r.SendHeader(h); !errors.Is(err, mode.ErrCallConsumed) {
		t.Fatalf("nothing linked: %v", err)
	}
	_ = m.set("12345")
	if err := r.SendHeader(h); err != nil {
		t.Fatal(err)
	}
	if got := recv(t, m.hdrs, "header"); got.Src != "N2CALL" {
		t.Errorf("header %+v", got)
	}
	if got := r.toRadio(network.CallHeader{Src: "1234567", SrcID: 1234567}); got.Src != "N1CALL" {
		t.Errorf("to the radio %+v", got)
	}
}

func newReaddress(air HatAir, target string) (*Readdress, *reflFake) {
	m := &reflFake{fakeMode: newFakeMode(mode.TGIF), linked: target}
	return NewReaddress(ReaddressConfig{Mode: m, Air: air, TalkTG: 7, StationID: 111, StationCall: "N0CALL",
		CallOf: func(id uint32) string { return map[uint32]string{111: "N0CALL", 222: "N1CALL"}[id] },
		DMRID:  func(c string) uint32 { return map[string]uint32{"N0CALL": 7654321, "N1CALL": 1234567}[c] },
		AirID:  func(c string) uint32 { return map[string]uint32{"N1CALL": 222}[c] }}), m
}

// The network gets DMR IDs, or none (the node's own is used), never the
// radio's NXDN ID.
func TestReaddressToNetwork(t *testing.T) {
	for _, c := range []struct {
		what   string
		air    HatAir
		target string
		in     network.CallHeader
		src    string
		id, tg uint32
	}{
		{"NXDN, known", nxdnAir, "91", network.CallHeader{Src: "222", SrcID: 222, TG: 91}, "N1CALL", 1234567, 91},
		{"NXDN, the node's own", nxdnAir, "91", network.CallHeader{Src: "111", SrcID: 111, TG: 91}, "N0CALL", 0, 91},
		{"NXDN, unknown", nxdnAir, "91", network.CallHeader{Src: "333", SrcID: 333, TG: 92}, "", 0, 92},
		{"NXDN, on a large talkgroup", nxdnAir, "310000", network.CallHeader{SrcID: 222, TG: 7}, "N1CALL", 1234567, 0},
		{"NXDN, TG 7 on a small one", nxdnAir, "91", network.CallHeader{SrcID: 222, TG: 7}, "N1CALL", 1234567, 7},
		{"YSF, known", ysfAir, "310000", network.CallHeader{Src: "N1CALL-7"}, "N1CALL-7", 1234567, 0},
		{"YSF, the node's own", ysfAir, "91", network.CallHeader{Src: "N0CALL"}, "N0CALL", 0, 0},
		{"YSF, no callsign", ysfAir, "91", network.CallHeader{Src: "0"}, "", 0, 0},
	} {
		r, m := newReaddress(c.air, c.target)
		if err := r.SendHeader(c.in); err != nil {
			t.Fatal(err)
		}
		if h := recv(t, m.hdrs, "header"); h.Src != c.src || h.SrcID != c.id || h.TG != c.tg {
			t.Errorf("%s: %+v", c.what, h)
		}
	}
}

// The radio gets the caller's callsign (YSF), or an NXDN ID and a talkgroup
// that fits (NXDN), with the DMR ID kept for the leveler.
func TestReaddressToRadio(t *testing.T) {
	r, _ := newReaddress(nxdnAir, "310000")
	h := r.toRadio(network.CallHeader{SrcID: 1234567, TG: 310000})
	if h.SrcID != 222 || h.TG != 7 || h.OrigID != 1234567 || h.LoopExempt {
		t.Errorf("known: %+v", h)
	}
	h = r.toRadio(network.CallHeader{SrcID: 7000001, TG: 7000002, Private: true})
	if h.SrcID != 111 || h.TG != 7 || h.Private || h.OrigID != 7000001 || !h.LoopExempt {
		t.Errorf("unknown: %+v", h)
	}
	if s := stationHdr(r, h); s.SrcID != 7000001 {
		t.Errorf("leveler station %d", s.SrcID)
	}
	if fitsRadio(r, 310000) || !fitsRadio(r, 91) || !fitsRadio(newFakeMode(mode.TGIF), 310000) {
		t.Error("fitsRadio")
	}
	y, _ := newReaddress(ysfAir, "310000")
	h = y.toRadio(network.CallHeader{SrcID: 1234567, TG: 310000})
	if h.Src != "N1CALL" || h.SrcID != 1234567 || h.TG != 310000 {
		t.Errorf("YSF: %+v", h)
	}
}

// The network's calls come through in order with their call numbers, and stop
// when frames are switched off.
func TestReaddressPump(t *testing.T) {
	r, m := newReaddress(nxdnAir, "91")
	r.SetFrames(true)
	m.recv <- mode.FrameEvent{Kind: mode.FrameHeader, Call: 9, Header: network.CallHeader{Call: 9, SrcID: 1234567, TG: 91}}
	m.recv <- mode.FrameEvent{Kind: mode.FrameVoice, Call: 9, Frame: network.VoiceFrame{Data: ambe(3)}}
	m.recv <- mode.FrameEvent{Kind: mode.FrameEnd, Call: 9}
	if ev := nextEvent(t, r.RecvFrames()); ev.Kind != mode.FrameHeader || ev.Call != 9 || ev.Header.SrcID != 222 {
		t.Errorf("header %+v", ev)
	}
	if ev := nextEvent(t, r.RecvFrames()); ev.Kind != mode.FrameVoice || string(ev.Frame.Data) != string(ambe(3)) {
		t.Errorf("voice %+v", ev)
	}
	if ev := nextEvent(t, r.RecvFrames()); ev.Kind != mode.FrameEnd || ev.Call != 9 {
		t.Errorf("end %+v", ev)
	}
	r.SetFrames(false)
	r.SetFrames(false)
}
