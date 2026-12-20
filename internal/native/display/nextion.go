package display

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Nextion screens: a serial TFT that runs a layout the user flashed. The
// protocol is plain text: an instruction such as `t0.txt="N0CALL"` followed by
// three 0xFF bytes. Pages are named (MMDVM, DStar, DMR, YSF, P25, NXDN), text
// boxes are t0, t1, and so on. A layout is fixed by its designer, so the page
// and box names below are the ones the common layouts use (the Nextion layout
// folders in the github.com/g4klx/MMDVM-Display repository); the code that
// sends them is written here.

// Layouts.
const (
	// LayoutStandard is the basic layout.
	LayoutStandard = "standard"
	// LayoutL2 is the L2 layout: the same boxes, and boxes for the talker
	// alias (the caller's name) on the DMR page, with its own color and font.
	LayoutL2 = "l2"
	// LayoutL3 is the L3 layout for DIY screens: the same boxes and the alias
	// box, and the screen's own script is run after each change: a status
	// number is stored in MMDVM.status and a touch press of the hidden button
	// S0 is clicked.
	LayoutL3 = "l3"
)

// NextionLayouts are the layouts understood.
var NextionLayouts = []string{LayoutStandard, LayoutL2, LayoutL3}

// NextionBauds are the speeds a Nextion screen is set to.
var NextionBauds = []int{2400, 4800, 9600, 19200, 38400, 57600, 115200}

// PortModem names the hat's own serial port, reached through the MMDVM driver.
const PortModem = "modem"

// DefaultNextionBaud is the speed a screen leaves the factory with.
const DefaultNextionBaud = 9600

// NextionConfig is a Nextion screen, resolved.
type NextionConfig struct {
	// Port is PortModem or a device such as /dev/ttyAMA0.
	Port string
	Baud int
	// Layout is one of NextionLayouts.
	Layout string
	// Brightness and IdleBrightness are 0 to 100 (the dim instruction): the
	// first while a call is shown, the second while idle.
	Brightness     int
	IdleBrightness int
	// Clock shows the date and time on the idle page.
	Clock bool
	// Hang is how long a call's page shows "Listening" after the call,
	// before the idle page (DefaultNextionHang when 0).
	Hang time.Duration
	// Pages is the owner's map of the modes' pages and boxes, by mode key
	// (see NextionMapModes); a mode not in it takes DefaultNextionPages.
	Pages map[string]NextionPage
}

// Command ends: three 0xFF bytes.
var nxEnd = []byte{0xFF, 0xFF, 0xFF}

// nxCmd is one instruction for the screen. Key names the field it sets, so a
// field is sent again only when its text changed. Act is the status number the
// L3 layout wants after it (0: none).
type nxCmd struct {
	Key  string
	Text string
	Act  int
}

// nxPlan is what a screen should show: a page and the instructions that fill it.
type nxPlan struct {
	Page string
	// Act is the L3 layout's status number for the page itself.
	Act int
	// End is the L3 status number for the end of the call this page shows,
	// sent when the screen leaves the page (0: none).
	End int
	// Close is the L3 status number for the end of the call, sent once before
	// Cmds when the call's page shows that it ended (0: none). The page then
	// has no End: it was told.
	Close int
	Cmds  []nxCmd
}

// nxText makes s safe inside quotes: the quote, the backslash, control bytes
// and 0xFF (three of which would end the instruction) are dropped. It is cut
// to max characters.
func nxText(s string, max int) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		if r == '"' || r == '\\' || r < 0x20 || r == 0x7f || r == 0xFFFD {
			continue
		}
		if n >= max {
			break
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

func nxSet(key, text string, act int) nxCmd {
	return nxCmd{Key: key, Text: fmt.Sprintf(`%s.txt="%s"`, key, text), Act: act}
}

// nxProp sets a numeric property of a box, such as t8.font=3.
func nxProp(key string, val int) nxCmd {
	return nxCmd{Key: key, Text: fmt.Sprintf("%s=%d", key, val)}
}

func (c NextionConfig) l3() bool { return c.Layout == LayoutL3 }

// hasAlias is true when the layout has boxes (t8 and t9) for the talker alias
// of a DMR call.
func (c NextionConfig) hasAlias() bool { return c.Layout == LayoutL2 || c.Layout == LayoutL3 }

func (c NextionConfig) clockText(now time.Time) string {
	if !c.Clock {
		return ""
	}
	return now.Format("2006-01-02 15:04")
}

// nxIdle is the idle page (MMDVM): the clock, the status, the callsign, the
// address and the radio's fields. The layout has no box for the mode, so it
// goes in the box for the place (t31).
func nxIdle(c NextionConfig, s Snapshot, now time.Time) nxPlan {
	mode := nxIdleMode(s.Mode, s.TG)
	ip := s.IP
	if ip == "" {
		ip = "(ip unknown)"
	}
	// The clock comes with the page: a layout shows a start-up text in it
	// until it does.
	p := nxPlan{Page: "MMDVM", Act: 1, Cmds: []nxCmd{
		nxSet("t2", c.clockText(now), 0),
		nxSet("t1", nxText(orDash(s.Status), 20), 11),
		nxSet("t0", nxText(orDash(s.Callsign), 12), 0),
	}}
	if c.l3() {
		p.Cmds = append(p.Cmds, nxSet("t4", nxText(orDash(s.Callsign), 12), 0), nxSet("t5", "", 17))
	} else {
		p.Cmds = append(p.Cmds, nxSet("t20", "?", 17))
	}
	p.Cmds = append(p.Cmds,
		nxSet("t3", nxText(ip, 20), 16),
		nxSet("t21", "?", 0), nxSet("t22", "?", 0), nxProp("cpuload.val", 0),
		nxSet("t30", "?", 20), nxSet("t32", "?", 21),
		nxSet("t31", mode, 23))
	return p
}

// nxPlaceLen is how many characters the layouts' t31 box (the place, where
// the mode goes) shows: the rest is cut off on the screen.
const nxPlaceLen = 20

// nxIdleMode is the idle page's mode line, "BrandMeister TG 91", in
// nxPlaceLen characters. The talk group is kept whole: a line too long has
// BrandMeister as "BM" ("BM TG 313136"), and any other mode name is cut.
func nxIdleMode(mode string, tg int) string {
	if mode == "" {
		mode = "No mode"
	}
	if tg <= 0 {
		return nxText(mode, nxPlaceLen)
	}
	suffix := fmt.Sprintf(" TG %d", tg)
	room := nxPlaceLen - len(suffix)
	name := nxText(mode, 64)
	if n := len([]rune(name)); n > room && name == "BrandMeister" {
		name = "BM"
	}
	name = strings.TrimSpace(nxText(name, room))
	return name + suffix
}

// nxTest is the page the test button shows.
func nxTest(c NextionConfig, s Snapshot, now time.Time) nxPlan {
	p := nxIdle(c, s, now)
	for i := range p.Cmds {
		switch p.Cmds[i].Key {
		case "t0":
			p.Cmds[i] = nxSet("t0", "nodespot", 0)
		case "t1":
			p.Cmds[i] = nxSet("t1", "Display test", 11)
		case "t31":
			p.Cmds[i] = nxSet("t31", nxText(fmt.Sprintf("%s %d baud", c.Layout, c.Baud), 24), 23)
		}
	}
	return p
}

// nxAlias sets the box for the talker alias, "N alias" as MMDVMHost sends it
// (dir is "N" or "R"; a layout strips the first two characters). The L2
// layout also wants its color, green, and a smaller font for a long alias,
// by the length of the bare alias, as MMDVMHost does.
func nxAlias(c NextionConfig, key, dir, alias string, act int) []nxCmd {
	var out []nxCmd
	if c.Layout == LayoutL2 {
		font := 4
		switch n := len([]rune(alias)); {
		case n > 20:
			font = 1
		case n > 16:
			font = 2
		case n > 12:
			font = 3
		}
		out = append(out, nxProp(key+".pco", 1024), nxProp(key+".font", font))
	}
	return append(out, nxSet(key, dir+" "+alias, act))
}

// nxCall is a call, on its mode's page of the map. DMR has a pair of boxes
// for each slot (t0 and t1 for slot 1, t2 and t3 for slot 2).
func nxCall(c NextionConfig, call Call) nxPlan {
	dir := "R" // from our radio
	if call.TX {
		dir = "N" // from the network
	}
	who := nxText(orDash(call.Callsign), 10)
	name := nxText(call.Name, 24)
	kind := nxKind(call)
	m := c.page(kind)
	if kind == NxDMR {
		return nxDMRCall(c, m, call, dir, who)
	}
	st, stock := nxStockPages[m.Page]
	p := nxPlan{Page: m.Page, Act: st.Act, End: st.End}
	set := func(box, text string) {
		if box != "" {
			p.Cmds = append(p.Cmds, nxSet(box, text, st.Boxes[box]))
		}
	}
	set(m.Caller, dir+" "+who)
	if stock && m.Page == "NXDN" && c.l3() {
		// The caller's details, callsign and name.
		p.Cmds = append(p.Cmds, nxSet("t18", who, 0), nxSet("t19", name, 68))
	}
	set(m.Title, nxText(call.Mode, 16))
	set(m.Dest, nxDest(kind, call))
	set(m.Name, name)
	// The page's other boxes are cleared, as MMDVMHost clears them.
	for _, box := range st.Clear {
		if !nxHasKey(p.Cmds, box) {
			set(box, "")
		}
	}
	return p
}

// nxDest is the destination line: "TG91" for a talk group.
func nxDest(kind string, call Call) string {
	if call.TG > 0 {
		return fmt.Sprintf("TG%d", call.TG)
	}
	d := strings.TrimSpace(call.Dest)
	switch kind {
	case NxDMR:
		return ""
	case NxP25, NxNXDN:
		if _, err := strconv.ParseUint(d, 10, 32); err == nil {
			return "TG" + d
		}
	}
	return nxText(d, 20)
}

func nxHasKey(cmds []nxCmd, key string) bool {
	for _, k := range cmds {
		if k.Key == key {
			return true
		}
	}
	return false
}

// nxDMRCall is a DMR call on m, the DMR row of the map. The DMR page's
// own boxes (the talker alias, the L3 caller details) are written only on
// the page named DMR.
func nxDMRCall(c NextionConfig, m NextionPage, call Call, dir, who string) nxPlan {
	stock := m.Page == "DMR"
	tg := nxDest(NxDMR, call)
	// The slot's caller line is "2 N CALL". The other slot is left as it
	// is: "Listening" is written only when a call ended (nxHang), as the
	// screen's own script may act on it.
	slot := nxSlot(c, call)
	who1, tg1 := nxDMRBoxes(m, slot)
	al1, act := "t8", [4]int{62, 65, 63, 64}
	if slot == 2 {
		al1, act = "t9", [4]int{70, 73, 71, 72}
	}
	if !stock {
		act = [4]int{}
	}
	p := nxPlan{Page: m.Page, End: act[3]}
	if stock {
		p.Act = 3
	}
	if stock && c.Layout == LayoutL2 {
		p.Cmds = append(p.Cmds, nxProp(who1+".pco", 0), nxProp(who1+".font", 4))
	}
	line := fmt.Sprintf("%d %s %s", slot, dir, who)
	if first := nxFirst(call); c.l3() && first != "" {
		line += " " + nxText(first, 12) // "2 N N0CALL Pat"
	}
	p.Cmds = append(p.Cmds, nxSet(who1, line, act[0]))
	if stock && c.l3() {
		p.Cmds = append(p.Cmds, nxDetails(call, slot, who)...)
	}
	if tg1 != "" {
		p.Cmds = append(p.Cmds, nxSet(tg1, tg, act[1]))
	}
	if m.Name != "" {
		p.Cmds = append(p.Cmds, nxSet(m.Name, nxText(call.Name, 24), 0))
	}
	if m.Title != "" {
		p.Cmds = append(p.Cmds, nxSet(m.Title, nxText(call.Mode, 16), 0))
	}
	if stock && c.hasAlias() {
		// The talker alias box. Its text is "N <alias>" (or "R "), as
		// MMDVMHost sends it: a layout strips the first two characters.
		// nodespot does not decode the alias the caller's radio sends, so
		// the alias is the callsign and the caller's first name when known.
		// The layout's own last heard line for the alias is taken from this
		// box at "Listening".
		alias := who
		if first := nxText(nxFirst(call), 12); first != "" {
			alias += " " + first
		}
		p.Cmds = append(p.Cmds, nxAlias(c, al1, dir, alias, act[2])...)
	}
	return p
}

// nxDMRBoxes are the caller and talk group boxes of slot on the DMR row m.
func nxDMRBoxes(m NextionPage, slot int) (who, tg string) {
	if slot == 1 {
		return m.Caller1, m.Dest1
	}
	return m.Caller, m.Dest
}

// nxSlot is the timeslot whose boxes a DMR call takes. A call takes the boxes
// of TS1 only when it is on TS1 of a hat with both timeslots: a simplex hat
// (and a node without a hat) is on TS2, as hotspot software shows it. A map
// with no TS1 boxes shows every call in the TS2 boxes.
func nxSlot(c NextionConfig, call Call) int {
	if call.Slot == 1 && call.BothSlots && c.page(NxDMR).Caller1 != "" {
		return 1
	}
	return 2
}

// nxHang is what the screen shows for a moment after a call ended (the
// hang): the call's page with "Listening" in its caller box. The other
// boxes keep the call: MMDVMHost clears them after the "Listening", but the
// layout's own script takes its last heard line from them at "Listening",
// and the idle page that follows the hang clears them anyway. For DMR
// the L3 layout first gets the call-end status (Close); on the other pages
// it is the "Listening" status.
func nxHang(c NextionConfig, call Call) nxPlan {
	kind := nxKind(call)
	m := c.page(kind)
	if kind != NxDMR {
		st := nxStockPages[m.Page]
		return nxPlan{Page: m.Page, Act: st.Act, Cmds: []nxCmd{nxSet(m.Caller, "Listening", st.End)}}
	}
	stock := m.Page == "DMR"
	slot := nxSlot(c, call)
	who, _ := nxDMRBoxes(m, slot)
	end, listen := 72, 69
	if slot == 1 {
		end, listen = 64, 61
	}
	p := nxPlan{Page: m.Page}
	if stock {
		p.Act, p.Close = 3, end
	} else {
		listen = 0
	}
	if stock && c.Layout == LayoutL2 {
		p.Cmds = append(p.Cmds, nxProp(who+".pco", 0), nxProp(who+".font", 4))
	}
	p.Cmds = append(p.Cmds, nxSet(who, fmt.Sprintf("%d Listening", slot), listen))
	return p
}

// nxClearSlot clears the talk group and alias boxes of a DMR slot whose call
// ended while the page stays (the other slot took it).
func nxClearSlot(c NextionConfig, slot int) []nxCmd {
	m := c.page(NxDMR)
	_, tg := nxDMRBoxes(m, slot)
	al := "t9"
	if slot == 1 {
		al = "t8"
	}
	var out []nxCmd
	if tg != "" {
		out = append(out, nxSet(tg, "", 0))
	}
	if m.Page == "DMR" && c.hasAlias() {
		out = append(out, nxSet(al, "", 0))
	}
	return out
}

// nxNextCall is the plan for call when prev is the call on the screen (nil
// when none). On a hat with both timeslots the shown call can move to the
// other slot's boxes without a pause: the call in the old boxes ended, so
// they get its hang first, and their talk group and alias boxes are
// cleared after the new call is written (the "Listening" has been acted on
// by then), as the page does not change.
func nxNextCall(c NextionConfig, prev *Call, call Call) nxPlan {
	p := nxCall(c, call)
	if prev == nil || nxKind(call) != NxDMR || nxKind(*prev) != NxDMR || nxSlot(c, *prev) == nxSlot(c, call) {
		return p
	}
	h := nxHang(c, *prev)
	p.Close = h.Close
	p.Cmds = append(append(h.Cmds, p.Cmds...), nxClearSlot(c, nxSlot(c, *prev))...)
	return p
}

// nxFresh is sent without the fields of call's own boxes, so a call that
// follows a hang on the same page writes them all again, as MMDVMHost writes
// every call: the layout's script may have cleared some at "Listening" (the
// flag code clears the talk group and country boxes). The rest stays known,
// so the old slot's "Listening" is not written twice.
func nxFresh(c NextionConfig, call Call, sent map[string]string) map[string]string {
	if sent == nil {
		return nil
	}
	out := make(map[string]string, len(sent))
	for k, v := range sent {
		out[k] = v
	}
	for _, k := range nxCall(c, call).Cmds {
		delete(out, k.Key)
	}
	return out
}

// nxFirst is the caller's first name: the list's, or the first word of the
// name the network sent.
func nxFirst(call Call) string {
	if call.First != "" {
		return call.First
	}
	if f := strings.Fields(call.Name); len(f) > 0 {
		return f[0]
	}
	return ""
}

// nxDetails fills the L3 layout's boxes for the caller of a DMR call on slot:
// t13 callsign, t14 first name (t19 on TS1), t15 city, t16 state, t17
// country, t202 the country's short code, and t11 the talk group's name.
// With no city, state or country known, t15 has the place as the network
// sent it.
func nxDetails(call Call, slot int, who string) []nxCmd {
	nameBox := "t14"
	if slot == 1 {
		nameBox = "t19"
	}
	city, state, country := call.City, call.State, call.Country
	if city == "" && state == "" && country == "" {
		city = call.Place
	}
	return []nxCmd{
		nxSet("t13", who, 0), nxSet(nameBox, nxText(nxFirst(call), 16), 0),
		nxSet("t15", nxText(city, 24), 0), nxSet("t16", nxText(state, 24), 0),
		nxSet("t11", nxText(call.TGName, 24), 0), nxSet("t202", nxText(call.CountryCode, 3), 0),
		nxSet("t17", nxText(country, 24), 78),
	}
}

// nxAct is the L3 layout's pair of instructions after a change.
func nxAct(n int) []string {
	return []string{fmt.Sprintf("MMDVM.status.val=%d", n), "click S0,1"}
}

// nxEndKey keeps the call end status of the page the screen is on, among the
// fields sent, and nxCloseKey the Close status sent last.
const (
	nxEndKey   = "\x00end"
	nxCloseKey = "\x00close"
)

// nxBuild turns the plan into instructions, given what the screen already
// shows: the page it is on ("" when unknown) and the text of each field. dim
// is the brightness to set, or -1 to leave it. It returns the instructions
// in order and the state after them.
func nxBuild(c NextionConfig, p nxPlan, dim int, page string, sent map[string]string) (cmds []string, newPage string, newSent map[string]string) {
	newSent = sent
	if page != p.Page || newSent == nil {
		// Leaving a call page: the L3 layout is told the call ended, while the
		// page still holds it.
		if c.l3() && page != "" && newSent != nil {
			if end, _ := strconv.Atoi(newSent[nxEndKey]); end > 0 {
				cmds = append(cmds, nxAct(end)...)
			}
		}
		newSent = map[string]string{}
		cmds = append(cmds, "page "+p.Page)
		if c.l3() && p.Act > 0 {
			cmds = append(cmds, nxAct(p.Act)...)
		}
	}
	newSent[nxEndKey] = strconv.Itoa(p.End)
	if p.Close > 0 {
		// The call on this page ended: the L3 layout is told once, before
		// the "Listening".
		if k := strconv.Itoa(p.Close); newSent[nxCloseKey] != k {
			newSent[nxCloseKey] = k
			if c.l3() {
				cmds = append(cmds, nxAct(p.Close)...)
			}
		}
	} else {
		delete(newSent, nxCloseKey)
	}
	if dim >= 0 {
		if d := fmt.Sprintf("dim=%d", dim); newSent["dim"] != d {
			cmds = append(cmds, d)
			newSent["dim"] = d
		}
	}
	for _, k := range p.Cmds {
		if newSent[k.Key] == k.Text {
			continue
		}
		newSent[k.Key] = k.Text
		cmds = append(cmds, k.Text)
		if c.l3() && k.Act > 0 {
			cmds = append(cmds, nxAct(k.Act)...)
		}
	}
	return cmds, p.Page, newSent
}

// maxBatch is the most bytes written at once: well inside the buffers of the
// screen, and of a modem that passes them on.
const maxBatch = 100

// nxPack joins instructions with their ends into writes of at most maxBatch
// bytes, never splitting an instruction.
func nxPack(cmds []string) [][]byte {
	var out [][]byte
	var cur []byte
	for _, c := range cmds {
		b := append([]byte(c), nxEnd...)
		if len(cur) > 0 && len(cur)+len(b) > maxBatch {
			out = append(out, cur)
			cur = nil
		}
		cur = append(cur, b...)
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out
}

// nxReader takes what the screen sends (touch events and replies, each ending
// in three 0xFF bytes) and drops it. The buffer is bounded, so a screen that
// never ends a message cannot grow it.
type nxReader struct {
	buf []byte
	// Messages counts the complete messages seen.
	Messages int
}

const nxReplyMax = 250

func (r *nxReader) feed(p []byte) {
	for _, b := range p {
		r.buf = append(r.buf, b)
		if n := len(r.buf); n >= 3 && r.buf[n-1] == 0xFF && r.buf[n-2] == 0xFF && r.buf[n-3] == 0xFF {
			r.buf = r.buf[:0]
			r.Messages++
			continue
		}
		if len(r.buf) > nxReplyMax {
			r.buf = r.buf[:0]
		}
	}
}
