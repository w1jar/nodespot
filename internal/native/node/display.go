package node

import (
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/hamdb"
	"github.com/w1jar/nodespot/internal/native/display"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/nodelist"
	"github.com/w1jar/nodespot/internal/placename"
	"github.com/w1jar/nodespot/internal/radioid"
)

// Display defaults.
const (
	DefaultDisplayController = display.SSD1306
	DefaultDisplayBus        = 1
	DefaultDisplayAddress    = "0x3c"
	DefaultDisplayBrightness = "medium"
	DefaultDisplayIdleAction = "dim"
	// MaxDisplayBus is the highest /dev/i2c-N number accepted.
	MaxDisplayBus = 31
	// MaxDisplayIdleMinutes is a day.
	MaxDisplayIdleMinutes = 1440
)

// Nextion defaults.
const (
	DefaultNextionLayout         = display.LayoutStandard
	DefaultNextionBrightness     = 50
	DefaultNextionIdleBrightness = 20
	// DefaultNextionHangSeconds is how long "Listening" stays after a call.
	DefaultNextionHangSeconds = int(display.DefaultNextionHang / time.Second)
	// MaxNextionHangSeconds is ten minutes.
	MaxNextionHangSeconds = 600
)

// DisplayTypes are the accepted display types.
var DisplayTypes = []string{display.TypeOLED, display.TypeNextion}

// DisplayControllers are the accepted controller names.
var DisplayControllers = []string{display.SSD1306, display.SH1106}

// DisplayAddresses are the two addresses these OLED boards use.
var DisplayAddresses = []string{"0x3c", "0x3d"}

// displayContrast maps the brightness choices to the controller's contrast.
var displayContrast = map[string]uint8{
	"low":    display.ContrastLow,
	"medium": display.ContrastMedium,
	"high":   display.ContrastHigh,
}

// NextionConfig is a Nextion serial screen. Unset values take the defaults.
type NextionConfig struct {
	// Port is "modem" (the MMDVM hat's own serial port, through the modem
	// driver) or a serial device in /dev, such as /dev/ttyAMA0 or
	// /dev/ttyUSB0. It has no default: the screen is wired by the owner.
	Port string `json:"port,omitempty"`
	// Baud is the screen's speed (default 9600). Not used with "modem".
	Baud int `json:"baud,omitempty"`
	// Layout is "standard" (G4KLX, default), "l2", "l3", "l3hs" or
	// "n5nzz" (Pi-Star's ON7LDS L2, L3, L3 HS, and N5NZZ's L3 layout): the layout
	// flashed on the screen.
	Layout string `json:"layout,omitempty"`
	// Brightness (default 50) is used during a call and IdleBrightness
	// (default 20) while idle, both 0 to 100.
	Brightness     *int `json:"brightness,omitempty"`
	IdleBrightness *int `json:"idleBrightness,omitempty"`
	// Clock shows the date and time on the idle page (default on).
	Clock *bool `json:"clock,omitempty"`
	// HangSeconds is how long a call's page shows "Listening" after the
	// call, before the idle page: 1 to 600 (default 20). It only changes the
	// screen, never the radio.
	HangSeconds *int `json:"hangSeconds,omitempty"`
	// Pages is the owner's map of the modes' pages and boxes, by mode key
	// (dstar, dmr, ysf, p25, nxdn, m17, allstar, echolink, other); a mode
	// not in it takes the layout's default (display.DefaultNextionPagesFor). Each row is taken whole.
	Pages map[string]display.NextionPage `json:"pages,omitempty"`
}

// DisplayConfig is the display: a small I2C OLED (128x64, SSD1306 or SH1106)
// or a Nextion serial screen, whichever Type says. It is independent of the
// radio: any node can have an OLED, a Nextion on the hat's port needs the
// MMDVM radio. Unset values take the defaults above; the display is off
// unless Enabled.
type DisplayConfig struct {
	Enabled bool `json:"enabled,omitempty"`
	// Type is "oled" (default) or "nextion".
	Type string `json:"type,omitempty"`
	// Nextion are the settings of the Nextion type.
	Nextion *NextionConfig `json:"nextion,omitempty"`
	// Controller is "ssd1306" (the 0.96 inch board, default) or "sh1106"
	// (the 1.3 inch board).
	Controller string `json:"controller,omitempty"`
	// Bus is the I2C bus number, /dev/i2c-N (default 1).
	Bus *int `json:"bus,omitempty"`
	// Address is "0x3c" (default) or "0x3d".
	Address string `json:"address,omitempty"`
	// Rotate180 turns the picture upside down, for a board mounted that way.
	Rotate180 bool `json:"rotate180,omitempty"`
	// Brightness is "low", "medium" (default) or "high".
	Brightness string `json:"brightness,omitempty"`
	Invert     bool   `json:"invert,omitempty"`
	// IdleMinutes dims or blanks the display after that many minutes
	// without a call (0: never), against burn-in. IdleAction is "dim"
	// (default) or "blank". A call wakes the display.
	IdleMinutes int    `json:"idleMinutes,omitempty"`
	IdleAction  string `json:"idleAction,omitempty"`
}

// ParseI2CAddress reads "0x3c" (or "3c", "0X3D") into a 7-bit address.
func ParseI2CAddress(s string) (uint8, error) {
	t := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(s)), "0x")
	n, err := strconv.ParseUint(t, 16, 8)
	if err != nil || n > 0x7f {
		return 0, fmt.Errorf("%q is not an I2C address", s)
	}
	return uint8(n), nil
}

// Resolved returns the settings with the defaults filled in. A nil config is
// a display that is off. Values that fail validation are replaced by the
// defaults, so a bad value never reaches the hardware.
func (d *DisplayConfig) Resolved() display.Config {
	out := display.Config{
		Type:       display.TypeOLED,
		Nextion:    (*NextionConfig)(nil).Resolved(),
		Controller: DefaultDisplayController,
		Bus:        DefaultDisplayBus,
		Address:    0x3c,
		Contrast:   displayContrast[DefaultDisplayBrightness],
	}
	if d == nil {
		return out
	}
	out.Enabled = d.Enabled
	out.Type = display.TypeOLED
	if strings.ToLower(strings.TrimSpace(d.Type)) == display.TypeNextion {
		out.Type = display.TypeNextion
	}
	out.Nextion = d.Nextion.Resolved()
	if c := strings.ToLower(strings.TrimSpace(d.Controller)); c == display.SH1106 {
		out.Controller = c
	}
	if d.Bus != nil && *d.Bus >= 0 && *d.Bus <= MaxDisplayBus {
		out.Bus = *d.Bus
	}
	if d.Address != "" {
		if a, err := ParseI2CAddress(d.Address); err == nil && (a == 0x3c || a == 0x3d) {
			out.Address = a
		}
	}
	if c, ok := displayContrast[strings.ToLower(strings.TrimSpace(d.Brightness))]; ok {
		out.Contrast = c
	}
	out.Rotate180, out.Invert = d.Rotate180, d.Invert
	if d.IdleMinutes > 0 && d.IdleMinutes <= MaxDisplayIdleMinutes {
		out.IdleAfter = time.Duration(d.IdleMinutes) * time.Minute
	}
	out.IdleBlank = strings.ToLower(strings.TrimSpace(d.IdleAction)) == "blank"
	return out
}

// Resolved returns the settings with the defaults filled in. A bad value
// is replaced by its default.
func (n *NextionConfig) Resolved() display.NextionConfig {
	out := display.NextionConfig{
		Baud: display.DefaultNextionBaud, Layout: DefaultNextionLayout,
		Brightness: DefaultNextionBrightness, IdleBrightness: DefaultNextionIdleBrightness, Clock: true,
		Hang: time.Duration(DefaultNextionHangSeconds) * time.Second,
	}
	if n == nil {
		return out
	}
	out.Port = strings.TrimSpace(n.Port)
	if validNextionBaud(n.Baud) && n.Baud != 0 {
		out.Baud = n.Baud
	}
	if l := strings.ToLower(strings.TrimSpace(n.Layout)); validNextionLayout(l) && l != "" {
		out.Layout = l
	}
	if out.Layout == display.LayoutL3HS {
		// L3 HS is L3 at 115200 baud, whatever the speed set.
		out.Baud = display.NextionL3HSBaud
	}
	if n.Brightness != nil && *n.Brightness >= 0 && *n.Brightness <= 100 {
		out.Brightness = *n.Brightness
	}
	if n.IdleBrightness != nil && *n.IdleBrightness >= 0 && *n.IdleBrightness <= 100 {
		out.IdleBrightness = *n.IdleBrightness
	}
	if n.Clock != nil {
		out.Clock = *n.Clock
	}
	if validNextionHang(n.HangSeconds) && n.HangSeconds != nil {
		out.Hang = time.Duration(*n.HangSeconds) * time.Second
	}
	for k, p := range n.Pages {
		if p.Check(k) != nil {
			continue
		}
		if out.Pages == nil {
			out.Pages = map[string]display.NextionPage{}
		}
		out.Pages[k] = p
	}
	return out
}

func validNextionHang(s *int) bool {
	return s == nil || (*s >= 1 && *s <= MaxNextionHangSeconds)
}

func validNextionBaud(b int) bool {
	if b == 0 {
		return true
	}
	for _, v := range display.NextionBauds {
		if v == b {
			return true
		}
	}
	return false
}

func validNextionLayout(l string) bool {
	if l == "" {
		return true
	}
	for _, v := range display.NextionLayouts {
		if v == l {
			return true
		}
	}
	return false
}

// sameSerial reports whether two device paths are the same port, following
// links (/dev/serial0 is a link to ttyAMA0 or ttyS0).
func sameSerial(a, b string) bool {
	if a == b {
		return true
	}
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	if errA != nil {
		ra = a
	}
	if errB != nil {
		rb = b
	}
	return ra == rb
}

// normalize cleans up what the operator typed. Unset values stay unset (as
// with the MMDVM settings), so only choices are stored.
func (d *DisplayConfig) normalize() {
	if d == nil {
		return
	}
	d.Controller = strings.ToLower(strings.TrimSpace(d.Controller))
	d.Brightness = strings.ToLower(strings.TrimSpace(d.Brightness))
	d.IdleAction = strings.ToLower(strings.TrimSpace(d.IdleAction))
	d.Address = strings.ToLower(strings.TrimSpace(d.Address))
	d.Type = strings.ToLower(strings.TrimSpace(d.Type))
	if n := d.Nextion; n != nil {
		n.Port = strings.TrimSpace(n.Port)
		n.Layout = strings.ToLower(strings.TrimSpace(n.Layout))
	}
	if a, err := ParseI2CAddress(d.Address); err == nil {
		d.Address = fmt.Sprintf("0x%02x", a)
	}
}

// validate reports the problems with d. rc is the station's radio, for the
// port checks (nil is fine).
func (d *DisplayConfig) validate(rc *RadioConfig) []error {
	if d == nil {
		return nil
	}
	var errs []error
	if d.Type != "" && d.Type != display.TypeOLED && d.Type != display.TypeNextion {
		errs = append(errs, fmt.Errorf("display: type %q must be %s or %s", d.Type, display.TypeOLED, display.TypeNextion))
	}
	errs = append(errs, d.Nextion.validate(d, rc)...)
	if d.Controller != "" && d.Controller != display.SSD1306 && d.Controller != display.SH1106 {
		errs = append(errs, fmt.Errorf("display: controller %q must be %s or %s", d.Controller, display.SSD1306, display.SH1106))
	}
	if d.Bus != nil && (*d.Bus < 0 || *d.Bus > MaxDisplayBus) {
		errs = append(errs, fmt.Errorf("display: I2C bus must be 0 to %d", MaxDisplayBus))
	}
	if d.Address != "" {
		if a, err := ParseI2CAddress(d.Address); err != nil || (a != 0x3c && a != 0x3d) {
			errs = append(errs, errors.New("display: address must be 0x3c or 0x3d"))
		}
	}
	if d.Brightness != "" {
		if _, ok := displayContrast[d.Brightness]; !ok {
			errs = append(errs, errors.New("display: brightness must be low, medium or high"))
		}
	}
	if d.IdleMinutes < 0 || d.IdleMinutes > MaxDisplayIdleMinutes {
		errs = append(errs, fmt.Errorf("display: idle time must be 0 to %d minutes", MaxDisplayIdleMinutes))
	}
	if d.IdleAction != "" && d.IdleAction != "dim" && d.IdleAction != "blank" {
		errs = append(errs, errors.New("display: idle action must be dim or blank"))
	}
	return errs
}

// validate reports the problems with the Nextion settings. The port is
// checked against the modem only when a Nextion screen is switched on.
func (n *NextionConfig) validate(d *DisplayConfig, rc *RadioConfig) []error {
	if n == nil {
		if d.Enabled && d.Type == display.TypeNextion {
			return []error{errors.New("display: choose the port of the Nextion screen")}
		}
		return nil
	}
	var errs []error
	if !validNextionBaud(n.Baud) {
		errs = append(errs, fmt.Errorf("display: Nextion baud %d is not one of %v", n.Baud, display.NextionBauds))
	}
	if !validNextionLayout(n.Layout) {
		errs = append(errs, fmt.Errorf("display: Nextion layout %q must be one of %v", n.Layout, display.NextionLayouts))
	}
	for name, v := range map[string]*int{"brightness": n.Brightness, "idle brightness": n.IdleBrightness} {
		if v != nil && (*v < 0 || *v > 100) {
			errs = append(errs, fmt.Errorf("display: Nextion %s must be 0 to 100", name))
		}
	}
	if !validNextionHang(n.HangSeconds) {
		errs = append(errs, fmt.Errorf("display: Nextion hang must be 1 to %d seconds", MaxNextionHangSeconds))
	}
	if n.Port != "" && n.Port != display.PortModem && (!filepath.IsAbs(n.Port) || filepath.Clean(n.Port) != n.Port || filepath.Dir(n.Port) != "/dev") {
		errs = append(errs, fmt.Errorf("display: Nextion port %q must be %q or a serial device in /dev, such as /dev/ttyAMA0", n.Port, display.PortModem))
	}
	for _, k := range display.NextionMapModes {
		if p, ok := n.Pages[k]; ok {
			if err := p.Check(k); err != nil {
				errs = append(errs, fmt.Errorf("display: Nextion map: %w", err))
			}
		}
	}
	for k, p := range n.Pages {
		if _, ok := display.DefaultNextionPages[k]; !ok {
			errs = append(errs, fmt.Errorf("display: Nextion map: %w", p.Check(k)))
		}
	}
	if !d.Enabled || d.Type != display.TypeNextion {
		return errs
	}
	switch {
	case n.Port == "":
		errs = append(errs, errors.New("display: choose the port of the Nextion screen"))
	case n.Port == display.PortModem:
		if rc == nil || rc.Preset != string(radio.PresetMMDVM) {
			errs = append(errs, errors.New("display: the port \"modem\" needs the MMDVM radio; choose a serial port instead"))
		}
	case rc != nil && rc.Preset == string(radio.PresetMMDVM) && sameSerial(n.Port, rc.MMDVM.Resolved().Device):
		errs = append(errs, fmt.Errorf("display: the Nextion port %s is the MMDVM modem's port; use \"modem\" for a screen on the hat, or another port", n.Port))
	case rc != nil && moduleSerial(rc) != "" && sameSerial(n.Port, moduleSerial(rc)):
		// The radio module would be sent screen text, and the screen the
		// module's programming commands.
		errs = append(errs, fmt.Errorf("display: the Nextion port %s is the radio module's serial port; use another port for the screen", n.Port))
	}
	return errs
}

// moduleSerial is the serial device the radio module (SA818 or K4H818) is
// set to by hand, or "" when the preset picks it or the radio has none.
func moduleSerial(rc *RadioConfig) string {
	var p string
	switch radio.Canonical(radio.Preset(rc.Preset)) {
	case "", radio.PresetSHARIUSB, radio.PresetSHARIPiHat, radio.PresetSA818:
		p = rc.SA818Port
	case radio.PresetK4H818USB, radio.PresetK4H818PiHat:
		p = rc.K4H818.port()
	}
	if !strings.HasPrefix(p, "/dev/") {
		return "" // auto, usb or uart: the node finds the device
	}
	return p
}

// DisplaySource adapts the engine to the display package. ip gives the
// node's address for the idle screen (nil: none is shown).
func (e *Engine) DisplaySource(ip func() string) display.Source {
	return &displaySource{e: e, ip: ip}
}

// Person is who a DMR ID or callsign belongs to. Place is where, on one
// line; First, City, State and Country are the same apart, for a screen
// with a box for each, and CountryCode the country's ISO alpha-3 code.
type Person struct {
	Callsign, Name, Place                    string
	First, City, State, Country, CountryCode string
}

// Lookup finds the person behind a DMR ID or a callsign (0 and "" skip a
// key). It is called from the display loop, so it must answer from memory
// and never wait or use the network.
type Lookup func(id uint32, call string) (Person, bool)

// RadioIDLookup is the Lookup of a radioid.net list, the one the web app
// resolves callers with: by DMR ID, then by callsign. The place is "City, ST"
// for a US caller and "City, State, Country" otherwise.
func RadioIDLookup(l interface {
	ByID(uint32) (radioid.User, bool)
	ByCallsign(string) (radioid.User, bool)
}) Lookup {
	return func(id uint32, call string) (Person, bool) {
		u, ok := radioid.User{}, false
		if id != 0 {
			u, ok = l.ByID(id)
		}
		if !ok && call != "" {
			u, ok = l.ByCallsign(baseCall(call))
		}
		if !ok {
			return Person{}, false
		}
		p := Person{Callsign: u.Callsign, Name: u.Name(), Place: hamdb.Info{City: u.City, State: u.State, Country: u.Country}.Place(),
			First: strings.TrimSpace(u.First), City: strings.TrimSpace(u.City), State: strings.TrimSpace(u.State),
			Country: placename.Country(u.Country), CountryCode: placename.Code3(u.Country, u.State)}
		if placename.Code(u.Country, "") == "US" {
			p.State = placename.StateName(p.State) // "IL" -> "Illinois"
		}
		return p, true
	}
}

// HamDBLookup is the Lookup of the web app's hamdb.org cache, by callsign:
// it names callers the radioid.net list does not know (most YSF, P25, NXDN,
// M17 and EchoLink callers have no DMR ID). It only finds what the web app
// has already asked hamdb.org about.
func HamDBLookup(l interface {
	Lookup(string) (hamdb.Info, bool)
}) Lookup {
	return func(_ uint32, call string) (Person, bool) {
		call = strings.ToUpper(baseCall(strings.TrimSpace(call)))
		if call == "" {
			return Person{}, false
		}
		in, ok := l.Lookup(call)
		if !ok {
			return Person{}, false
		}
		p := Person{Callsign: call, Name: strings.TrimSpace(in.Name), Place: in.Place(),
			First: strings.TrimSpace(in.First), City: strings.TrimSpace(in.City), State: strings.TrimSpace(in.State),
			Country: placename.Country(in.Country), CountryCode: placename.Code3(in.Country, in.State)}
		if placename.Code(in.Country, "") == "US" {
			p.State = placename.StateName(p.State)
		}
		return p, true
	}
}

// Lookups asks each lookup in turn (nil ones are skipped) and returns the
// first answer; nil when there is none to ask.
func Lookups(ls ...Lookup) Lookup {
	var use []Lookup
	for _, l := range ls {
		if l != nil {
			use = append(use, l)
		}
	}
	switch len(use) {
	case 0:
		return nil
	case 1:
		return use[0]
	}
	return func(id uint32, call string) (Person, bool) {
		for _, l := range use {
			if p, ok := l(id, call); ok {
				return p, true
			}
		}
		return Person{}, false
	}
}

// baseCall strips a portable or SSID part ("/P", "-7") from a callsign.
func baseCall(call string) string {
	if i := strings.IndexAny(call, "-/ "); i > 0 {
		return call[:i]
	}
	return call
}

// NodeLookup finds an AllStar node: its callsign, its description (as Name)
// and its location (as Place). Like Lookup it must answer from memory.
type NodeLookup func(node string) (Person, bool)

// AllStarLookup is the NodeLookup of an AllStar node list, the one the web
// app shows nodes with.
func AllStarLookup(l interface {
	Lookup(string) (nodelist.Info, bool)
}) NodeLookup {
	return func(node string) (Person, bool) {
		in, ok := l.Lookup(node)
		if !ok {
			return Person{}, false
		}
		call := in.Callsign
		if f := strings.Fields(call); len(f) > 0 {
			call = f[0]
		}
		return Person{Callsign: call, Name: in.Description, Place: in.Location}, call != "" || in.Description != ""
	}
}

// DisplaySourceWith returns the display source of e that names callers with
// look, NXDN IDs with nxdn (radioid.net's NXDN list) and AllStar nodes with
// nodes (nil: as the network sent them).
func (e *Engine) DisplaySourceWith(ip func() string, look, nxdn Lookup, nodes NodeLookup) display.Source {
	return &displaySource{e: e, ip: ip, look: look, nxdn: NXDNLookups(look, nxdn), nodes: nodes}
}

type displaySource struct {
	e     *Engine
	ip    func() string
	look  Lookup
	nxdn  Lookup // the NXDN mode's (NXDNLookups)
	nodes NodeLookup

	mu    sync.Mutex
	names map[[2]string]listName // reflectorName's, by mode and reflector
}

// listName is a name of the host lists, and when it was looked up.
type listName struct {
	name string
	at   time.Time
}

// NXDNLookups is the Lookup of the NXDN mode: a caller with a callsign by
// that callsign alone with look (one from another mode, a DMR radio on the
// NXDN mode, carries the node's own DMR ID, which is no one's NXDN ID), one
// with only an ID by that ID in the NXDN list nxdn. An NXDN ID is never
// looked up in the DMR list: the same number is someone else there.
func NXDNLookups(look, nxdn Lookup) Lookup {
	if look == nil && nxdn == nil {
		return nil
	}
	return func(id uint32, call string) (Person, bool) {
		switch {
		case call != "":
			if look != nil {
				return look(0, call)
			}
		case id != 0 && nxdn != nil:
			return nxdn(id, "")
		}
		return Person{}, false
	}
}

func (s *displaySource) Config() display.Config {
	return s.e.Config().Station.Display.Resolved()
}

func (s *displaySource) Events() (<-chan struct{}, func()) {
	in, stop := s.e.Subscribe()
	out := make(chan struct{}, 1)
	done := make(chan struct{})
	var once sync.Once
	go func() {
		for {
			select {
			case _, ok := <-in:
				if !ok {
					return
				}
				select {
				case out <- struct{}{}:
				default:
				}
			case <-done:
				return
			}
		}
	}()
	return out, func() { once.Do(func() { close(done); stop() }) }
}

// rfCallMaxAge limits an ongoing RF-only call taken from the heard list, in
// case its end was never recorded.
const rfCallMaxAge = 5 * time.Minute

func (s *displaySource) Snapshot() display.Snapshot {
	st := s.e.Status()
	snap := display.Snapshot{Callsign: st.Callsign}
	if s.ip != nil {
		snap.IP = s.ip()
	}
	m := st.Mode
	switch {
	case m == nil:
		snap.Status = "No mode"
	default:
		snap.Mode = m.Title
		if isDMRMode(m.Mode) && m.Target != nil {
			snap.TG = tgNumber(m.Target.ID)
		}
		switch m.State {
		case mode.StateError:
			snap.Status = "Mode error"
		case mode.StateStarting, mode.StateConnecting:
			snap.Status = "Connecting"
		default:
			snap.Status = "Listening"
		}
	}
	if snap.IP == "" && s.ip != nil {
		snap.Status = "No network"
	}
	onDMRPage := st.Split && s.Config().SplitOnDMRPage()
	if onDMRPage {
		if snap.Call = s.splitCall(st.Slots); snap.Call != nil {
			return snap
		}
	} else if m != nil && m.Talker != nil {
		snap.Call = s.call(m.Mode, m.Title, *m.Talker, m.Target)
		return snap
	}
	// An RF call heard while no mode is selected is only in the heard list.
	for _, h := range s.e.Heard(3) {
		if h.End.IsZero() && h.Via == "rf" && s.e.now().Sub(h.Start) < rfCallMaxAge {
			t := mode.Talker{Callsign: h.Callsign, Name: h.Name, Target: h.Target, Via: h.Via, Slot: h.Slot, Since: h.Start}
			snap.Call = s.call(h.Mode, "", t, nil)
			if onDMRPage {
				snap.Call.OnDMRPage, snap.Call.BothSlots = true, true
			}
			break
		}
	}
	return snap
}

// splitCall is the call to show in Split when every mode's calls go to the
// DMR page: the one that started last on either timeslot, nil when both are
// quiet. Its slot is the radio's, whatever slot the network carries it on.
func (s *displaySource) splitCall(slots []SlotStatus) *display.Call {
	var on *SlotStatus
	for i := range slots {
		sl := &slots[i]
		if sl.Mode != nil && sl.Mode.Talker != nil && (on == nil || sl.Mode.Talker.Since.After(on.Mode.Talker.Since)) {
			on = sl
		}
	}
	if on == nil {
		return nil
	}
	c := s.call(on.Mode.Mode, on.Mode.Title, *on.Mode.Talker, on.Mode.Target)
	c.Slot, c.BothSlots, c.OnDMRPage = on.Slot, true, true
	return c
}

// call is callFrom with what the engine knows: the name of the talk group,
// reflector or node, and whether the DMR hat is on both timeslots.
func (s *displaySource) call(modeName, title string, t mode.Talker, target *mode.Target) *display.Call {
	look := s.look
	if modeName == mode.NXDN {
		look = s.nxdn
	}
	c := callFrom(modeName, title, t, target, look)
	c.Station = !mode.NamesPerson(modeName, t.Callsign)
	c.Analog = s.e != nil && s.e.analogRadio()
	if modeName == mode.AllStar {
		nodeCall(c, t, s.nodes)
	}
	if isDMRMode(modeName) {
		c.BothSlots = s.e.duplexHat()
	}
	dest := c.Dest
	if c.TG > 0 {
		dest = strconv.Itoa(c.TG)
	}
	c.TGName = s.destName(modeName, dest, target)
	return c
}

// destName names dest, the talk group, reflector or node a call is on: the
// owner's favorite of it, else the talkgroup, host or node lists' name, else
// the name the link came with. It is "" when that says no more than dest: the
// M17 list only has the designator ("M17-XXX" of "M17-XXX C").
func (s *displaySource) destName(modeName, dest string, target *mode.Target) string {
	if dest == "" {
		return ""
	}
	if s.e != nil && s.e.o.FavoriteName != nil {
		if n := s.e.o.FavoriteName(modeName, dest); n != "" {
			return n
		}
	}
	n := ""
	switch {
	case isDMRMode(modeName):
		if s.e != nil && s.e.o.TGName != nil {
			n = s.e.o.TGName(modeName, dest)
		}
	case modeName == mode.AllStar:
		if s.nodes != nil {
			if p, ok := s.nodes(dest); ok {
				if n = p.Name; n == "" {
					n = p.Callsign
				}
			}
		}
	case linkedDest(modeName, ""):
		n = s.reflectorName(modeName, dest)
	}
	if n == "" && target != nil && target.ID == dest {
		n = target.Name
	}
	n = strings.TrimSpace(n)
	if strings.EqualFold(n, dest) || strings.EqualFold(n, strings.Fields(dest + " -")[0]) {
		return ""
	}
	return n
}

// reflectorName is the host list's name of a reflector. The list is a file
// read whole for each lookup, so an answer is kept for a minute.
func (s *displaySource) reflectorName(modeName, ref string) string {
	if s.e == nil || s.e.o.Reflectors == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	k, now := [2]string{modeName, ref}, s.e.now()
	if l, ok := s.names[k]; ok && now.Sub(l.at) < time.Minute {
		return l.name
	}
	if s.names == nil || len(s.names) >= 32 {
		s.names = map[[2]string]listName{}
	}
	t, _ := s.e.o.Reflectors(modeName, ref)
	s.names[k] = listName{name: t.Name, at: now}
	return t.Name
}

// linkedDest tells whether a mode's call is on what the mode is linked to: any
// call of a reflector mode, and a call from a radio on the hat (via "rf") to
// an AllStar or EchoLink node. What the call itself names is then
// not it: an M17 stream has the address its sender chose ("@ALL"), a P25 call
// the link's name, and one from a radio on the hat the radio's talk group.
func linkedDest(modeName, via string) bool {
	switch modeName {
	case mode.YSF, mode.P25, mode.NXDN, mode.M17, mode.DStar:
		return true
	case mode.AllStar, mode.EchoLink:
		return via == "rf"
	}
	return false
}

// nextionKind is the Nextion map's key for a mode, "" for one the screen
// tells by its title.
func nextionKind(m string) string {
	switch {
	case isDMRMode(m):
		return display.NxDMR
	case m == mode.YSF:
		return display.NxYSF
	case m == mode.P25:
		return display.NxP25
	case m == mode.NXDN:
		return display.NxNXDN
	case m == mode.M17:
		return display.NxM17
	case m == mode.AllStar:
		return display.NxAllStar
	case m == mode.EchoLink:
		return display.NxEchoLink
	case m == mode.EchoTest:
		return display.NxOther
	}
	return ""
}

// nodeCall names an AllStar call from the node list. The node only knows
// which linked node keyed up, not who spoke, so the talker is the node's
// number: the caller line gets the node's callsign instead, and the name and
// place boxes its description and location (the node's listing, not a
// person). The destination keeps the number.
func nodeCall(c *display.Call, t mode.Talker, nodes NodeLookup) {
	if nodes == nil || t.Callsign == "" {
		return
	}
	p, ok := nodes(t.Callsign)
	if !ok {
		return
	}
	if p.Callsign != "" {
		c.Callsign = p.Callsign
	}
	if c.Name == "" || c.Name == t.Callsign {
		c.Name = p.Name
	}
	if c.Place == "" {
		c.Place = p.Place
	}
}

func isDMRMode(m string) bool {
	return m == mode.BM || mode.IsDMRPlus(m) || m == mode.TGIF || m == mode.Beacon
}

func tgNumber(id string) int {
	n, err := strconv.Atoi(strings.TrimSpace(id))
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// callFrom turns a talker into the call the screen shows. RX is a call from
// our radio to the network; anything else is the network to our radio.
// Like the web app, it fills the empty callsign, name and place from look
// (a DMR ID is the usual case), and the first name, city, state and country
// with them; with no entry the DMR ID shows as the callsign.
func callFrom(modeName, title string, t mode.Talker, target *mode.Target, look Lookup) *display.Call {
	c := &display.Call{
		Callsign: t.Callsign, Name: t.Name, Place: t.Place, Slot: t.Slot,
		TX: t.Via != "rf", Since: t.Since, Mode: title, Kind: nextionKind(modeName),
		Dest: t.Target,
	}
	if target != nil && target.ID != "" && (c.Dest == "" || linkedDest(modeName, t.Via)) {
		c.Dest = target.ID
	}
	// An AllStar node, the echo test and an EchoLink link, repeater or
	// conference are not the person speaking; they are left as sent.
	if look != nil && mode.NamesPerson(modeName, t.Callsign) && (t.ID != 0 || t.Callsign != "") {
		if p, ok := look(t.ID, t.Callsign); ok {
			if c.Callsign == "" {
				c.Callsign = p.Callsign
			}
			if c.Name == "" {
				c.Name = p.Name
			}
			if c.Place == "" {
				c.Place = p.Place
			}
			// The details only when the list gave the name or the place:
			// with what the network sent they could name someone else.
			if t.Name == "" {
				c.First = p.First
			}
			if t.Place == "" {
				c.City, c.State, c.Country, c.CountryCode = p.City, p.State, p.Country, p.CountryCode
			}
		}
	}
	if c.Callsign == "" && t.ID != 0 {
		c.Callsign = strconv.FormatUint(uint64(t.ID), 10)
	}
	if isDMRMode(modeName) {
		c.TG = tgNumber(t.Target)
		if c.TG == 0 && target != nil {
			c.TG = tgNumber(target.ID)
		}
		if c.Slot == 0 && target != nil {
			c.Slot = target.Slot
		}
	}
	return c
}

// LocalIP returns the address of the interface the node reaches the network
// by, or "" without one. It sends nothing: connecting a UDP socket only
// chooses a route. The address 192.0.2.1 is a documentation address.
func LocalIP() string {
	if c, err := net.Dial("udp4", "192.0.2.1:9"); err == nil {
		defer c.Close()
		if a, ok := c.LocalAddr().(*net.UDPAddr); ok && !a.IP.IsUnspecified() {
			return a.IP.String()
		}
	}
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && !n.IP.IsLoopback() && n.IP.To4() != nil && !n.IP.IsLinkLocalUnicast() {
			return n.IP.String()
		}
	}
	return ""
}

// CachedIP wraps f so it is asked at most once per ttl.
func CachedIP(f func() string, ttl time.Duration) func() string {
	var (
		mu   sync.Mutex
		at   time.Time
		last string
	)
	return func() string {
		mu.Lock()
		defer mu.Unlock()
		if at.IsZero() || time.Since(at) >= ttl {
			last, at = f(), time.Now()
		}
		return last
	}
}
