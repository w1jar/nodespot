package display

import (
	"fmt"
	"time"
)

// Call is the call on air, as the screens show it.
type Call struct {
	Callsign string
	Name     string
	// Place is where the caller is ("City, ST"); empty when unknown.
	Place string
	// TG is the talk group, 0 when the mode has none.
	TG   int
	Slot int // 0 when the mode has no slots
	// TX is true for a call from the network to the radio (we transmit),
	// false for a call from the radio to the network (we receive).
	TX bool
	// Analog is true when the node has an analog radio, which plays D-Star
	// calls too; no other radio does.
	Analog bool
	Since  time.Time
	Mode   string
	// Kind is the mode's key in the Nextion map (NextionMapModes); "" leaves
	// it to the title in Mode.
	Kind string
	// Dest is where the call goes: a talk group, node or reflector, "" when
	// unknown.
	Dest string
	// First is the caller's first name, and City, State and Country where
	// they are, each "" when unknown (the Nextion L3 layout has a box for
	// each). CountryCode is the country's ISO 3166-1 alpha-3 code ("USA").
	First, City, State, Country, CountryCode string
	// Station is set when Name is a station's, not a person's: an AllStar
	// node's listing or link name, an EchoLink link or conference. No first
	// name is taken from it.
	Station bool
	// TGName is the name of Dest (or TG): the owner's favorite's, else the
	// one of the talkgroup or host lists; "" when unknown.
	TGName string
	// BothSlots is set when the radio is a DMR hat on both timeslots: Slot
	// is then the timeslot on the air. A simplex hat's DMR calls are on TS2.
	BothSlots bool
	// OnDMRPage puts a call of any mode on the Nextion's DMR page, in the
	// boxes of Slot (Split, see Config.SplitOnDMRPage).
	OnDMRPage bool
}

// Snapshot is what the screens draw: the node at one moment.
type Snapshot struct {
	Callsign string
	// Mode is the active mode's name and TG the DMR talk group when known.
	Mode string
	TG   int
	IP   string
	// Status is the line at the bottom of the idle screen: "Listening",
	// "No network" and so on.
	Status string
	Call   *Call // nil when idle
}

// Idle draws the idle screen: callsign and clock on top, then mode, IP and a
// status bar.
func Idle(f *Frame, s Snapshot, now time.Time) {
	f.Clear()
	// Eight characters at 2x leave room for the clock on the right.
	call := Fit(orDash(s.Callsign), 8)
	f.Text(0, 0, call, 2, true)
	clock := now.Format("15:04")
	f.Text(Width-TextWidth(clock, 1), 0, clock, 1, true)
	f.Fill(0, 18, Width, 1, true)
	mode := orDash(s.Mode)
	if s.TG > 0 {
		mode += fmt.Sprintf(" TG %d", s.TG)
	}
	f.Text(0, 24, Fit(mode, 21), 1, true)
	f.Text(0, 36, Fit(s.IP, 21), 1, true)
	// Status bar: light text on a solid bar.
	f.Fill(0, 52, Width, 12, true)
	f.Text(3, 54, Fit(s.Status, 20), 1, false)
}

// CallScreen draws a call: direction, TG and slot, and the elapsed seconds on
// a bar on top, then the callsign large, the name, the place and the mode.
func CallScreen(f *Frame, c Call, now time.Time) {
	f.Clear()
	f.Fill(0, 0, Width, 11, true)
	dir := "RX"
	switch {
	case c.TX && c.Kind == NxDStar && !c.Analog:
		dir = "Call" // in the browser only, not transmitted
	case c.TX:
		dir = "TX"
	}
	head := dir
	if c.TG > 0 {
		head += fmt.Sprintf(" TG %d", c.TG)
	}
	if c.Slot > 0 {
		head += fmt.Sprintf(" S%d", c.Slot)
	}
	f.Text(2, 2, Fit(head, 15), 1, false)
	secs := fmt.Sprintf("%ds", elapsed(c.Since, now))
	f.Text(Width-2-TextWidth(secs, 1), 2, secs, 1, false)
	f.Text(0, 16, Fit(orDash(c.Callsign), 10), 2, true)
	if c.Name != "" {
		f.Text(0, 34, Fit(c.Name, 21), 1, true)
	}
	if c.Place != "" {
		f.Text(0, 43, Fit(c.Place, 21), 1, true)
	}
	if c.Mode != "" {
		f.Text(0, 53, Fit(c.Mode, 21), 1, true)
	}
}

// TestPattern draws a border, a checker and the product name, to see at once
// that nothing is shifted, cut off or garbled.
func TestPattern(f *Frame, controller string, addr uint8) {
	f.Clear()
	f.Rect(0, 0, Width, Height, true)
	// Corner squares: any shift or wrap shows on them.
	for _, c := range [][2]int{{2, 2}, {Width - 6, 2}, {2, Height - 6}, {Width - 6, Height - 6}} {
		f.Fill(c[0], c[1], 4, 4, true)
	}
	// A checker band of 4 pixel squares.
	for y := 0; y < 2; y++ {
		for x := 0; x < 28; x++ {
			if (x+y)%2 == 0 {
				f.Fill(8+x*4, 8+y*4, 4, 4, true)
			}
		}
	}
	f.Text((Width-TextWidth("nodespot", 2))/2, 24, "nodespot", 2, true)
	info := fmt.Sprintf("%s 0x%02x", controller, addr)
	f.Text((Width-TextWidth(info, 1))/2, 44, info, 1, true)
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func elapsed(since, now time.Time) int {
	if since.IsZero() || now.Before(since) {
		return 0
	}
	return int(now.Sub(since) / time.Second)
}
