package display

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeNx struct {
	written  [][]byte
	incoming []byte
	closed   bool
	err      error
}

func (f *fakeNx) Write(p []byte) error {
	if f.err != nil {
		return f.err
	}
	f.written = append(f.written, append([]byte(nil), p...))
	return nil
}
func (f *fakeNx) Poll(p []byte) int {
	n := copy(p, f.incoming)
	f.incoming = f.incoming[n:]
	return n
}
func (f *fakeNx) Close() error { f.closed = true; return nil }

// text returns everything written as readable instructions.
func (f *fakeNx) text() []string {
	var out []string
	for _, w := range f.written {
		for _, c := range bytes.Split(w, nxEnd) {
			if len(c) > 0 {
				out = append(out, string(c))
			}
		}
	}
	return out
}
func (f *fakeNx) has(s string) bool {
	for _, c := range f.text() {
		if c == s {
			return true
		}
	}
	return false
}

type fakeModem struct {
	ready bool
	out   [][]byte
	in    []byte
	err   error
}

func (m *fakeModem) SerialReady() bool { return m.ready }
func (m *fakeModem) SerialWrite(p []byte) error {
	if m.err != nil {
		return m.err
	}
	m.out = append(m.out, append([]byte(nil), p...))
	return nil
}
func (m *fakeModem) SerialRead(p []byte) int { n := copy(p, m.in); m.in = m.in[n:]; return n }

func nxCfg() Config {
	return Config{Enabled: true, Type: TypeNextion, Nextion: NextionConfig{
		Port: "/dev/ttyUSB0", Baud: 9600, Layout: LayoutStandard, Brightness: 80, IdleBrightness: 20, Clock: true}}
}

func nxStepper(src Source, fx *fakeNx) (*NextionRunner, *time.Time) {
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	r := NewNextionRunner(src, nil)
	r.Open = func(NextionConfig, ModemSerial) (nxPort, error) { return fx, nil }
	r.Now = func() time.Time { return now }
	return r, &now
}

func TestNxText(t *testing.T) {
	if got := nxText("A\"B\\C\x01D\xff", 20); got != "ABCD" {
		t.Errorf("got %q", got)
	}
	if got := nxText("abcdefgh", 3); got != "abc" {
		t.Errorf("got %q", got)
	}
}

// TestNxLongText: a box is sent its text up to nxMaxText characters, so a
// layout with a longer box (here a 50 character two-line Name box) shows
// all of it; the layout's own box cuts the rest.
func TestNxLongText(t *testing.T) {
	c := nxCfg().Nextion
	c.Pages = map[string]NextionPage{NxAllStar: {Page: "ASL", Caller: "t0", Dest: "t1", Name: "t3"}}
	name := "WA2HKS Bflo The Mighty 444 and a second line"
	p := nxCall(c, Call{Kind: NxAllStar, TX: true, Callsign: "N0CALL", Name: name, Dest: "2000"})
	if !contains(nxTexts(p), `t3.txt="`+name+`"`) {
		t.Errorf("long name cut: %q", nxTexts(p))
	}
	long := strings.Repeat("y", 80)
	p = nxCall(c, Call{Kind: NxAllStar, TX: true, Callsign: "N0CALL", Name: long, Dest: "2000"})
	if !contains(nxTexts(p), `t3.txt="`+long[:nxMaxText]+`"`) {
		t.Errorf("not capped at %d: %q", nxMaxText, nxTexts(p))
	}
}

func nxTexts(p nxPlan) []string {
	var out []string
	for _, k := range p.Cmds {
		out = append(out, k.Text)
	}
	return out
}

func TestNxIdleAndCall(t *testing.T) {
	c := nxCfg().Nextion
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	p := nxIdle(c, Snapshot{Callsign: "N0CALL", Mode: "BrandMeister", TG: 91, IP: "192.0.2.7", Status: "Listening"}, now)
	cmds, page, _ := nxBuild(c, p, 20, "", nil)
	want := []string{"page MMDVM", "dim=20", `t2.txt="2026-01-02 12:00"`, `t1.txt="Listening"`, `t0.txt="N0CALL"`, `t20.txt="?"`,
		`t3.txt="192.0.2.7"`, `t21.txt="?"`, `t22.txt="?"`, "cpuload.val=0", `t30.txt="?"`, `t32.txt="?"`, `t31.txt="BrandMeister TG 91"`}
	if strings.Join(cmds, "|") != strings.Join(want, "|") || page != "MMDVM" {
		t.Errorf("idle:\n got %q\nwant %q", cmds, want)
	}
	// No brightness (-1): no dim instruction.
	cmds, _, _ = nxBuild(c, p, -1, "", nil)
	if contains(cmds, "dim=20") || contains(cmds, "dim=-1") {
		t.Errorf("dim sent: %q", cmds)
	}
	// A DMR call on slot 2, from the network, with the alias boxes (L2).
	c.Layout = LayoutL2
	p = nxCall(c, Call{Callsign: "N1CALL", Name: "Alex", TG: 91, Slot: 2, TX: true})
	cmds, _, _ = nxBuild(c, p, 80, "MMDVM", map[string]string{})
	for _, w := range []string{"page DMR", "dim=80", `t2.txt="2 N N1CALL"`, `t3.txt="TG91"`, `t9.txt="N N1CALL Alex"`, "t9.pco=1024", "t9.font=4"} {
		if !contains(cmds, w) {
			t.Errorf("call lacks %q in %q", w, cmds)
		}
	}
	noListening(t, "L2 call", cmds)
	// The standard layout has no alias box; a call from the radio is "R".
	c.Layout = LayoutStandard
	p = nxCall(c, Call{Callsign: "N1CALL", Name: "Alex", TG: 9, Slot: 1, BothSlots: true})
	cmds, _, _ = nxBuild(c, p, 80, "", nil)
	if contains(cmds, `t8.txt="Alex"`) || !contains(cmds, `t0.txt="1 R N1CALL"`) {
		t.Errorf("slot 1: %q", cmds)
	}
	noListening(t, "slot 1", cmds)
	// Each mode has its page; one without a page of its own uses YSF.
	for mode, page := range map[string]string{"D-Star": "DStar", "YSF": "YSF", "P25": "P25", "NXDN": "NXDN",
		"M17": "M17", "AllStar": "ASL", "EchoLink": "ECL", "Echo test": "YSF"} {
		if p = nxCall(c, Call{Callsign: "N1CALL", Mode: mode}); p.Page != page {
			t.Errorf("%s: page %s, want %s", mode, p.Page, page)
		}
	}
	// The alias box has the callsign and the whole first name (the layout's
	// box cuts it); the longer alias gets a smaller font in L2.
	c.Layout = LayoutL2
	p = nxCall(c, Call{Callsign: "N1CALL", Name: strings.Repeat("x", 18), Slot: 1, TG: 1, BothSlots: true})
	if cmds, _, _ = nxBuild(c, p, 80, "", nil); !contains(cmds, `t8.txt="R N1CALL `+strings.Repeat("x", 18)+`"`) || !contains(cmds, "t8.font=1") {
		t.Errorf("TS1 alias: %q", cmds)
	}
	if got := nxAlias(c, "t8", "N", strings.Repeat("x", 18), 0); got[1] != nxProp("t8.font", 2) {
		t.Errorf("a long alias gets a smaller font in L2: %v", got)
	}
	// The font follows the bare alias, not the "N " prefixed text.
	if got := nxAlias(c, "t8", "N", strings.Repeat("x", 11), 0); got[1] != nxProp("t8.font", 4) || got[2] != nxSet("t8", "N "+strings.Repeat("x", 11), 0) {
		t.Errorf("an 11 character alias stays font 4: %v", got)
	}
	if got := nxAlias(c, "t8", "R", strings.Repeat("x", 13), 0); got[1] != nxProp("t8.font", 3) {
		t.Errorf("a 13 character alias gets font 3: %v", got)
	}
	if DefaultNextionHang != 20*time.Second {
		t.Errorf("DefaultNextionHang = %s", DefaultNextionHang)
	}
}

// TestNxAliasOtherModes: a talker alias box on another mode's page gets the
// same text as on DMR, without DMR's color and font; a station's name (an
// AllStar node, an EchoLink link) gives no first name.
func TestNxAliasOtherModes(t *testing.T) {
	c := nxCfg().Nextion
	c.Layout = LayoutL2
	c.Pages = map[string]NextionPage{
		NxYSF:     {Page: "YSF", Caller: "t0", Dest: "t1", Alias: "t9"},
		NxAllStar: {Page: "ASL", Caller: "t0", Dest: "t1", First: "t4", Alias: "t9"},
	}
	p := nxCall(c, Call{Kind: NxYSF, TX: true, Callsign: "N0CALL", Name: "Pat Doe", Dest: "AMERICA"})
	got := nxTexts(p)
	if !contains(got, `t9.txt="N N0CALL Pat"`) || contains(got, "t9.font=4") || contains(got, "t9.pco=1024") {
		t.Errorf("ysf alias: %q", got)
	}
	p = nxCall(c, Call{Kind: NxAllStar, TX: true, Callsign: "N0CALL", Name: "N0CALL Example Hub", Station: true, Dest: "2000"})
	got = nxTexts(p)
	if !contains(got, `t9.txt="N N0CALL"`) || !contains(got, `t4.txt=""`) {
		t.Errorf("allstar alias and first name: %q", got)
	}
	// A first name a person lookup found is kept.
	p = nxCall(c, Call{Kind: NxAllStar, TX: true, Callsign: "N0CALL", Name: "Example Hub", First: "Pat", Station: true, Dest: "2000"})
	if got = nxTexts(p); !contains(got, `t9.txt="N N0CALL Pat"`) {
		t.Errorf("allstar with a first name: %q", got)
	}
}

// TestNxAliasName: the alias box has the callsign and the caller's first name
// when known, in both layouts that have the box.
func TestNxAliasName(t *testing.T) {
	c := nxCfg().Nextion
	for _, lay := range []string{LayoutL2, LayoutL3} {
		c.Layout = lay
		for _, tc := range []struct {
			name string
			call Call
			want string
		}{
			{"no name", Call{Callsign: "N0CALL"}, "N N0CALL"},
			{"first name", Call{Callsign: "N0CALL", First: "Pat"}, "N N0CALL Pat"},
			{"network name", Call{Callsign: "N0CALL", Name: "Pat Smith"}, "N N0CALL Pat"},
			{"list wins", Call{Callsign: "N0CALL", First: "Pat", Name: "Kit Doe"}, "N N0CALL Pat"},
			{"long first name", Call{Callsign: "N0CALL", First: "Bartholomew-Alexander"}, "N N0CALL Bartholomew-Alexander"},
		} {
			tc.call.TX, tc.call.Slot = true, 2
			cmds, _, _ := nxBuild(c, nxCall(c, tc.call), 80, "MMDVM", map[string]string{})
			if w := `t9.txt="` + tc.want + `"`; !contains(cmds, w) {
				t.Errorf("%s, %s: lacks %q in %q", lay, tc.name, w, cmds)
			}
		}
	}
	// L2 font: by the length of the whole alias (without the "N ").
	c.Layout = LayoutL2
	for _, tc := range []struct{ first, font string }{
		{"Pat", "t9.font=4"}, {"Patri", "t9.font=4"}, {"Patricia", "t9.font=3"},
	} {
		cmds, _, _ := nxBuild(c, nxCall(c, Call{Callsign: "N1CALL", First: tc.first, TX: true, Slot: 2}), 80, "MMDVM", map[string]string{})
		if !contains(cmds, tc.font) {
			t.Errorf("N1CALL %s: lacks %s in %q", tc.first, tc.font, cmds)
		}
	}
}

func TestNxL3Actions(t *testing.T) {
	c := nxCfg().Nextion
	c.Layout = LayoutL3
	p := nxIdle(c, Snapshot{Callsign: "N0CALL"}, time.Now())
	cmds, _, _ := nxBuild(c, p, 20, "", nil)
	if !contains(cmds, "MMDVM.status.val=1") || !contains(cmds, "click S0,1") || !contains(cmds, `t4.txt="N0CALL"`) {
		t.Errorf("%q", cmds)
	}
	// A DMR call on slot 1, then back to idle: the call end (64) goes first.
	call := nxCall(c, Call{Callsign: "N1CALL", Name: "Alex", Place: "Springfield, IL", Slot: 1, TG: 91, BothSlots: true})
	cmds, page, sent := nxBuild(c, call, 80, "MMDVM", map[string]string{})
	for _, w := range []string{"MMDVM.status.val=3", "MMDVM.status.val=62", "t13.txt=\"N1CALL\"", "t19.txt=\"Alex\"", "t20.txt=\"Springfield, IL\"", "MMDVM.status.val=78"} {
		if !contains(cmds, w) {
			t.Errorf("L3 call lacks %q in %q", w, cmds)
		}
	}
	cmds, _, _ = nxBuild(c, p, 20, page, sent)
	if len(cmds) < 3 || cmds[0] != "MMDVM.status.val=64" || cmds[1] != "click S0,1" || cmds[2] != "page MMDVM" {
		t.Errorf("call end: %q", cmds)
	}
}

// TestNxL3SimplexDMR is a DMR call on a simplex hat with the L3 layout: the
// TS2 boxes, and a box for each of the caller's details (made-up caller).
func TestNxL3SimplexDMR(t *testing.T) {
	c := nxCfg().Nextion
	c.Layout = LayoutL3
	call := Call{Callsign: "N0CALL", Name: "Pat Lee", First: "Pat", City: "Springfield", State: "Illinois",
		Country: "United States", CountryCode: "USA", TG: 31999, TGName: "Example TG", TX: true}
	// Slot 0 (a mode with no slots), and slot 1 on a hat without both slots.
	for _, slot := range []int{0, 1, 2} {
		call.Slot = slot
		cmds, _, _ := nxBuild(c, nxCall(c, call), 80, "MMDVM", map[string]string{})
		for _, w := range []string{
			`t2.txt="2 N N0CALL Pat"`, `t3.txt="TG31999"`, `t11.txt="Example TG"`,
			`t13.txt="N0CALL"`, `t14.txt="Pat"`, `t15.txt="Springfield"`, `t16.txt="Illinois"`,
			`t17.txt="United States"`, `t202.txt="USA"`, `t9.txt="N N0CALL Pat"`,
		} {
			if !contains(cmds, w) {
				t.Errorf("slot %d: lacks %q in %q", slot, w, cmds)
			}
		}
		noListening(t, "simplex", cmds)
	}
	// On TS1 of a hat with both slots: the TS1 boxes and the TS1 name box.
	call.Slot, call.BothSlots = 1, true
	cmds, _, _ := nxBuild(c, nxCall(c, call), 80, "MMDVM", map[string]string{})
	for _, w := range []string{`t0.txt="1 N N0CALL Pat"`, `t1.txt="TG31999"`, `t19.txt="Pat"`, `t8.txt="N N0CALL Pat"`} {
		if !contains(cmds, w) {
			t.Errorf("TS1: lacks %q in %q", w, cmds)
		}
	}
	noListening(t, "TS1", cmds)
	// No details from the list: the place as sent goes in t15, the first
	// word of the name in t14.
	cmds, _, _ = nxBuild(c, nxCall(c, Call{Callsign: "N0CALL", Name: "Kit Doe", Place: "Springfield, IL", TG: 91}), 80, "MMDVM", map[string]string{})
	for _, w := range []string{`t14.txt="Kit"`, `t15.txt="Springfield, IL"`, `t16.txt=""`, `t17.txt=""`, `t202.txt=""`} {
		if !contains(cmds, w) {
			t.Errorf("no details: lacks %q in %q", w, cmds)
		}
	}
}

// noListening fails when an instruction writes "Listening" in a box: during
// a call it must not, as the screen's script may take it for the call's end.
func noListening(t *testing.T, what string, cmds []string) {
	t.Helper()
	for _, x := range cmds {
		if strings.Contains(x, "Listening") {
			t.Errorf("%s: %q during the call", what, x)
		}
	}
}

// TestNxHang: after a call its page shows "Listening" in the call's own box,
// as MMDVMHost writes it at the end of a call; for DMR the L3 layout gets the
// call-end status first, once.
func TestNxHang(t *testing.T) {
	c := nxCfg().Nextion
	c.Layout = LayoutL3
	call := Call{Callsign: "N0CALL", First: "Pat", TG: 31999, TGName: "Example TG", TX: true}
	cmds, page, sent := nxBuild(c, nxCall(c, call), 80, "MMDVM", map[string]string{})
	noListening(t, "call", cmds)
	cmds, page, sent = nxBuild(c, nxHang(c, call), 80, page, sent)
	want := []string{"MMDVM.status.val=72", "click S0,1", `t2.txt="2 Listening"`, "MMDVM.status.val=69", "click S0,1"}
	if strings.Join(cmds, "|") != strings.Join(want, "|") || page != "DMR" {
		t.Errorf("hang:\n got %q\nwant %q", cmds, want)
	}
	// The same hang again sends nothing; leaving it does not repeat the end.
	if cmds, _, _ = nxBuild(c, nxHang(c, call), 80, page, sent); len(cmds) != 0 {
		t.Errorf("hang again: %q", cmds)
	}
	cmds, _, _ = nxBuild(c, nxIdle(c, Snapshot{Callsign: "N0CALL"}, time.Now()), 20, page, sent)
	if len(cmds) == 0 || cmds[0] != "page MMDVM" || contains(cmds, "MMDVM.status.val=72") {
		t.Errorf("idle after the hang: %q", cmds)
	}
	// TS1 of a hat with both slots.
	call.Slot, call.BothSlots = 1, true
	_, page, sent = nxBuild(c, nxCall(c, call), 80, "MMDVM", map[string]string{})
	cmds, _, _ = nxBuild(c, nxHang(c, call), 80, page, sent)
	want = []string{"MMDVM.status.val=64", "click S0,1", `t0.txt="1 Listening"`, "MMDVM.status.val=61", "click S0,1"}
	if strings.Join(cmds, "|") != strings.Join(want, "|") {
		t.Errorf("TS1 hang:\n got %q\nwant %q", cmds, want)
	}
	// The other pages: "Listening" and their own status.
	for mode, w := range map[string]string{"D-Star": "41", "YSF": "81", "P25": "101", "NXDN": "121", "Echo test": "81"} {
		call := Call{Callsign: "N0CALL", Mode: mode}
		if mode == "P25" || mode == "NXDN" {
			call.TG = 91
		}
		_, page, sent := nxBuild(c, nxCall(c, call), 80, "MMDVM", map[string]string{})
		cmds, _, _ := nxBuild(c, nxHang(c, call), 80, page, sent)
		if len(cmds) != 3 || cmds[0] != `t0.txt="Listening"` || cmds[1] != "MMDVM.status.val="+w {
			t.Errorf("%s hang: %q", mode, cmds)
		}
	}
	// L2: the talk group and alias boxes keep the call through the hang:
	// the layout's last heard lines are taken from them at "Listening".
	c.Layout = LayoutL2
	call = Call{Callsign: "N0CALL", Name: "Pat", TG: 91}
	_, page, sent = nxBuild(c, nxCall(c, call), 80, "MMDVM", map[string]string{})
	if cmds, _, _ = nxBuild(c, nxHang(c, call), 80, page, sent); !contains(cmds, `t2.txt="2 Listening"`) ||
		contains(cmds, `t9.txt=""`) || contains(cmds, `t3.txt=""`) {
		t.Errorf("L2 hang: %q", cmds)
	}
}

// TestNextionRunnerHang: "Listening" only after the call, for Hang, then the
// idle page; a call during the hang takes the page back.
func TestNextionRunnerHang(t *testing.T) {
	cfg := nxCfg()
	cfg.Nextion.Layout = LayoutL3
	src := newSource(cfg)
	fx := &fakeNx{}
	r, now := nxStepper(src, fx)
	src.set(func(s *fakeSource) { s.snap = Snapshot{Callsign: "N0CALL"} })
	r.step(*now)
	call := &Call{Callsign: "N1CALL", First: "Pat", TG: 91, Slot: 2, TX: true}
	src.set(func(s *fakeSource) { s.snap.Call = call })
	fx.written = nil
	for i := 0; i < 3; i++ { // a call over several turns
		r.step(*now)
		*now = now.Add(time.Second)
	}
	noListening(t, "call", fx.text())
	if !fx.has(`t2.txt="2 N N1CALL Pat"`) {
		t.Fatalf("call %q", fx.text())
	}
	// The call ends: "Listening", on the call's page.
	fx.written = nil
	src.set(func(s *fakeSource) { s.snap.Call = nil })
	r.step(*now)
	want := []string{"MMDVM.status.val=72", "click S0,1", `t2.txt="2 Listening"`, "MMDVM.status.val=69", "click S0,1"}
	if strings.Join(fx.text(), "|") != strings.Join(want, "|") {
		t.Errorf("hang:\n got %q\nwant %q", fx.text(), want)
	}
	// Within the hang nothing more; at its end the idle page.
	fx.written = nil
	*now = now.Add(DefaultNextionHang - time.Millisecond)
	r.step(*now)
	if len(fx.written) != 0 {
		t.Errorf("during the hang: %q", fx.text())
	}
	*now = now.Add(time.Millisecond)
	r.step(*now)
	if got := fx.text(); len(got) == 0 || got[0] != "page MMDVM" || fx.has("MMDVM.status.val=72") {
		t.Errorf("after the hang: %q", got)
	}
	// Idle stays idle: no second hang.
	fx.written = nil
	*now = now.Add(time.Second)
	r.step(*now)
	if fx.has("page DMR") || fx.has(`t2.txt="2 Listening"`) {
		t.Errorf("idle: %q", fx.text())
	}
	// A call, its end, and a new call within the hang: back to the call, and
	// its end has a hang of its own.
	src.set(func(s *fakeSource) { s.snap.Call = call })
	r.step(*now)
	src.set(func(s *fakeSource) { s.snap.Call = nil })
	r.step(*now)
	fx.written = nil
	*now = now.Add(DefaultNextionHang / 2)
	next := &Call{Callsign: "N2CALL", TG: 91, Slot: 2, TX: true}
	src.set(func(s *fakeSource) { s.snap.Call = next })
	r.step(*now)
	if fx.has("page MMDVM") || !fx.has(`t2.txt="2 N N2CALL"`) {
		t.Errorf("call in the hang: %q", fx.text())
	}
	noListening(t, "call in the hang", fx.text())
	fx.written = nil
	src.set(func(s *fakeSource) { s.snap.Call = nil })
	r.step(*now)
	if !fx.has(`t2.txt="2 Listening"`) || !fx.has("MMDVM.status.val=72") {
		t.Errorf("second hang: %q", fx.text())
	}
	// The screen reopened during the hang: its page is not known, so no
	// "Listening" on a page drawn again.
	r.shutdown()
	src.set(func(s *fakeSource) { s.snap.Call = call })
	r.step(*now)
	r.page, r.sent = "", nil // as after a full queue
	fx.written = nil
	src.set(func(s *fakeSource) { s.snap.Call = nil })
	r.step(*now)
	if fx.has(`t2.txt="2 Listening"`) || !fx.has("page MMDVM") {
		t.Errorf("unknown page: %q", fx.text())
	}
}

// TestNextionRunnerSlotChange: on a hat with both slots the shown call moves
// from TS1 to TS2 without a pause: TS1 gets its end and "Listening" first.
func TestNextionRunnerSlotChange(t *testing.T) {
	cfg := nxCfg()
	cfg.Nextion.Layout = LayoutL3
	src := newSource(cfg)
	fx := &fakeNx{}
	r, now := nxStepper(src, fx)
	src.set(func(s *fakeSource) {
		s.snap = Snapshot{Callsign: "N0CALL", Call: &Call{Callsign: "N1CALL", TG: 91, Slot: 1, BothSlots: true, TX: true}}
	})
	r.step(*now)
	fx.written = nil
	src.set(func(s *fakeSource) {
		s.snap.Call = &Call{Callsign: "N2CALL", TG: 92, Slot: 2, BothSlots: true, TX: true}
	})
	r.step(*now)
	got := strings.Join(fx.text(), "|")
	end := strings.Index(got, "MMDVM.status.val=64")
	listen := strings.Index(got, `t0.txt="1 Listening"`)
	caller := strings.Index(got, `t2.txt="2 N N2CALL"`)
	if end < 0 || listen < end || caller < listen || fx.has("page MMDVM") {
		t.Errorf("slot change: %q", fx.text())
	}
	// TS1's talk group and alias boxes keep the call until the new call is
	// written (the screen's script takes its last heard line at
	// "Listening"), then they are cleared; the new call's alias is its callsign.
	tg1, al1 := strings.Index(got, `t1.txt=""`), strings.Index(got, `t8.txt=""`)
	if tg1 < caller || al1 < caller || !fx.has(`t9.txt="N N2CALL"`) {
		t.Errorf("TS1 boxes on the slot change: %q", fx.text())
	}
	// The same call on: nothing about TS1 again.
	fx.written = nil
	r.step(*now)
	if len(fx.written) != 0 {
		t.Errorf("resent %q", fx.text())
	}
}

// TestNextionRunnerCallAfterHang: a call that starts during the hang writes
// all its boxes again, even unchanged ones, as the layout's script may have
// cleared them at "Listening" (the flag code clears t3 and t202). The page
// stays, and the old slot's "Listening" is not written twice.
func TestNextionRunnerCallAfterHang(t *testing.T) {
	cfg := nxCfg()
	cfg.Nextion.Layout = LayoutL3
	src := newSource(cfg)
	fx := &fakeNx{}
	r, now := nxStepper(src, fx)
	call := &Call{Callsign: "N1CALL", First: "Pat", TG: 91, TGName: "Worldwide", CountryCode: "USA", Slot: 2, TX: true}
	src.set(func(s *fakeSource) { s.snap = Snapshot{Callsign: "N0CALL", Call: call} })
	r.step(*now)
	src.set(func(s *fakeSource) { s.snap.Call = nil })
	r.step(*now)
	if !fx.has(`t2.txt="2 Listening"`) {
		t.Fatalf("no hang: %q", fx.text())
	}
	// The same caller on the same talk group within the hang.
	fx.written = nil
	*now = now.Add(DefaultNextionHang / 2)
	src.set(func(s *fakeSource) { s.snap.Call = call })
	r.step(*now)
	got := strings.Join(fx.text(), "|")
	for _, want := range []string{
		`t2.txt="2 N N1CALL Pat"|MMDVM.status.val=70`,
		`t3.txt="TG91"|MMDVM.status.val=73`,
		`t9.txt="N N1CALL Pat"|MMDVM.status.val=71`,
		`t202.txt="USA"`, `t11.txt="Worldwide"`, `t13.txt="N1CALL"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("call after the hang: no %q in %q", want, fx.text())
		}
	}
	if fx.has("page DMR") || fx.has("page MMDVM") {
		t.Errorf("page sent again: %q", fx.text())
	}
	// The call goes on: nothing again.
	fx.written = nil
	r.step(*now)
	if len(fx.written) != 0 {
		t.Errorf("resent %q", fx.text())
	}

	// Both slots: TS1's call ends, and a TS2 call starts within its hang.
	src.set(func(s *fakeSource) {
		s.snap.Call = &Call{Callsign: "N1CALL", TG: 91, Slot: 1, BothSlots: true, TX: true}
	})
	*now = now.Add(time.Second)
	r.step(*now)
	src.set(func(s *fakeSource) { s.snap.Call = nil })
	r.step(*now)
	if !fx.has(`t0.txt="1 Listening"`) {
		t.Fatalf("no TS1 hang: %q", fx.text())
	}
	fx.written = nil
	src.set(func(s *fakeSource) {
		s.snap.Call = &Call{Callsign: "N2CALL", TG: 92, Slot: 2, BothSlots: true, TX: true}
	})
	r.step(*now)
	if fx.has(`t0.txt="1 Listening"`) || fx.has("MMDVM.status.val=61") || fx.has("MMDVM.status.val=64") {
		t.Errorf("TS1's hang again: %q", fx.text())
	}
	if !fx.has(`t2.txt="2 N N2CALL"`) || !fx.has(`t1.txt=""`) || fx.has("page DMR") {
		t.Errorf("TS2 call after TS1's hang: %q", fx.text())
	}
}

// lockedNx is a fakeNx for a runner on its own goroutine.
type lockedNx struct {
	mu sync.Mutex
	fakeNx
}

func (f *lockedNx) Write(p []byte) error { f.mu.Lock(); defer f.mu.Unlock(); return f.fakeNx.Write(p) }
func (f *lockedNx) Poll(p []byte) int    { f.mu.Lock(); defer f.mu.Unlock(); return f.fakeNx.Poll(p) }
func (f *lockedNx) Close() error         { f.mu.Lock(); defer f.mu.Unlock(); return f.fakeNx.Close() }
func (f *lockedNx) saw(s string) bool    { f.mu.Lock(); defer f.mu.Unlock(); return f.fakeNx.has(s) }

// TestNextionRunnerHangSetting: the hang lasts as long as the settings say,
// and a change of the setting is followed from the next call.
func TestNextionRunnerHangSetting(t *testing.T) {
	cfg := nxCfg()
	cfg.Nextion.Hang = 5 * time.Second
	src := newSource(cfg)
	fx := &fakeNx{}
	r, now := nxStepper(src, fx)
	call := &Call{Callsign: "N1CALL", TG: 91, Slot: 2, TX: true}
	src.set(func(s *fakeSource) { s.snap = Snapshot{Callsign: "N0CALL", Call: call} })
	r.step(*now)
	src.set(func(s *fakeSource) { s.snap.Call = nil })
	r.step(*now)
	if !fx.has(`t2.txt="2 Listening"`) {
		t.Fatalf("no hang: %q", fx.text())
	}
	fx.written = nil
	*now = now.Add(5*time.Second - time.Millisecond)
	r.step(*now)
	if fx.has("page MMDVM") {
		t.Errorf("idle before the 5 s hang ended: %q", fx.text())
	}
	*now = now.Add(time.Millisecond)
	r.step(*now)
	if !fx.has("page MMDVM") {
		t.Errorf("not idle after the 5 s hang: %q", fx.text())
	}
	// 30 s from now on.
	src.set(func(s *fakeSource) { s.cfg.Nextion.Hang = 30 * time.Second; s.snap.Call = call })
	r.step(*now)
	src.set(func(s *fakeSource) { s.snap.Call = nil })
	r.step(*now)
	fx.written = nil
	*now = now.Add(30*time.Second - time.Millisecond)
	r.step(*now)
	if fx.has("page MMDVM") {
		t.Errorf("idle before the 30 s hang ended: %q", fx.text())
	}
	*now = now.Add(time.Millisecond)
	r.step(*now)
	if !fx.has("page MMDVM") {
		t.Errorf("not idle after the 30 s hang: %q", fx.text())
	}
}

// TestNextionRunnerHangTimer: Run leaves the hang on time by itself, with no
// tick or event to wake it.
func TestNextionRunnerHangTimer(t *testing.T) {
	cfg := nxCfg()
	cfg.Nextion.Hang = 20 * time.Millisecond
	src := newSource(cfg)
	fx := &lockedNx{}
	r := NewNextionRunner(src, nil)
	r.Open = func(NextionConfig, ModemSerial) (nxPort, error) { return fx, nil }
	r.Tick = time.Hour
	src.set(func(s *fakeSource) {
		s.snap = Snapshot{Callsign: "N0CALL", Call: &Call{Callsign: "N1CALL", TG: 91, Slot: 2, TX: true}}
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	wait := func(s string) {
		t.Helper()
		for end := time.Now().Add(5 * time.Second); !fx.saw(s); time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("no %q", s)
			}
		}
	}
	wait(`t2.txt="2 N N1CALL"`)
	src.set(func(s *fakeSource) { s.snap.Call = nil })
	src.ch <- struct{}{}
	wait(`t2.txt="2 Listening"`)
	wait("page MMDVM")
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func TestNxPackNeverSplits(t *testing.T) {
	var cmds []string
	for i := 0; i < 20; i++ {
		cmds = append(cmds, `t0.txt="`+strings.Repeat("x", 20)+`"`)
	}
	var back []string
	for _, b := range nxPack(cmds) {
		if len(b) > maxBatch {
			t.Errorf("batch of %d bytes", len(b))
		}
		if !bytes.HasSuffix(b, nxEnd) {
			t.Error("a batch must end on an instruction end")
		}
		for _, c := range bytes.Split(b, nxEnd) {
			if len(c) > 0 {
				back = append(back, string(c))
			}
		}
	}
	if strings.Join(back, "") != strings.Join(cmds, "") {
		t.Error("instructions were changed")
	}
}

func TestNxReader(t *testing.T) {
	var r nxReader
	r.feed([]byte{0x65, 0x00, 0x01, 0x01, 0xFF, 0xFF})
	r.feed([]byte{0xFF, 0x1A, 0xFF, 0xFF, 0xFF})
	if r.Messages != 2 {
		t.Errorf("messages %d", r.Messages)
	}
	r.feed(bytes.Repeat([]byte{1}, 1000))
	if len(r.buf) > nxReplyMax {
		t.Errorf("buffer %d", len(r.buf))
	}
}

func TestNextionRunner(t *testing.T) {
	src := newSource(nxCfg())
	fx := &fakeNx{incoming: []byte{0x65, 0, 1, 1, 0xFF, 0xFF, 0xFF}}
	r, now := nxStepper(src, fx)
	src.set(func(s *fakeSource) { s.snap = Snapshot{Callsign: "N0CALL", Status: "Listening", IP: "192.0.2.7"} })
	r.step(*now)
	st := r.Status()
	if !st.Found || st.Type != TypeNextion || st.Port != "/dev/ttyUSB0" || st.Baud != 9600 {
		t.Fatalf("status %+v", st)
	}
	if !fx.has("bkcmd=0") || !fx.has("page MMDVM") || !fx.has(`t0.txt="N0CALL"`) {
		t.Errorf("sent %q", fx.text())
	}
	if r.reader.Messages != 1 || len(fx.incoming) != 0 {
		t.Error("the button message was not read")
	}
	// Nothing changed: nothing is sent.
	n := len(fx.written)
	r.step(*now)
	if len(fx.written) != n {
		t.Errorf("resent %q", fx.text()[n:])
	}
	// The clock moves one minute: only the clock is sent.
	*now = now.Add(time.Minute)
	r.step(*now)
	if len(fx.written) != n+1 || !strings.Contains(string(fx.written[n]), `t2.txt="2026-01-02 12:01"`) {
		t.Errorf("clock update %q", fx.text()[n:])
	}
	// A call, its hang, then back to idle.
	src.set(func(s *fakeSource) { s.snap.Call = &Call{Callsign: "N1CALL", TG: 91, Slot: 1, BothSlots: true} })
	r.step(*now)
	if !fx.has("page DMR") || !fx.has("dim=80") || !fx.has(`t0.txt="1 R N1CALL"`) {
		t.Errorf("call %q", fx.text())
	}
	fx.written = nil
	src.set(func(s *fakeSource) { s.snap.Call = nil })
	r.step(*now)
	if !fx.has(`t0.txt="1 Listening"`) || fx.has("page MMDVM") {
		t.Errorf("hang %q", fx.text())
	}
	*now = now.Add(DefaultNextionHang)
	r.step(*now)
	if !fx.has("page MMDVM") || !fx.has("dim=20") {
		t.Errorf("idle again %q", fx.text())
	}
	// Test message.
	if err := r.Test(); err != nil {
		t.Fatal(err)
	}
	r.step(*now)
	if !r.Status().Testing || !fx.has(`t1.txt="Display test"`) {
		t.Errorf("test %q", fx.text())
	}
	// Switched off: the port is released.
	src.set(func(s *fakeSource) { s.cfg.Enabled = false })
	r.step(*now)
	if !fx.closed || r.Status().Enabled {
		t.Error("port not released")
	}
	if err := r.Test(); !errors.Is(err, ErrDisabled) {
		t.Errorf("test when off: %v", err)
	}
}

func TestNextionRunnerOpenFailureAndRetry(t *testing.T) {
	src := newSource(nxCfg())
	r, now := nxStepper(src, nil)
	opens := 0
	r.Open = func(NextionConfig, ModemSerial) (nxPort, error) {
		opens++
		return nil, errors.New("open /dev/ttyUSB0: no such file")
	}
	r.step(*now)
	if st := r.Status(); st.Found || !strings.Contains(st.Error, "no such file") || !st.Enabled {
		t.Errorf("status %+v", st)
	}
	*now = now.Add(10 * time.Second)
	r.step(*now)
	if opens != 1 {
		t.Error("retried too early")
	}
	*now = now.Add(21 * time.Second)
	r.step(*now)
	if opens != 2 {
		t.Errorf("opens %d", opens)
	}
}

func TestNextionRunnerWriteError(t *testing.T) {
	src := newSource(nxCfg())
	fx := &fakeNx{}
	r, now := nxStepper(src, fx)
	r.step(*now)
	fx.err = errors.New("write: input/output error")
	*now = now.Add(time.Minute)
	r.step(*now)
	if st := r.Status(); st.Found || st.Error == "" || !fx.closed {
		t.Errorf("status %+v", st)
	}
}

func TestNextionRunnerModem(t *testing.T) {
	cfg := nxCfg()
	cfg.Nextion.Port = PortModem
	src := newSource(cfg)
	m := &fakeModem{ready: false}
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	r := NewNextionRunner(src, func() ModemSerial { return m })
	r.Now = func() time.Time { return now }
	r.step(now)
	if st := r.Status(); st.Found || !strings.Contains(st.Error, "modem") {
		t.Fatalf("no hat: %+v", st)
	}
	m.ready = true
	now = now.Add(time.Minute)
	r.step(now)
	if !r.Status().Found || len(m.out) == 0 {
		t.Fatalf("status %+v out %d", r.Status(), len(m.out))
	}
	// The queue is full: nothing is lost, it goes again later, with no error.
	m.out = nil
	m.err = errors.New("full")
	src.set(func(s *fakeSource) { s.snap.Callsign = "N0CALL" })
	now = now.Add(time.Second)
	r.step(now)
	if !r.Status().Found {
		t.Errorf("a full queue is not an error: %+v", r.Status())
	}
	m.err = nil
	now = now.Add(time.Second)
	r.step(now)
	if len(m.out) == 0 || !bytes.Contains(bytes.Join(m.out, nil), []byte(`t0.txt="N0CALL"`)) {
		t.Errorf("not resent: %q", m.out)
	}
	// The modem reopens: the screen is drawn again from the start.
	m.ready = false
	now = now.Add(time.Second)
	r.step(now)
	if r.Status().Found {
		t.Error("closed modem must show as not found")
	}
	m.ready = true
	m.out = nil
	now = now.Add(time.Minute)
	r.step(now)
	if !bytes.Contains(bytes.Join(m.out, nil), []byte("page MMDVM")) {
		t.Errorf("not redrawn: %q", m.out)
	}
	// No MMDVM radio at all.
	r2 := NewNextionRunner(src, nil)
	r2.Now = func() time.Time { return now }
	r2.step(now)
	if st := r2.Status(); st.Found || st.Error == "" {
		t.Errorf("%+v", st)
	}
}

func TestManagerPicksTheKind(t *testing.T) {
	src := newSource(nxCfg())
	m := NewManager(src, nil)
	if m.Status().Type != "" && m.Status().Type != TypeNextion {
		t.Errorf("%+v", m.Status())
	}
	if err := m.Test(); err != nil {
		t.Errorf("nextion test: %v", err)
	}
	src.set(func(s *fakeSource) { s.cfg.Type = "" })
	if err := m.Test(); err != nil {
		t.Errorf("oled test: %v", err)
	}
	src.set(func(s *fakeSource) { s.cfg.Enabled = false })
	if err := m.Test(); !errors.Is(err, ErrDisabled) {
		t.Errorf("off: %v", err)
	}
}

// TestNxIdleMode: the idle page's mode line fits the 20 characters of the
// layouts' t31 box, with the talk group whole ("BrandMeister TG 3131" was
// all a screen showed of TG 313136).
func TestNxIdleMode(t *testing.T) {
	for _, c := range []struct {
		mode string
		tg   int
		want string
	}{
		{"BrandMeister", 91, "BrandMeister TG 91"},
		{"BrandMeister", 3100, "BrandMeister TG 3100"}, // 20: fits
		{"BrandMeister", 313136, "BM TG 313136"},       // 22: BM
		{"BrandMeister", 3131361, "BM TG 3131361"},     // a private call to an ID
		{"TGIF", 313136, "TGIF TG 313136"},
		{"Example DMR+ net", 31315, "Example DMR TG 31315"}, // another name is cut, not the TG
		{"Example DMR network", 0, "Example DMR network"},
		{"A much longer mode name here", 0, "A much longer mode n"},
		{"", 0, "No mode"},
		{"", 91, "No mode TG 91"},
	} {
		got := nxIdleMode(c.mode, c.tg)
		if got != c.want || len([]rune(got)) > nxPlaceLen {
			t.Errorf("nxIdleMode(%q, %d) = %q, want %q", c.mode, c.tg, got, c.want)
		}
	}
}

// TestNxMap: each mode's page and boxes come from the map; the L3 status
// numbers and the DMR page's own boxes only go with the layouts' own pages.
func TestNxMap(t *testing.T) {
	c := nxCfg().Nextion
	c.Layout = LayoutL3
	// The default ASL page: t0 the caller, t1 the node, no status numbers.
	call := Call{Callsign: "N0CALL", Kind: NxAllStar, Mode: "AllStar", Dest: "2000", TX: true}
	cmds, _, _ := nxBuild(c, nxCall(c, call), 80, "MMDVM", map[string]string{})
	want := []string{"page ASL", "dim=80", `t0.txt="N N0CALL"`, `t1.txt="2000"`}
	if strings.Join(cmds, "|") != strings.Join(want, "|") {
		t.Errorf("ASL call:\n got %q\nwant %q", cmds, want)
	}
	if h := nxHang(c, call); h.Page != "ASL" || h.Act != 0 || len(h.Cmds) != 1 || h.Cmds[0] != nxSet("t0", "Listening", 0) {
		t.Errorf("ASL hang: %+v", h)
	}
	// Kind wins over the title; P25 and NXDN talk groups read "TG".
	if p := nxCall(c, Call{Callsign: "N0CALL", Kind: NxNXDN, Mode: "something", Dest: "65000"}); p.Page != "NXDN" || !nxHasKey(p.Cmds, "t1") ||
		p.Cmds[len(p.Cmds)-1] != nxSet("t1", "TG65000", 123) {
		t.Errorf("NXDN dest: %+v", p)
	}
	// The owner's row: another page and boxes, the name too.
	c.Pages = map[string]NextionPage{NxEchoLink: {Page: "Link", Caller: "t5", Dest: "t6", Name: "t7", Mode: "t8"}}
	p := nxCall(c, Call{Callsign: "N0CALL", Name: "Pat", Kind: NxEchoLink, Mode: "EchoLink", Dest: "*ECHOTEST*"})
	want = []string{`t5.txt="R N0CALL"`, `t7.txt="Pat"`, `t8.txt="EchoLink"`, `t6.txt="*ECHOTEST*"`}
	var got []string
	for _, k := range p.Cmds {
		got = append(got, k.Text)
	}
	if p.Page != "Link" || p.Act != 0 || p.End != 0 || strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("own row: page %s act %d\n got %q\nwant %q", p.Page, p.Act, got, want)
	}
	// A stock page keeps its numbers for the boxes it has, whatever field
	// is put in them.
	c.Pages = map[string]NextionPage{NxM17: {Page: "YSF", Caller: "t0", Dest: "t2"}}
	p = nxCall(c, Call{Callsign: "N0CALL", Kind: NxM17, Dest: "M17-123 B"})
	if p.Act != 4 || p.Cmds[1] != nxSet("t2", "M17-123 B", 84) || p.Cmds[2] != nxSet("t1", "", 83) {
		t.Errorf("M17 on YSF: %+v", p)
	}
	// DMR on its own page: no alias, no L3 details, no status numbers; with
	// no TS1 boxes a TS1 call takes the TS2 boxes.
	c.Pages = map[string]NextionPage{NxDMR: {Page: "DMR2", Caller: "t4", Dest: "t5"}}
	call = Call{Callsign: "N0CALL", Name: "Pat Doe", TG: 91, Slot: 1, BothSlots: true}
	cmds, page, sent := nxBuild(c, nxCall(c, call), 80, "MMDVM", map[string]string{})
	want = []string{"MMDVM.status.val=0", "page DMR2", "dim=80", `t4.txt="2 R N0CALL Pat"`, `t5.txt="TG91"`}
	if strings.Join(cmds, "|") != strings.Join(want[1:], "|") {
		t.Errorf("own DMR row:\n got %q\nwant %q", cmds, want[1:])
	}
	cmds, _, _ = nxBuild(c, nxHang(c, call), 80, page, sent)
	if strings.Join(cmds, "|") != `t4.txt="2 Listening"` {
		t.Errorf("own DMR hang: %q", cmds)
	}
	// Every field has a box on any page; the city box takes the address as
	// sent when nothing else is known and there is no address box.
	c.Pages = map[string]NextionPage{NxYSF: {Page: "Fusion", Caller: "t0", Callsign: "t1", Name: "t2", First: "t3", City: "t4",
		State: "t5", TGName: "t6", CountryCode: "t7", Country: "t8", Mode: "t9", Dest: "t10"}}
	p = nxCall(c, Call{Callsign: "N0CALL", Name: "Pat Doe", Place: "Springfield, IL", Kind: NxYSF, Mode: "YSF", Dest: "AMERICA-LINK"})
	got = nil
	for _, k := range p.Cmds {
		got = append(got, k.Text)
	}
	want = []string{`t0.txt="R N0CALL"`, `t1.txt="N0CALL"`, `t2.txt="Pat Doe"`, `t3.txt="Pat"`, `t4.txt="Springfield, IL"`, `t5.txt=""`,
		`t6.txt=""`, `t7.txt=""`, `t8.txt=""`, `t9.txt="YSF"`, `t10.txt="AMERICA-LINK"`}
	if p.Page != "Fusion" || p.Act != 0 || strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("every field:\n got %q\nwant %q", got, want)
	}
	c.Pages = map[string]NextionPage{NxYSF: {Page: "YSF", Caller: "t0", City: "t1", Place: "t2"}}
	p = nxCall(c, Call{Callsign: "N0CALL", Place: "Springfield, IL", Kind: NxYSF})
	if p.Cmds[1] != nxSet("t1", "", 83) || p.Cmds[2] != nxSet("t2", "Springfield, IL", 84) {
		t.Errorf("city with an address box: %+v", p.Cmds)
	}
	// The L3 layout's DMR boxes on the owner's page: no status numbers, the
	// TS1 boxes for a TS1 call.
	c.Layout = LayoutL3
	c.Pages = map[string]NextionPage{NxDMR: {Page: "D2", Caller: "t2", Dest: "t3", Alias: "t9", City: "t15",
		Caller1: "t0", Dest1: "t1", First1: "t19", Alias1: "t8"}}
	call = Call{Callsign: "N0CALL", Name: "Pat Doe", City: "Springfield", TG: 91, Slot: 1, BothSlots: true}
	p = nxCall(c, call)
	got = nil
	for _, k := range p.Cmds {
		got = append(got, k.Text)
		if k.Act != 0 {
			t.Errorf("own L3 DMR row: act %d on %s", k.Act, k.Key)
		}
	}
	want = []string{`t0.txt="1 R N0CALL Pat"`, `t19.txt="Pat"`, `t15.txt="Springfield"`, `t1.txt="TG91"`, `t8.txt="R N0CALL Pat"`}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("own L3 DMR row:\n got %q\nwant %q", got, want)
	}
	// The city box is both slots': it has the new call.
	if cl := nxClearSlot(c, 1); !reflect.DeepEqual(cl, []nxCmd{nxSet("t1", "", 0), nxSet("t8", "", 0), nxSet("t19", "", 0)}) {
		t.Errorf("own L3 DMR clear: %+v", cl)
	}
}

// TestNextionPagesFor: the L2 and L3 layouts' extra boxes.
func TestNextionPagesFor(t *testing.T) {
	for _, l := range NextionLayouts {
		for k, p := range DefaultNextionPagesFor(l) {
			if err := p.Check(k); err != nil {
				t.Errorf("%s default %s: %v", l, k, err)
			}
		}
	}
	if d := DefaultNextionPagesFor(LayoutL2)[NxDMR]; d.Alias != "t9" || d.Alias1 != "t8" || d.City != "" {
		t.Errorf("L2 DMR: %+v", d)
	}
	if d := DefaultNextionPagesFor(LayoutL3)[NxNXDN]; d.Callsign != "t18" || d.Name != "t19" {
		t.Errorf("L3 NXDN: %+v", d)
	}
	if DefaultNextionPages[NxDMR].Alias != "" {
		t.Error("the defaults were changed")
	}
	l3 := DefaultNextionPagesFor(LayoutL3)
	if !reflect.DeepEqual(DefaultNextionPagesFor(LayoutL3HS), l3) {
		t.Error("L3 HS defaults differ from L3's")
	}
	// N5NZZ, TS2 and TS1: t2 and t0 callsign, t14 and t19 first name, t15 and
	// t20 city, t16 and t21 state, t17 and t22 country, t202 and t200 country
	// code, t9 and t8 alias, t3 and t1 talk group, t11 and t10 its name.
	n5 := DefaultNextionPagesFor(LayoutN5NZZ)
	want := NextionPage{Page: "DMR", Caller: "t2", Dest: "t3", Alias: "t9", First: "t14", City: "t15", State: "t16",
		Country: "t17", CountryCode: "t202", TGName: "t11",
		Caller1: "t0", Dest1: "t1", Alias1: "t8", First1: "t19", City1: "t20", State1: "t21",
		Country1: "t22", CountryCode1: "t200", TGName1: "t10"}
	if n5[NxDMR] != want {
		t.Errorf("N5NZZ DMR:\n got %+v\nwant %+v", n5[NxDMR], want)
	}
	want.Callsign = "t13" // both slots'
	if l3[NxDMR] != want {
		t.Errorf("L3 DMR:\n got %+v\nwant %+v", l3[NxDMR], want)
	}
	// Its other digital modes share one set of boxes, each on its own page.
	for k, page := range map[string]string{NxDStar: "DStar", NxYSF: "YSF", NxP25: "P25", NxNXDN: "NXDN", NxM17: "M17"} {
		want := NextionPage{Page: page, Caller: "t0", Dest: "t1", First: "t2", City: "t3", State: "t4", Country: "t5"}
		if n5[k] != want {
			t.Errorf("N5NZZ %s:\n got %+v\nwant %+v", k, n5[k], want)
		}
	}
	for _, k := range []string{NxAllStar, NxEchoLink, NxOther} {
		if n5[k] != l3[k] {
			t.Errorf("N5NZZ %s: %+v", k, n5[k])
		}
	}
}

// TestNextionTS1Boxes: on a duplex hat a TS1 call fills the TS1 boxes alone,
// and a call that moves to the other slot leaves nothing of the one before.
func TestNextionTS1Boxes(t *testing.T) {
	c := NextionConfig{Layout: LayoutN5NZZ}
	texts := func(p []nxCmd) (out []string) {
		for _, k := range p {
			out = append(out, k.Text)
		}
		return out
	}
	call := Call{Callsign: "N1CALL", First: "Pat", City: "Springfield", State: "Illinois", Country: "United States", CountryCode: "USA",
		TG: 91, TGName: "My net", Slot: 1, BothSlots: true, TX: true, Kind: NxDMR}
	ts1 := []string{`t0.txt="1 N N1CALL Pat"`, `t19.txt="Pat"`, `t20.txt="Springfield"`, `t21.txt="Illinois"`, `t10.txt="My net"`,
		`t200.txt="USA"`, `t22.txt="United States"`, `t1.txt="TG91"`, `t8.txt="N N1CALL Pat"`}
	if got := texts(nxCall(c, call).Cmds); !reflect.DeepEqual(got, ts1) {
		t.Errorf("TS1:\n got %q\nwant %q", got, ts1)
	}
	on2 := call
	on2.Slot = 2
	ts2 := []string{`t2.txt="2 N N1CALL Pat"`, `t14.txt="Pat"`, `t15.txt="Springfield"`, `t16.txt="Illinois"`, `t11.txt="My net"`,
		`t202.txt="USA"`, `t17.txt="United States"`, `t3.txt="TG91"`, `t9.txt="N N1CALL Pat"`}
	if got := texts(nxCall(c, on2).Cmds); !reflect.DeepEqual(got, ts2) {
		t.Errorf("TS2:\n got %q\nwant %q", got, ts2)
	}
	want := append(append([]string{`t0.txt="1 Listening"`}, ts2...), `t1.txt=""`, `t8.txt=""`, `t19.txt=""`, `t20.txt=""`, `t21.txt=""`,
		`t22.txt=""`, `t200.txt=""`, `t10.txt=""`)
	if got := texts(nxNextCall(c, &call, on2).Cmds); !reflect.DeepEqual(got, want) {
		t.Errorf("TS1 to TS2:\n got %q\nwant %q", got, want)
	}
	// A simplex hat's calls stay in the TS2 boxes.
	call.BothSlots = false
	if got := texts(nxCall(c, call).Cmds); !reflect.DeepEqual(got, ts2) {
		t.Errorf("simplex:\n got %q\nwant %q", got, ts2)
	}
}

// TestNextionSplitOnDMRPage: a call with OnDMRPage takes the DMR page's boxes
// of its timeslot, whatever its mode, and its "Listening" goes there too.
func TestNextionSplitOnDMRPage(t *testing.T) {
	c := NextionConfig{Layout: LayoutN5NZZ}
	texts := func(p nxPlan) (out []string) {
		for _, k := range p.Cmds {
			out = append(out, k.Text)
		}
		return out
	}
	m17 := Call{Callsign: "N0CALL", First: "Pat", City: "Springfield", State: "Illinois", Country: "United States", CountryCode: "USA",
		Dest: "M17-XXX C", TGName: "Club", Kind: NxM17, Slot: 1, BothSlots: true, OnDMRPage: true, TX: true}
	ts1 := []string{`t0.txt="1 N N0CALL Pat"`, `t19.txt="Pat"`, `t20.txt="Springfield"`, `t21.txt="Illinois"`, `t10.txt="Club"`,
		`t200.txt="USA"`, `t22.txt="United States"`, `t1.txt="M17-XXX C"`, `t8.txt="N N0CALL Pat"`}
	if p := nxCall(c, m17); p.Page != "DMR" || p.Act != 3 || p.End != 64 || !reflect.DeepEqual(texts(p), ts1) {
		t.Errorf("M17 on TS1: %s act %d end %d\n got %q\nwant %q", p.Page, p.Act, p.End, texts(p), ts1)
	}
	if nxModePage(c, m17) != "DMR" {
		t.Errorf("page %s", nxModePage(c, m17))
	}
	if p := nxHang(c, m17); p.Page != "DMR" || !reflect.DeepEqual(texts(p), []string{`t0.txt="1 Listening"`}) {
		t.Errorf("hang on %s: %q", p.Page, texts(p))
	}
	// A call of another mode on TS2 ends the one on TS1 and clears its boxes.
	p25 := Call{Callsign: "N1CALL", Dest: "10200", Kind: NxP25, Slot: 2, BothSlots: true, OnDMRPage: true}
	want := []string{`t0.txt="1 Listening"`, `t2.txt="2 R N1CALL"`, `t14.txt=""`, `t15.txt=""`, `t16.txt=""`, `t11.txt=""`, `t202.txt=""`,
		`t17.txt=""`, `t3.txt="TG10200"`, `t9.txt="R N1CALL"`, `t1.txt=""`, `t8.txt=""`, `t19.txt=""`, `t20.txt=""`, `t21.txt=""`,
		`t22.txt=""`, `t200.txt=""`, `t10.txt=""`}
	if p := nxNextCall(c, &m17, p25); p.Page != "DMR" || !reflect.DeepEqual(texts(p), want) {
		t.Errorf("P25 on TS2 after M17 on TS1, on %s:\n got %q\nwant %q", p.Page, texts(p), want)
	}
	// Without it the mode keeps its own page.
	m17.OnDMRPage = false
	if p := nxCall(c, m17); p.Page != "M17" {
		t.Errorf("not in Split: page %s", p.Page)
	}
}

// TestNextionSharedPage: a call of another mode on the page of the call
// before leaves nothing of it in the boxes its own row does not have.
func TestNextionSharedPage(t *testing.T) {
	c := NextionConfig{Layout: LayoutN5NZZ}
	ysf := Call{Callsign: "N0CALL", First: "Pat", City: "Springfield", State: "Illinois", Country: "United States", Dest: "AMERICA-LINK", Kind: NxYSF}
	texts := func(p nxPlan) (out []string) {
		for _, k := range p.Cmds {
			out = append(out, k.Text)
		}
		return out
	}
	p := nxNextCall(c, nil, ysf)
	want := []string{`t0.txt="R N0CALL"`, `t2.txt="Pat"`, `t3.txt="Springfield"`, `t4.txt="Illinois"`, `t5.txt="United States"`, `t1.txt="AMERICA-LINK"`}
	if got := texts(p); p.Page != "YSF" || !reflect.DeepEqual(got, want) {
		t.Errorf("YSF call on %s:\n got %q\nwant %q", p.Page, got, want)
	}
	other := Call{Callsign: "N1CALL", Mode: "Echo test", Kind: NxOther}
	want = []string{`t0.txt="R N1CALL"`, `t1.txt="Echo test"`, `t2.txt=""`, `t3.txt=""`, `t4.txt=""`, `t5.txt=""`}
	if got := texts(nxNextCall(c, &ysf, other)); !reflect.DeepEqual(got, want) {
		t.Errorf("other mode after YSF:\n got %q\nwant %q", got, want)
	}
	// Another page is empty when it opens: nothing to clear.
	p25 := Call{Callsign: "N1CALL", TG: 10200, Kind: NxP25}
	if got, want := texts(nxNextCall(c, &ysf, p25)), texts(nxCall(c, p25)); !reflect.DeepEqual(got, want) {
		t.Errorf("P25 after YSF:\n got %q\nwant %q", got, want)
	}
}

// TestNextionL3Family: L3 HS and N5NZZ are driven as L3: the status
// numbers, and the first name on the caller line.
func TestNextionL3Family(t *testing.T) {
	for _, l := range []string{LayoutL3, LayoutL3HS, LayoutN5NZZ} {
		if !IsL3(l) {
			t.Errorf("%s is not L3", l)
		}
		c := NextionConfig{Layout: l}
		p := nxCall(c, Call{Callsign: "N1CALL", First: "Pat", TG: 91, Slot: 2, TX: true})
		if p.Act != 3 || !nxHasKey(p.Cmds, "t2") || p.Cmds[0].Text != `t2.txt="2 N N1CALL Pat"` || p.Cmds[0].Act != 70 {
			t.Errorf("%s call: %+v", l, p)
		}
	}
	for _, l := range []string{LayoutStandard, LayoutL2, ""} {
		if IsL3(l) {
			t.Errorf("%q is L3", l)
		}
	}
}

// TestNextionPageCheck: the names go into the instructions as they are.
func TestNextionPageCheck(t *testing.T) {
	for k, p := range DefaultNextionPages {
		if err := p.Check(k); err != nil {
			t.Errorf("default %s: %v", k, err)
		}
	}
	if len(DefaultNextionPages) != len(NextionMapModes) {
		t.Errorf("%d defaults for %d modes", len(DefaultNextionPages), len(NextionMapModes))
	}
	bad := map[string]NextionPage{
		"dstar2":   {Page: "DStar", Caller: "t0"},
		"ysf":      {Caller: "t0"},
		"p25":      {Page: "P25"},
		"nxdn":     {Page: "NX DN", Caller: "t0"},
		"m17":      {Page: "M17", Caller: `t0.txt="x"`},
		"allstar":  {Page: "ASL", Caller: "0t"},
		"echolink": {Page: "ECL", Caller: "t0", Dest: "t0"},
		"other":    {Page: "YSF", Caller: "t0", Caller1: "t3"},
		"dmr":      {Page: "DMR", Caller: "t2", Dest1: "t1"},
	}
	for k, p := range bad {
		if err := p.Check(k); err == nil {
			t.Errorf("%s %+v: no error", k, p)
		}
	}
	if err := (NextionPage{Page: strings.Repeat("p", 30), Caller: "t0"}).Check(NxYSF); err == nil {
		t.Error("a 30 character page is taken")
	}
	if err := (NextionPage{Page: "9", Caller: "t_0", Name: "name1"}).Check(NxYSF); err != nil {
		t.Errorf("page 9: %v", err)
	}
	for _, p := range []NextionPage{
		{Page: "YSF", Caller: "t0", Alias: "t0"},
		{Page: "YSF", Caller: "t0", First1: "t9"},
		{Page: "YSF", Caller: "t0", Caller1: "t8", City1: "t9"},
		{Page: "YSF", Caller: "t0", Country: "t1", CountryCode: "t1"},
		{Page: "YSF", Caller: "t0", TGName: "t 1"},
	} {
		if err := p.Check(NxYSF); err == nil {
			t.Errorf("ysf %+v: no error", p)
		}
	}
	if err := (NextionPage{Page: "YSF", Caller: "t0", Alias: "t9"}).Check(NxYSF); err != nil {
		t.Errorf("a talker alias box on YSF: %v", err)
	}
	if err := (NextionPage{Page: "DMR", Caller: "t2", Alias1: "t8"}).Check(NxDMR); err == nil {
		t.Error("a TS1 alias with no TS1 caller is taken")
	}
	if err := (NextionPage{Page: "DMR", Caller: "t2", TGName1: "t10"}).Check(NxDMR); err == nil {
		t.Error("a TS1 talk group name with no TS1 caller is taken")
	}
}
