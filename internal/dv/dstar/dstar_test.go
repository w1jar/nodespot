// SPDX-License-Identifier: GPL-3.0-or-later

package dstar

import (
	"bytes"
	"errors"
	"testing"
)

func TestCRC(t *testing.T) {
	if c := CRC([]byte("123456789")); c != 0x906E {
		t.Fatalf("CRC = %04X, want 906E", c)
	}
}

func TestHeaderRoundTrip(t *testing.T) {
	h := Header{Flags: [3]byte{FlagRepeater}, RPT2: "N0CALL G", RPT1: "N0CALL B", UR: CQ, MY: "n0call", Suffix: "ID51"}
	b := h.Marshal()
	if string(b[27:35]) != "N0CALL  " || string(b[35:39]) != "ID51" {
		t.Fatalf("MY/suffix = %q %q", b[27:35], b[35:39])
	}
	g, err := UnmarshalHeader(b[:])
	if err != nil {
		t.Fatal(err)
	}
	if !g.Repeater() || g.Data() || g.RPT1 != "N0CALL B" || g.RPT2 != "N0CALL G" || Trim(g.MY) != "N0CALL" || g.UR != CQ {
		t.Fatalf("got %+v", g)
	}
	b[30] ^= 1
	if _, err := UnmarshalHeader(b[:]); !errors.Is(err, ErrHeaderCRC) {
		t.Fatalf("bad CRC: %v", err)
	}
	if _, err := UnmarshalHeader(b[:39]); err != nil {
		t.Fatalf("39-byte header: %v", err)
	}
}

func TestRepeaterCallsign(t *testing.T) {
	if s, err := RepeaterCallsign(" n0call ", 'B'); err != nil || s != "N0CALL B" {
		t.Fatalf("%q %v", s, err)
	}
	for _, c := range []string{"", "TOOLONGX", "N0/CALL"} {
		if _, err := RepeaterCallsign(c, 'B'); err == nil {
			t.Fatalf("%q accepted", c)
		}
	}
	if _, err := RepeaterCallsign("N0CALL", 'b'); err == nil {
		t.Fatal("lower-case module accepted")
	}
}

func TestParseTarget(t *testing.T) {
	cases := map[string]Target{
		"XRF757 A":  {DExtra, "XRF757", 'A'},
		"xlx307d":   {DExtra, "XLX307", 'D'},
		" DCS001 C": {DCS, "DCS001", 'C'},
		"REF050C":   {DPlus, "REF050", 'C'},
		"ref050 c":  {DPlus, "REF050", 'C'},
		"REF050 C":  {DPlus, "REF050", 'C'},
	}
	for s, want := range cases {
		got, err := ParseTarget(s)
		if err != nil || got != want {
			t.Fatalf("%q: %+v %v", s, got, err)
		}
	}
	if got, _ := ParseTarget("XRF757 A"); got.Callsign() != "XRF757 A" || got.String() != "XRF757 A" {
		t.Fatalf("callsign %q", got.Callsign())
	}
	if got, _ := ParseTarget("REF050C"); got.Callsign() != "REF050 C" || got.Proto.Port() != DPlusPort {
		t.Fatalf("REF callsign %q port %d", got.Callsign(), got.Proto.Port())
	}
	for _, s := range []string{"REF050", "XRF757", " dcs001 "} {
		if _, err := ParseTarget(s); !errors.Is(err, ErrNoModule) || !errors.Is(err, ErrTarget) {
			t.Fatalf("%q: %v", s, err)
		}
	}
	for _, s := range []string{"", "XRF75 A", "XRF757", "M17-ABC A", "XRF757 AA"} {
		if _, err := ParseTarget(s); !errors.Is(err, ErrTarget) {
			t.Fatalf("%q: %v", s, err)
		}
	}
}

func TestLinkPackets(t *testing.T) {
	tg := Target{DExtra, "XRF757", 'A'}
	b := DExtraLink("N0CALL B", tg)
	if !bytes.Equal(b, []byte("N0CALL  BA\x00")) {
		t.Fatalf("link %q", b)
	}
	if b := DExtraUnlink("N0CALL B"); !bytes.Equal(b, []byte("N0CALL  B \x00")) || !UnlinkFor(b, "N0CALL B", tg) {
		t.Fatalf("unlink %q", b)
	}
	if b := DExtraPoll("N0CALL B"); !bytes.Equal(b, []byte("N0CALL B\x00")) {
		t.Fatalf("poll %q", b)
	}
	d := Target{DCS, "DCS001", 'C'}
	b = DCSLink("N0CALL B", d)
	if len(b) != 519 || string(b[:11]) != "N0CALL  BC\x00" || string(b[11:19]) != "DCS001  " || b[19] != '<' {
		t.Fatalf("dcs link %q", b[:30])
	}
	if b := DCSUnlink("N0CALL B", d); len(b) != 19 || b[9] != ' ' {
		t.Fatalf("dcs unlink %q", b)
	}
	if b := DCSPoll("N0CALL B", d); string(b) != "N0CALL B\x00DCS001 C" {
		t.Fatalf("dcs poll %q", b)
	}
	ack := append(DExtraLink("N0CALL B", tg)[:10], "ACK\x00"...)
	if LinkReply(ack) != ACK {
		t.Fatal("ACK")
	}
	copy(ack[10:], "NAK")
	if LinkReply(ack) != NAK || LinkReply(ack[:13]) != NoReply {
		t.Fatal("NAK")
	}
}

func TestFor(t *testing.T) {
	for _, c := range []struct {
		p    string
		call string
		want bool
	}{
		{"N0CALL  BAACK\x00", "N0CALL B", true},
		{"N0CALL\x00\x00BAACK\x00", "N0CALL B", true}, // padded with zeros
		{"N0CALL  CAACK\x00", "N0CALL B", false},      // another module of the node
		{"N0XYZ   BAACK\x00", "N0CALL B", false},
		{"AB1CDEF B \x00", "AB1CDEFB", true},
		{"AB1CDEF B \x00", "AB1CDE B", false},
		{"DCS001  C \x00N0CALL  ", "DCS001 C", true},
		{"N0CALL  ", "N0CALL B", false}, // too short
		{"N0CALL  B", "N0CALL", false},
	} {
		if got := For([]byte(c.p), c.call); got != c.want {
			t.Errorf("For(%q, %q) = %v", c.p, c.call, got)
		}
	}
}

// Codex finding: a DCS disconnect with the reflector's head but another
// client's callsign at 11 dropped the node. Both ends of each layout count.
func TestDCSDisconnectFor(t *testing.T) {
	refl := Target{DCS, "DCS001", 'C'}
	revHead := func(client string) []byte { // the reflector's head, the client at 11
		return DCSUnlink("DCS001 C", Target{DCS, client, 'B'})
	}
	for _, c := range []struct {
		name string
		p    []byte
		want bool
	}{
		{"xlxd", []byte("N0CALL  B\x00DCS001  \x00"), true},
		{"xlxd, another client", []byte("N0XYZ   B\x00DCS001  \x00"), false},
		{"xlxd, another module of the node", []byte("N0CALL  C\x00DCS001  \x00"), false},
		{"xlxd, another reflector", []byte("N0CALL  B\x00DCS002  \x00"), false},
		{"unlink echoed", DCSUnlink("N0CALL B", refl), true},
		{"unlink echoed, another reflector", DCSUnlink("N0CALL B", Target{DCS, "DCS002", 'C'}), false},
		{"reflector head", revHead("N0CALL"), true},
		{"reflector head, another client", revHead("N0XYZ"), false},
		{"reflector head, a longer callsign", revHead("N0CALLX"), false},
		{"another reflector's head", DCSUnlink("DCS002 C", Target{DCS, "N0CALL", 'B'}), false},
		{"another module's head", DCSUnlink("DCS001 D", Target{DCS, "N0CALL", 'B'}), false},
		{"DExtra unlink", DExtraUnlink("N0CALL B"), false},
		{"short", []byte("N0CALL  B\x00DCS001  "), false},
	} {
		if len(c.p) != 19 && c.name != "DExtra unlink" && c.name != "short" {
			t.Fatalf("%s: test packet is %d bytes", c.name, len(c.p))
		}
		if got := DCSDisconnectFor(c.p, "N0CALL B", refl); got != c.want {
			t.Errorf("%s: DCSDisconnectFor(%q) = %v", c.name, c.p, got)
		}
	}
}

// Codex finding: any 11-byte unlink dropped the link, one that named
// another client too. xlxd's anonymous one (cdextraprotocol.cpp,
// EncodeDisconnectPacket: ten spaces and a zero) still does.
func TestUnlinkFor(t *testing.T) {
	refl := Target{DExtra, "XRF757", 'A'}
	for _, c := range []struct {
		name string
		p    []byte
		want bool
	}{
		{"xlxd, anonymous", []byte("          \x00"), true},
		{"the node's own, echoed", DExtraUnlink("N0CALL B"), true},
		{"the reflector and its module", DExtraUnlink("XRF757 A"), true},
		{"the reflector, no module", []byte("XRF757    \x00"), true},
		{"another client", DExtraUnlink("N0XYZ  B"), false},
		{"another module of the node", DExtraUnlink("N0CALL C"), false},
		{"a longer callsign", DExtraUnlink("N0CALLXB"), false},
		{"the reflector, another module", DExtraUnlink("XRF757 B"), false},
		{"another reflector", DExtraUnlink("XRF001 A"), false},
		{"a link request", DExtraLink("N0CALL B", refl), false},
		{"short", []byte("          "), false},
	} {
		if got := UnlinkFor(c.p, "N0CALL B", refl); got != c.want {
			t.Errorf("%s: UnlinkFor(%q) = %v", c.name, c.p, got)
		}
	}
}

func TestDSVT(t *testing.T) {
	h := Header{RPT2: "XRF757 A", RPT1: "N0CALL B", UR: CQ, MY: "N0CALL", Suffix: "    "}
	p := DSVTHeader(0x1234, h)
	if len(p) != 56 || p[12] != 0x34 || p[13] != 0x12 {
		t.Fatalf("header packet % X", p[:16])
	}
	v, ok := ParseDSVT(p)
	if !ok || !v.HasHeader || v.Stream != 0x1234 || Trim(v.Header.MY) != "N0CALL" {
		t.Fatalf("%+v %v", v, ok)
	}
	f := NullFrame(0)
	p = DSVTData(0x1234, 20, f[:])
	v, ok = ParseDSVT(p)
	if !ok || v.HasHeader || v.Seq != 20 || v.Last || v.Frame != f {
		t.Fatalf("%+v %v", v, ok)
	}
	v, ok = ParseDSVT(DSVTLast(0x1234, 3))
	if !ok || !v.Last || v.Seq != 3 || v.Frame[0] != 0x55 {
		t.Fatalf("last %+v %v", v, ok)
	}
	if _, ok := ParseDSVT(p[:26]); ok {
		t.Fatal("short packet parsed")
	}
}

func TestDCSVoice(t *testing.T) {
	h := Header{RPT2: "DCS001 C", RPT1: "N0CALL B", UR: CQ, MY: "N0CALL", Suffix: "    "}
	f := NullFrame(5)
	p := DCSVoice(h, 0xBEEF, 5, f[:], 0x010203)
	if len(p) != 100 || p[58] != 3 || p[59] != 2 || p[60] != 1 || p[61] != 1 {
		t.Fatalf("% X", p[40:64])
	}
	v, ok := ParseDCS(p)
	if !ok || v.Stream != 0xBEEF || v.Seq != 5 || v.Frame != f || Trim(v.Header.MY) != "N0CALL" {
		t.Fatalf("%+v %v", v, ok)
	}
	v, _ = ParseDCS(DCSLast(h, 0xBEEF, 6, 7))
	if !v.Last || v.Seq != 6 {
		t.Fatalf("last %+v", v)
	}
}

func TestFrames(t *testing.T) {
	f0, f1 := NullFrame(21), NullFrame(1)
	if !IsSync(f0[:]) || IsSync(f1[:]) {
		t.Fatal("sync")
	}
	SetSync(f1[:], 42)
	if !IsSync(f1[:]) {
		t.Fatal("SetSync")
	}
	// The null slow data is the filler 0x66 scrambled.
	for i := range NullSlow {
		if NullSlow[i] != 0x66^Scrambler[i] {
			t.Fatal("filler")
		}
	}
}
