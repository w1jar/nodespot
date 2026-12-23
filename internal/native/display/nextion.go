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

// Layouts, named as Pi-Star names them (its ScreenLayout setting).
const (
	// LayoutStandard is G4KLX's layout, MMDVMHost's own.
	LayoutStandard = "standard"
	// LayoutL2 is ON7LDS's L2 layout: the same boxes, and boxes for the
	// talker alias (the caller's name) on the DMR page, with its own color
	// and font.
	LayoutL2 = "l2"
	// LayoutL3 is ON7LDS's L3 layout, which most DIY screens are made for:
	// the same boxes, the alias box and the caller's details, and the
	// screen's own script is run after each change: a status number is
	// stored in MMDVM.status and a touch press of the hidden button S0 is
	// clicked.
	LayoutL3 = "l3"
	// LayoutL3HS is ON7LDS's L3 layout at 115200 baud (Pi-Star's "L3 HS"):
	// the screen is driven as L3, and its port is always at
	// NextionL3HSBaud, whatever baud is set.
	LayoutL3HS = "l3hs"
	// LayoutN5NZZ is N5NZZ's screen, an L3 layout: driven as L3, with its
	// own default boxes (see DefaultNextionPagesFor).
	LayoutN5NZZ = "n5nzz"
)

// NextionLayouts are the layouts understood.
var NextionLayouts = []string{LayoutStandard, LayoutL2, LayoutL3, LayoutL3HS, LayoutN5NZZ}

// NextionL3HSBaud is the speed of the L3 HS layout.
const NextionL3HSBaud = 115200

// IsL3 reports whether layout is driven as ON7LDS's L3: L3, L3 HS and the
// layouts made for L3.
func IsL3(layout string) bool {
	return layout == LayoutL3 || layout == LayoutL3HS || layout == LayoutN5NZZ
}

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
	// (see NextionMapModes); a mode not in it takes the layout's default (DefaultNextionPagesFor).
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

// nxMaxText is the most characters any box is sent. Each layout's box cuts
// the text at its own length (its txt_maxl, set in the layout file), so
// nodespot does not cut it shorter: a layout with a longer or two-line box
// shows the whole text. The cap only keeps an instruction well inside the
// screen's serial buffer.
const nxMaxText = 64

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

func (c NextionConfig) l3() bool { return IsL3(c.Layout) }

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
		nxSet("t1", nxText(orDash(s.Status), nxMaxText), 11),
		nxSet("t0", nxText(orDash(s.Callsign), nxMaxText), 0),
	}}
	if c.l3() {
		p.Cmds = append(p.Cmds, nxSet("t4", nxText(orDash(s.Callsign), nxMaxText), 0), nxSet("t5", "", 17))
	} else {
		p.Cmds = append(p.Cmds, nxSet("t20", "?", 17))
	}
	p.Cmds = append(p.Cmds,
		nxSet("t3", nxText(ip, nxMaxText), 16),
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
	name := nxText(mode, nxMaxText)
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
			p.Cmds[i] = nxSet("t31", nxText(fmt.Sprintf("%s %d baud", c.Layout, c.Baud), nxMaxText), 23)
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
	who := nxText(orDash(call.Callsign), nxMaxText)
	kind := nxKind(call)
	m := c.page(kind)
	if kind == NxDMR {
		return nxDMRCall(c, m, call, dir, who)
	}
	st := nxStockPages[m.Page]
	p := nxPlan{Page: m.Page, Act: st.Act, End: st.End}
	p.Cmds = nxFields(c, m, call, kind, dir, dir+" "+who, 2, func(_, box string) int { return st.Boxes[box] })
	// The page's other boxes are cleared, as MMDVMHost clears them.
	for _, box := range st.Clear {
		if !nxHasKey(p.Cmds, box) {
			p.Cmds = append(p.Cmds, nxSet(box, "", st.Boxes[box]))
		}
	}
	return p
}

// nxFields writes call into the boxes of the row m: line in the caller box,
// then the rest in the order MMDVMHost writes the L3 layout's DMR and NXDN
// pages. A DMR call on slot 1 takes the row's TS1 boxes. act is the L3
// status after a field's box (by the field's key in the settings), 0 for
// none. Every box of the row is written, empty when the field is not known,
// so nothing of the call before stays.
func nxFields(c NextionConfig, m NextionPage, call Call, kind, dir, line string, slot int, act func(field, box string) int) []nxCmd {
	caller, first, dest, alias := m.Caller, m.First, m.Dest, m.Alias
	if slot == 1 {
		caller, first, dest, alias = m.Caller1, m.First1, m.Dest1, m.Alias1
	}
	city, state, country := call.City, call.State, call.Country
	if city == "" && state == "" && country == "" && m.Place == "" {
		city = call.Place
	}
	who := nxText(orDash(call.Callsign), nxMaxText)
	var out []nxCmd
	for _, f := range []struct{ field, box, text string }{
		{"caller", caller, line},
		{"callsign", m.Callsign, who},
		{"name", m.Name, nxText(call.Name, nxMaxText)},
		{"first", first, nxText(nxFirst(call), nxMaxText)},
		{"city", m.City, nxText(city, nxMaxText)},
		{"state", m.State, nxText(state, nxMaxText)},
		{"tgName", m.TGName, nxText(call.TGName, nxMaxText)},
		{"countryCode", m.CountryCode, nxText(call.CountryCode, 3)},
		{"country", m.Country, nxText(country, nxMaxText)},
		{"place", m.Place, nxText(call.Place, nxMaxText)},
		{"mode", m.Mode, nxText(call.Mode, nxMaxText)},
		{"dest", dest, nxDest(kind, call)},
	} {
		if f.box != "" {
			out = append(out, nxSet(f.box, f.text, act(f.field, f.box)))
		}
	}
	if alias != "" {
		// The talker alias box. Its text is "N <alias>" (or "R "), as
		// MMDVMHost sends it: a layout strips the first two characters.
		// nodespot does not decode the alias the caller's radio sends, so
		// the alias is the callsign and the caller's first name when known.
		// The layout's own last heard line for the alias is taken from this
		// box at "Listening".
		text := who
		if f := nxText(nxFirst(call), nxMaxText); f != "" {
			text += " " + f
		}
		if kind != NxDMR {
			// Another mode's page: the same text, without the DMR box's
			// color and font, which MMDVMHost sets only on DMR.
			out = append(out, nxSet(alias, dir+" "+text, act("alias", alias)))
		} else {
			out = append(out, nxAlias(c, alias, dir, text, act("alias", alias))...)
		}
	}
	return out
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
	return nxText(d, nxMaxText)
}

func nxHasKey(cmds []nxCmd, key string) bool {
	for _, k := range cmds {
		if k.Key == key {
			return true
		}
	}
	return false
}

// nxDMRCall is a DMR call on m, the DMR row of the map. The L3 layout's
// status numbers, and the L2 layout's color of the caller line, are sent
// only on the page named DMR.
func nxDMRCall(c NextionConfig, m NextionPage, call Call, dir, who string) nxPlan {
	stock := m.Page == "DMR"
	// The slot's caller line is "2 N CALL". The other slot is left as it
	// is: "Listening" is written only when a call ended (nxHang), as the
	// screen's own script may act on it.
	slot := nxSlot(c, call)
	who1, _ := nxDMRBoxes(m, slot)
	act := map[string]int{"caller": 70, "dest": 73, "alias": 71, "country": 78}
	end := 72
	if slot == 1 {
		act = map[string]int{"caller": 62, "dest": 65, "alias": 63, "country": 78}
		end = 64
	}
	p := nxPlan{Page: m.Page}
	if stock {
		p.Act, p.End = 3, end
	} else {
		act = nil
	}
	if stock && c.Layout == LayoutL2 {
		p.Cmds = append(p.Cmds, nxProp(who1+".pco", 0), nxProp(who1+".font", 4))
	}
	line := fmt.Sprintf("%d %s %s", slot, dir, who)
	if first := nxFirst(call); c.l3() && first != "" {
		line += " " + nxText(first, nxMaxText) // "2 N N0CALL Pat"
	}
	p.Cmds = append(p.Cmds, nxFields(c, m, call, NxDMR, dir, line, slot, func(field, _ string) int { return act[field] })...)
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
	tg, al := m.Dest, m.Alias
	if slot == 1 {
		tg, al = m.Dest1, m.Alias1
	}
	var out []nxCmd
	for _, box := range []string{tg, al} {
		if box != "" {
			out = append(out, nxSet(box, "", 0))
		}
	}
	return out
}

// nxNextCall is the plan for call when prev is the call on the screen (nil
// when none). On a hat with both timeslots the shown call can move to the
// other slot's boxes without a pause: the call in the old boxes ended, so
// they get its hang first, and their talk group and alias boxes are
// cleared after the new call is written (the "Listening" has been acted on
// by then), as the page does not change. A call of another mode on the same
// page clears the boxes only the old mode's row has.
func nxNextCall(c NextionConfig, prev *Call, call Call) nxPlan {
	p := nxCall(c, call)
	if prev != nil && nxKind(*prev) != nxKind(call) {
		if m := c.page(nxKind(*prev)); m.Page == p.Page {
			for _, f := range m.fields() {
				if f.box != "" && !nxHasKey(p.Cmds, f.box) {
					p.Cmds = append(p.Cmds, nxSet(f.box, "", 0))
				}
			}
		}
		return p
	}
	if prev == nil || nxKind(call) != NxDMR || nxSlot(c, *prev) == nxSlot(c, call) {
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
// name the network sent (not of a station's name, see Call.Station).
func nxFirst(call Call) string {
	if call.First != "" {
		return call.First
	}
	if call.Station {
		return "" // a node's or link's name: its first word is no first name
	}
	if f := strings.Fields(call.Name); len(f) > 0 {
		return f[0]
	}
	return ""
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
