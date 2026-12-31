// Package dv is the digital voice modes: BrandMeister, TGIF, other DMR
// Homebrew masters, YSF, P25, NXDN, M17. Each is a
// mode.Mode over one internal/dv/network client, with the radio's audio
// encoded to the network's codec (AMBE through the software AMBE vocoder, IMBE or Codec2
// in Go) and the network's voice decoded for the radio.
package dv

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/dstar"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/tgifapi"

	// The networks register themselves with internal/dv/network.
	_ "github.com/w1jar/nodespot/internal/dv/network/bm"
	_ "github.com/w1jar/nodespot/internal/dv/network/dstar"
	_ "github.com/w1jar/nodespot/internal/dv/network/homebrew"
	_ "github.com/w1jar/nodespot/internal/dv/network/m17"
	_ "github.com/w1jar/nodespot/internal/dv/network/nxdn"
	_ "github.com/w1jar/nodespot/internal/dv/network/p25"
	_ "github.com/w1jar/nodespot/internal/dv/network/ysf"
)

// Setting keys with a meaning of their own. Every other field of a DV
// mode is passed to the network as an option of the same name.
const (
	KeyCallsign = "callsign"
	KeyDMRID    = "dmr_id"
	KeyNXDNID   = "nxdn_id"
	KeyPassword = "password"
	// KeyCallerText is the D-Star setting that sends callers' names to a D-Star radio on the hat.
	KeyCallerText = "caller_text"
	// KeyESSID is the per-mode ESSID of older configs. The ESSID is one station setting now (Env.ESSID); the
	// key is read only to migrate it (see TakeLegacyESSID) and dropped from every mode's settings.
	KeyESSID     = "essid"
	KeyRepeater  = "repeater_id"   // the saved login ID of older configs (see TakeLegacyESSID)
	KeyAddress   = "address"       // host or host:port of the master
	KeyPort      = "port"          // Beacon: the server port (the address is the host only)
	KeyTalkTG    = "talk_tg"       // Beacon: the former "Talk on" setting, now legacy (speech always goes to the room)
	KeyEchoRooms = "echo_rooms"    // Beacon: room numbers that are echo rooms (ParseEchoRooms)
	KeyAppCaller = "app_caller_id" // Beacon: "ID for app callers", AppIDStation or AppIDZero
	KeyShowTG    = "show_tg"       // Beacon: "Show calls on", ShowOnTG9 or ShowOnRoom
	KeyOptions   = "options"       // extra network options, "key=value, key=value"
	// KeyConnection picks how the BrandMeister mode connects with an MMDVM hat: mode.ConnRewind or mode.ConnHomebrew.
	KeyConnection = "connection"
	// KeyBMAPIKey is the BrandMeister API key of the SelfCare account (a secret). Only the BrandMeister
	// card uses it, to manage the device's static talkgroups; it never reaches the network client.
	KeyBMAPIKey = "bm_api_key"
	// KeyTGIFToken is the optional TGIF API token of the TGIF account (a secret). Only the node's TGIF
	// statics (internal/native/node/tgifcard.go) use it; it never reaches the network client.
	KeyTGIFToken = "tgif_token"
	// KeyTimeslots limits a DMR network on both slots of a duplex hat to one.
	KeyTimeslots = "timeslots"
	// KeyOptionsFormat is the format of the static talkgroups in the login OPTIONS of a DMR+ connection
	// (OptionsDMRPlus, OptionsFreeDMR).
	KeyOptionsFormat = "options_format"
	// Ports of a BrandMeister master: Rewind 54006, Homebrew 62031.
	bmRewindPort   = 54006
	bmHomebrewPort = 62031
)

// targetKind says how a Target ID maps to the network's ctl.Target.
type targetKind int

const (
	targetTG        targetKind = iota // a talkgroup number
	targetReflector                   // a reflector name, resolved through Settings.Reflectors or host:port
	targetM17                         // "M17-XXX B": reflector and module
	targetDStar                       // "XRF757 B": D-Star reflector and module
)

// def is one DV mode.
type def struct {
	name, title  string
	ctlMode      string
	login        bool // logs in to a master (DMR networks)
	target       targetKind
	needsHost    bool // a target must resolve to a host (P25)
	ambe         bool // the network carries AMBE voice, so the software AMBE vocoder is needed
	label, help  string
	experimental bool // the UI says so
	fields       []mode.Field
	legacy       []string // setting keys of older configs, ignored (see mode.Spec.Legacy)
	check        func(mode.Settings) error
}

var dmrIDField = mode.Field{Key: KeyDMRID, Label: "DMR ID", Kind: mode.FieldNumber, Required: true,
	StationDefault: mode.StationDMRID, Help: "Your 7-digit DMR radio ID."}

// callsignField is the callsign the network is told. Empty means the station
// callsign. needed says the network cannot run without one.
func callsignField(needed bool) mode.Field {
	return mode.Field{Key: KeyCallsign, Label: "Callsign", Kind: mode.FieldText, Required: needed, Advanced: !needed,
		StationDefault: mode.StationCallsign}
}

func advanced(key, label string, kind mode.FieldKind, def, help string) mode.Field {
	return mode.Field{Key: key, Label: label, Kind: kind, Default: def, Help: help, Advanced: true}
}

var optionsField = advanced(KeyOptions, "Extra network options", mode.FieldText, "",
	"Comma-separated key=value options passed to the network client.")

// BMConnectionHelp explains the choice of the BrandMeister connection.
const BMConnectionHelp = "Homebrew (hotspot): logs in like an MMDVM hotspot. Both timeslots work, two talkgroups at once, and static talkgroups set in BrandMeister SelfCare stay. A talkgroup you key up is dynamic: BrandMeister drops it about 15 minutes after your last transmission; key up again to bring it back. Needs the hotspot security password from SelfCare.\n" +
	"Rewind (terminal): nodespot subscribes to one talkgroup on one timeslot; it stays until you change it, with no SelfCare setup and no timeout.\n" +
	"On a simplex hat the choice makes little difference, except that only Homebrew has static talkgroups. Left on Automatic, a hat uses Homebrew."

var bmConnectionField = mode.Field{Key: KeyConnection, Label: "Connection", Kind: mode.FieldSelect,
	Options: []string{mode.ConnHomebrew, mode.ConnRewind}, HatOnly: true, Help: BMConnectionHelp}

// bmAPIKeyField is edited by the BrandMeister card, not by the settings form (Managed).
var bmAPIKeyField = mode.Field{Key: KeyBMAPIKey, Label: "BrandMeister API key", Kind: mode.FieldPassword, Secret: true, Managed: true, HatOnly: true,
	Help: "Created in BrandMeister SelfCare, Profile settings, API keys. Used only to manage this hotspot's static talkgroups."}

// tgifTokenField is the optional token of the TGIF Static Talkgroups API. Without it nothing changes; with it the
// Talkgroups list shows the hotspot's statics as locked and can lock and unlock them.
var tgifTokenField = mode.Field{Key: KeyTGIFToken, Label: "TGIF API token", Kind: mode.FieldPassword, Secret: true, Advanced: true,
	Help: "Optional. An API token from your TGIF account (tgif.network, API helper). With it the Talkgroups list shows this hotspot's static talkgroups as locked, and its lock buttons add and remove them on TGIF while the hotspot is logged in. Without it TGIF works as before."}

// slotField is the slot of a network that uses one slot, which is every
// connection except a duplex hat over Homebrew. With a duplex hat each
// target carries its own slot and timeslotsField limits the mode to one.
var slotField = mode.Field{Key: "slot", Label: "Timeslot", Kind: mode.FieldSelect, Options: []string{"1", "2"},
	Default: "2", Advanced: true,
	Help: "The slot of the network connection. A duplex hat over Homebrew uses both slots instead: see Timeslots."}

// dmrSlotField is the Timeslot setting of DMR+. On a duplex hat the slot of a
// talkgroup matters on a DMR+ master, so the field stays visible there.
var dmrSlotField = func() mode.Field {
	f := slotField
	f.Help = "The slot a talkgroup connects on when none is named. On a duplex hat each target and each static talkgroup carries its own slot, and DMR+ takes a talkgroup only on the right one."
	return f
}()

// Values of KeyTimeslots.
const (
	slotsBoth = "both"
	slotsOne  = "1"
	slotsTwo  = "2"
)

// timeslotsField limits the mode to one slot of a duplex hat. The login
// still says duplex; the mode only passes calls of that slot.
var timeslotsField = mode.Field{Key: KeyTimeslots, Label: "Timeslots", Kind: mode.FieldSelect,
	Options: []string{slotsBoth, slotsOne, slotsTwo}, Default: slotsBoth, HatOnly: true,
	OptionLabels: map[string]string{slotsBoth: "Both", slotsOne: "TS1 only", slotsTwo: "TS2 only"},
	Help:         "Only used with a duplex hat over Homebrew. Both: every talkgroup has a slot you choose. TS1 or TS2 only: for a radio with one channel, every talkgroup uses that slot and calls on the other slot are not passed on."}

// OnlySlot is the slot a mode's Timeslots setting limits it to (1 or 2),
// 0 for both.
func OnlySlot(s mode.Settings) int {
	switch s.Get(KeyTimeslots, slotsBoth) {
	case slotsOne:
		return 1
	case slotsTwo:
		return 2
	}
	return 0
}

// KeyCallHang is the call hang of the Homebrew modes with statics, in seconds
// (docs/DMR_STATICS.md): after a group call ends, only its talkgroup plays on
// that slot for this long.
const KeyCallHang = "call_hang"

// callHangField is KeyCallHang's field. BrandMeister has it only on the
// Homebrew connection (with a hat): Rewind has no statics to arbitrate.
func callHangField(bm bool) mode.Field {
	f := mode.Field{Key: KeyCallHang, Label: "Call hang (s)", Kind: mode.FieldNumber, Default: "10",
		Help: "After a call ends, only its talkgroup plays on that timeslot for this many seconds, so a net is not cut by a static, and a keyup goes to it. 0 turns it off."}
	if bm {
		// (not ShowIf connection=homebrew: an unset connection is Homebrew
		// with a hat, and the form would hide the field)
		f.HatOnly = true
		f.Help += " Homebrew connection only."
	}
	return f
}

// KeyTuneHold is the tune hold of BrandMeister over Homebrew and DMR+, in
// minutes (docs/DMR_STATICS.md): a tuned static talkgroup stays tuned until this long passes with no keyup and no
// call with speech on it. 0 keeps it until it is changed.
const KeyTuneHold = "tune_hold"

// DefaultTuneHoldMin is KeyTuneHold's default; maxTuneHoldMin caps it (a
// day).
const (
	DefaultTuneHoldMin = 15
	maxTuneHoldMin     = 24 * 60
)

// TuneHoldOf is the tune hold of s (KeyTuneHold): the default when unset or
// not a number, < 0 (forever) when 0, capped at a day.
func TuneHoldOf(s mode.Settings) time.Duration {
	v, err := strconv.Atoi(s.Get(KeyTuneHold, ""))
	switch {
	case err != nil || v < 0:
		v = DefaultTuneHoldMin
	case v == 0:
		return -1
	case v > maxTuneHoldMin:
		v = maxTuneHoldMin
	}
	return time.Duration(v) * time.Minute
}

// tuneHoldField is KeyTuneHold's field; HatOnly on BrandMeister, as the call
// hang.
func tuneHoldField(bm bool) mode.Field {
	f := mode.Field{Key: KeyTuneHold, Label: "Tune hold (min)", Kind: mode.FieldNumber, Default: strconv.Itoa(DefaultTuneHoldMin), Advanced: true,
		Help: "A static talkgroup you tune or key up on stays tuned until this many minutes pass with no voice on it; a kerchunk does not count. Then every static plays again. 0 keeps it until you change it. A dynamic talkgroup on BrandMeister or DMR+ still ends 15 minutes after your last keyup, as the master drops it."}
	if bm {
		f.HatOnly = true
		f.Help += " Homebrew connection only."
	}
	return f
}

var defs = []def{
	{
		ambe: true, name: mode.BM, title: "BrandMeister", ctlMode: ctl.ModeBM, login: true, target: targetTG,
		label: "Talkgroup", help: "A BrandMeister talkgroup number. 9990 is the Parrot.",
		fields: []mode.Field{
			// The DMR modes list their fields in one order: DMR ID, the
			// server, the password, Timeslots, Call hang; in Advanced the
			// callsign, then Timeslot, then the rest.
			dmrIDField,
			bmConnectionField,
			{Key: KeyAddress, Label: "Master server", Kind: mode.FieldText, Required: true, HostList: mode.HostListBM,
				Help: "The BrandMeister master closest to you. Rewind uses port 54006 and Homebrew 62031, unless you type host:port."},
			{Key: KeyPassword, Label: "Hotspot password", Kind: mode.FieldPassword, Required: true, Secret: true,
				Help: "The hotspot security password from your BrandMeister self-care page."},
			timeslotsField,
			callHangField(true),
			callsignField(false),
			tuneHoldField(true),
			bmAPIKeyField,
			advanced("keepalive_ms", "Keepalive (ms)", mode.FieldNumber, "", ""),
			advanced("timeout_ms", "Master timeout (ms)", mode.FieldNumber, "", ""),
			advanced("login_timeout_ms", "Login timeout (ms)", mode.FieldNumber, "", ""),
			advanced("rx_timeout_ms", "Receive timeout (ms)", mode.FieldNumber, "", ""),
		},
	},
	{
		ambe: true, name: mode.TGIF, title: "TGIF", ctlMode: ctl.ModeTGIF, login: true, target: targetTG,
		label: "Talkgroup", help: "A TGIF talkgroup number.",
		fields: []mode.Field{
			dmrIDField,
			{Key: KeyAddress, Label: "Master server", Kind: mode.FieldText,
				Help: "Leave empty for the TGIF master (tgif.network, port 62031)."},
			{Key: KeyPassword, Label: "Hotspot password", Kind: mode.FieldPassword, Required: true, Secret: true,
				Help: "The hotspot security password from your TGIF profile."},
			timeslotsField,
			callHangField(false),
			callsignField(false),
			slotField,
			tgifTokenField,
		},
	},
	{
		// Beacon (QSO One): a Homebrew DMR master of its own, signed in to like any other (the same login as TGIF).
		// Its rooms are numbered talkgroups (38001 to 40999) on timeslot 2: tuning to a room sends a short key-up
		// on the room's talkgroup, and the node talks on the room's own number; see docs/MANUAL.md.
		// The login password is the hotspot's key on qso1.net: Secret, so the control API never returns it. The server address and
		// port are per user (My hotspots on qso1.net): no built-in server.
		ambe: true, name: mode.Beacon, title: "Beacon", ctlMode: ctl.ModeBeacon, login: true, target: targetTG,
		label: "Room", help: "A Beacon (QSO One) room number, such as 38306 for Worldwide. Room numbers are listed at qso1.net/guides/beacon-rooms. 4000 stops Beacon sending.",
		fields: []mode.Field{
			dmrIDField,
			{Key: KeyAddress, Label: "Server address", Kind: mode.FieldText, Required: true,
				Help: "The server address shown under My hotspots on qso1.net after you press No install (openSPOT) and save your DMR ID (the host name only; the port goes below)."},
			{Key: KeyPort, Label: "Server port", Kind: mode.FieldNumber, Required: true, Default: strconv.Itoa(ctl.BeaconDefaultPort),
				Help: "The server port shown under My hotspots on qso1.net. Usually 62031."},
			{Key: KeyPassword, Label: "Password", Kind: mode.FieldPassword, Required: true, Secret: true, WriteOnly: true,
				Help: "The password shown under My hotspots on qso1.net, next to the server address. Use one hotspot key per node. The password is never shown again here; a backup holds it only when made with passwords included."},
			callsignField(false),
			{Key: KeyAppCaller, Label: "ID for app callers", Kind: mode.FieldSelect, Advanced: true, Options: []string{AppIDStation, AppIDZero}, Default: AppIDStation,
				OptionLabels: map[string]string{AppIDStation: "My station ID", AppIDZero: "0 (none)"},
				Help:         "The source ID your radio shows for QSO One app users, whom the server sends under your own DMR ID (they have none). My station ID shows your own ID; 0 (none) shows 0, or a blank on some radios, so test it on your radio. Your own echo in an echo room keeps your ID."},
			{Key: KeyShowTG, Label: "Show calls on", Kind: mode.FieldSelect, Advanced: true, Options: []string{ShowOnTG9, ShowOnRoom}, Default: ShowOnTG9,
				OptionLabels: map[string]string{ShowOnTG9: "TG 9", ShowOnRoom: "The room number"},
				Help:         "The talkgroup your radio shows for the room's calls. QSO One delivers them on TG 9. With the room number they show on the room you are tuned to (such as 38306), so the radio's RX group list must hold the rooms you use, or allow all talkgroups, since most radios only unmute for talkgroups in the list."},
			advanced(KeyEchoRooms, "Echo rooms", mode.FieldText, "",
				"Room numbers that play your own call back, separated by commas or spaces (such as 38001, the Echo room). QSO One sends its app users' calls under your DMR ID too, so a call under your ID is taken as your echo only in an echo room: one listed here, or one whose name contains Echo or Parrot. Anywhere else such a call is leveled like any other station's."),
		},
		legacy: []string{KeyTimeslots, mode.KeySlot, KeyTalkTG}, // Beacon is timeslot 2 only and talks on the room; old saved values are ignored
	},
	{
		ambe: true, name: mode.DMR, title: "DMR+", ctlMode: ctl.ModeDMR, login: true, target: targetTG,
		label: "Talkgroup", help: "A talkgroup number on the master.",
		fields: []mode.Field{
			dmrIDField,
			{Key: KeyAddress, Label: "Master server", Kind: mode.FieldText, Required: true, HostList: mode.HostListDMROther,
				Help: "A Homebrew (MMDVM) master, host or host:port (port 62031 when none is given)."},
			{Key: KeyPassword, Label: "Master password", Kind: mode.FieldPassword, Secret: true},
			timeslotsField,
			callHangField(false),
			callsignField(false),
			dmrSlotField,
			tuneHoldField(false),
			serverField,
			dashboardTokenField,
			optionsFormatField,
			staticsField,
			advanced("colour_code", "Color code", mode.FieldNumber, "1", ""),
			advanced("options", "Extra network options", mode.FieldText, "", "Comma-separated key=value options. Static talkgroups (TS1_1=11, TS2_1=21) typed here move to the Talkgroups list on the Modes page when you save."),
		},
	},
	{
		ambe: true, name: mode.YSF, title: "YSF", ctlMode: ctl.ModeYSF, target: targetReflector,
		label: "Reflector", help: "A reflector from your list, or host:port.",
		fields: []mode.Field{
			callsignField(true),
			advanced("poll_ms", "Poll interval (ms)", mode.FieldNumber, "", ""),
			advanced("timeout_ms", "Reflector timeout (ms)", mode.FieldNumber, "", ""),
			optionsField,
			mode.RadioSlotField(),
		},
	},
	{
		name: mode.P25, title: "P25", ctlMode: ctl.ModeP25, target: targetTG, needsHost: true,
		label: "Talkgroup", help: "A P25 talkgroup. The reflector list maps talkgroups to reflector addresses.",
		fields: []mode.Field{
			callsignField(true),
			{Key: KeyDMRID, Label: "Radio ID", Kind: mode.FieldNumber, StationDefault: mode.StationDMRID,
				Help: "Your DMR ID, used as the P25 source ID."},
			optionsField,
			mode.RadioSlotField(),
		},
		legacy: []string{KeyAddress}, // the old default reflector
	},
	{
		ambe: true, name: mode.NXDN, title: "NXDN", ctlMode: ctl.ModeNXDN, target: targetTG, needsHost: true,
		label: "Talkgroup", help: "An NXDN talkgroup. The reflector list maps talkgroups to reflector addresses.",
		fields: []mode.Field{
			callsignField(true),
			{Key: KeyNXDNID, Label: "NXDN ID", Kind: mode.FieldNumber, Required: true,
				StationDefault: mode.StationNXDNID},
			advanced("nxdn_ran", "RAN", mode.FieldNumber, "", ""),
			optionsField,
			mode.RadioSlotField(),
		},
		legacy: []string{KeyAddress},
	},
	{
		name: mode.M17, title: "M17", ctlMode: ctl.ModeM17, target: targetM17,
		label: "Reflector", help: `A reflector and module, such as "M17-XXX B".`,
		fields: []mode.Field{
			callsignField(true),
			advanced("suffix", "Callsign suffix", mode.FieldText, "", "Added to the callsign, such as H."),
			advanced("can", "Channel access number", mode.FieldNumber, "", ""),
			optionsField,
			mode.RadioSlotField(),
		},
		legacy: []string{KeyAddress},
	},
	{
		// D-Star is heard on an analog radio and in the browser (Listen),
		// and talked on from the browser (PTT), coded by an AMBE-3000 chip or the
		// software vocoder.
		// Frames of a radio on a D-Star hat pass through as they are.
		name: mode.DStar, title: "D-Star", ctlMode: ctl.ModeDStar, target: targetDStar, needsHost: true,
		label: "Reflector", help: `A reflector and module, such as "REF001 C", "XRF757 A" or "DCS001 C": REF (DPlus), XRF and XLX (DExtra) and DCS reflectors.`,
		fields: []mode.Field{
			callsignField(true),
			advanced("node_module", "Node module", mode.FieldText, "B",
				"The letter after your callsign on the reflector, as in N0CALL B."),
			{Key: KeyCallerText, Label: "Show caller names on the radio", Kind: mode.FieldBool, Default: "true", HatOnly: true,
				Help: "For a D-Star radio on a hat in D-Star mode. The radio shows the caller's first name with the state or province (US and Canada) or the country, as the call's message. It takes the place of the caller's own message; a caller who is not in the lists keeps theirs."},
			optionsField,
		},
	},
}

func init() {
	for _, d := range defs {
		if d.name == mode.DMR {
			// DMR+ is a family: one mode per connection (see mode.Connection).
			mode.RegisterFamily(mode.Family{Base: mode.DMR, Title: d.title, Make: d.specAs})
			continue
		}
		mode.Register(d.spec())
	}
}

func (d def) spec() mode.Spec { return d.specAs(d.name, d.title) }

// specAs is the spec of the instance of d named id (d.name, or a DMR+
// connection ID) and titled title.
func (d def) specAs(id, title string) mode.Spec {
	fam := id != d.name
	d.name = id
	return mode.Spec{
		Name: id, Title: title, TargetLabel: d.label, TargetHelp: d.help,
		Fields: d.fields, Legacy: d.legacies(), NeedsHost: d.needsHost || d.target == targetReflector, NeedsAMBE: d.ambe, Experimental: d.experimental,
		Validate: func(s mode.Settings) error { return d.validate(s) },
		Compat:   d.compat(), Needs: d.needs, Warn: d.warn, Normalize: d.normalize(),
		New: func(env mode.Env, s mode.Settings) (mode.Mode, error) {
			if fam || mode.IsDMRPlus(id) {
				env.Title = title
			}
			return New(id, env, s, Options{})
		},
	}
}

// BMPasswordNeed is the text shown when the DMR mode points at a BrandMeister
// master and has no password.
const BMPasswordNeed = "Set the hotspot security password from BrandMeister SelfCare"

// The choices of the Beacon "ID for app callers" setting: the source ID the radio gets on a call the server sends under the node's own DMR ID.
const (
	AppIDStation = "station" // My station ID (the default)
	AppIDZero    = "zero"    // 0 (none)
)

// The choices of the Beacon "Show calls on" setting: the talkgroup the radio shows for a call to TG 9.
const (
	ShowOnTG9  = "9"    // TG 9 (the default)
	ShowOnRoom = "room" // the tuned room's number
)

// AppCallerZero reports whether the Beacon settings s send app callers' calls to the radio with source ID 0.
func AppCallerZero(s mode.Settings) bool {
	return strings.EqualFold(strings.TrimSpace(s.Get(KeyAppCaller, "")), AppIDZero)
}

// ShowOnRoomNumber reports whether the Beacon settings s show a call to TG 9 on the tuned room's number.
func ShowOnRoomNumber(s mode.Settings) bool {
	return strings.EqualFold(strings.TrimSpace(s.Get(KeyShowTG, "")), ShowOnRoom)
}

// BeaconServerNeed and BeaconKeyNeed say where a Beacon (QSO One) user finds the settings that have no default.
const (
	BeaconServerNeed = "Beacon needs the server address and port shown under My hotspots on qso1.net after you press No install (openSPOT) and save your DMR ID."
	BeaconKeyNeed    = "Beacon needs the password shown under My hotspots on qso1.net, next to the server address."
)

// BMHatWarning is shown when the DMR mode logs in to a BrandMeister master
// and the node has no MMDVM hat. BrandMeister reserves Homebrew for RF
// devices (https://wiki.brandmeister.network/index.php/Homebrew_repeater_protocol)
// and answers a config with zero frequencies with MSTNAK.
const BMHatWarning = "BrandMeister keeps Homebrew logins for hotspots and repeaters with a radio, and refuses a login with no frequencies, as a node without an MMDVM hat sends. Use the BrandMeister mode instead."

// bmMaster reports whether the DMR mode's address is a BrandMeister master.
func (d def) bmMaster(env mode.Env, s mode.Settings) bool {
	if d.ctlMode != ctl.ModeDMR || env.IsBMMaster == nil {
		return false
	}
	host, _, err := splitAddr(s.Get(KeyAddress, ""))
	return err == nil && env.IsBMMaster(host)
}

// homebrewBM is true for the BrandMeister mode on its Homebrew connection.
func (d def) homebrewBM(env mode.Env, s mode.Settings) bool {
	return d.name == mode.BM && mode.BMConnection(env, s) == mode.ConnHomebrew
}

// needs makes the DMR mode require its password when the master is a
// BrandMeister master, and the BrandMeister mode on its Homebrew connection
// too: BrandMeister has no shared default password, so the generic
// "passw0rd" would only be refused. Other masters keep the fallback.
func (d def) needs(env mode.Env, s mode.Settings) []mode.Need {
	if d.name == mode.Beacon {
		var out []mode.Need
		if s.Get(KeyAddress, "") == "" {
			f, _ := d.field(KeyAddress)
			out = append(out, mode.Need{Field: f, Msg: BeaconServerNeed})
		}
		if s.Get(KeyPassword, "") == "" {
			f, _ := d.field(KeyPassword)
			out = append(out, mode.Need{Field: f, Msg: BeaconKeyNeed})
		}
		return out
	}
	if s.Get(KeyPassword, "") != "" || !(d.bmMaster(env, s) || d.homebrewBM(env, s)) {
		return nil
	}
	f, _ := d.field(KeyPassword)
	return []mode.Need{{Field: f, Msg: BMPasswordNeed}}
}

// warn lists the non-blocking remarks: DMR - Other on a BrandMeister master
// with no MMDVM hat.
func (d def) warn(env mode.Env, s mode.Settings) []string {
	if d.bmMaster(env, s) && !env.Hat.Set {
		return []string{BMHatWarning}
	}
	return nil
}

// usesESSID is true for the DMR networks (BrandMeister, TGIF, DMR+): their Homebrew login ID is the station's
// DMR ID with the station ESSID (Env.ESSID).
func (d def) usesESSID() bool { return d.login }

// hasRepeater is true for the modes that honor a saved repeater_id (TGIF, DMR).
func (d def) hasRepeater() bool { return d.login && d.name != mode.BM }

func (d def) compat() []string {
	if d.hasRepeater() {
		return []string{KeyRepeater}
	}
	return nil
}

// legacies are the setting keys of older configs that are ignored: the def's own, and the per-mode ESSID of the
// DMR networks (a settings save from a page loaded before the ESSID became a station setting drops it).
func (d def) legacies() []string {
	if !d.login {
		return d.legacy
	}
	return append(append([]string(nil), d.legacy...), KeyESSID)
}

// hasStatics is true for DMR+, whose static talkgroups travel in the login OPTIONS.
func (d def) hasStatics() bool { return mode.IsDMRPlus(d.name) }

// normalize is the step of a settings save: DMR+ moves hand-typed TS1_n and
// TS2_n options into its static talkgroup list.
func (d def) normalize() func(mode.Settings) mode.Settings {
	if !d.hasStatics() {
		return nil
	}
	return FoldStatics
}

// ParseESSID parses an ESSID: one or two digits, 1 to 99. "" is no ESSID (0, nil).
func ParseESSID(v string) (uint32, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, nil
	}
	n, err := strconv.ParseUint(v, 10, 32)
	if err != nil || len(v) > 2 || v[0] == '+' || n < 1 || n > 99 {
		return 0, fmt.Errorf("ESSID %q is not valid: use one or two digits, 01 to 99, or leave it empty", v)
	}
	return uint32(n), nil
}

// NormalizeESSID is v as it is stored: two digits ("1" is "02"-style "01"), or v trimmed when it is not a valid
// ESSID (the validation reports it).
func NormalizeESSID(v string) string {
	v = strings.TrimSpace(v)
	if n, err := ParseESSID(v); err == nil && n != 0 {
		return fmt.Sprintf("%02d", n)
	}
	return v
}

// loginID is the repeater ID a Homebrew login uses: DMR ID * 100 + ESSID, as
// other hotspot software does, or the plain DMR ID with no ESSID (0).
func loginID(dmrID, essid uint32) uint32 {
	if essid == 0 {
		return dmrID
	}
	return dmrID*100 + essid
}

// TakeLegacyESSID removes the ESSID that older configs kept in a DMR network's own settings (and turns a saved
// repeater_id of DMR ID * 100 + NN into the ESSID NN; the plain DMR ID becomes none). It returns the settings
// without them, the ESSID as two digits ("" for none or one that is not valid, which bad reports) and whether
// anything changed. A saved repeater_id of any other value stays: the login still honors it (see identity).
// stationDMRID is the station's DMR ID, for a mode with no DMR ID of its own.
func TakeLegacyESSID(s mode.Settings, stationDMRID uint32) (out mode.Settings, essid string, bad error, changed bool) {
	out = s
	raw, has := s.Values[KeyESSID]
	_, hasRID := s.Values[KeyRepeater]
	if !has && !hasRID {
		return s, "", nil, false
	}
	out = s.Clone()
	if has {
		delete(out.Values, KeyESSID)
		changed = true
		n, err := ParseESSID(raw)
		if err != nil {
			bad = err
		} else if n != 0 {
			essid = fmt.Sprintf("%02d", n)
		}
	}
	if hasRID {
		raw := strings.TrimSpace(s.Values[KeyRepeater])
		rid, err := strconv.ParseUint(raw, 10, 32)
		dmr := uint64(stationDMRID)
		if v := s.Get(KeyDMRID, ""); v != "" {
			if n, err := strconv.ParseUint(v, 10, 32); err == nil {
				dmr = n
			}
		}
		switch {
		case raw == "":
			delete(out.Values, KeyRepeater)
			changed = true
		case err != nil || dmr == 0:
		case rid == dmr:
			delete(out.Values, KeyRepeater)
			changed = true
		case rid > dmr*100 && rid <= dmr*100+99:
			if essid == "" {
				essid = fmt.Sprintf("%02d", rid-dmr*100)
			}
			delete(out.Values, KeyRepeater)
			changed = true
		}
	}
	return out, essid, bad, changed
}

var warnedRepeater sync.Map // mode name -> struct{}: the old repeater_id was logged once

// lookupDef returns the def of mode name: a DMR+ connection ID gets the DMR+
// def, with the ID as its name.
func lookupDef(name string) (def, bool) {
	base := mode.BaseOf(name)
	for _, d := range defs {
		if d.name == base {
			d.name = name
			return d, true
		}
	}
	return def{}, false
}

func (d def) field(key string) (mode.Field, bool) {
	for _, f := range d.fields {
		if f.Key == key {
			return f, true
		}
	}
	return mode.Field{}, false
}

func (d def) validate(s mode.Settings) error {
	var errs []error
	if v := s.Get(KeyDMRID, ""); v != "" {
		if n, err := strconv.ParseUint(v, 10, 32); err != nil || n == 0 || n > 0xFFFFFF {
			errs = append(errs, fmt.Errorf("DMR ID %q is not valid", v))
		}
	}
	if _, ok := d.field(KeyAddress); !ok {
		// no address setting: an old default reflector is ignored
	} else if v := s.Get(KeyAddress, ""); v != "" {
		if _, p, err := splitAddr(v); err != nil {
			errs = append(errs, err)
		} else if d.name == mode.Beacon && p != 0 {
			errs = append(errs, errors.New("Beacon: enter the server address without a port; the port has its own field"))
		}
	}
	if _, ok := d.field(KeyPort); ok {
		if v := s.Get(KeyPort, ""); v != "" {
			if n, err := strconv.Atoi(v); err != nil || n < 1 || n > 65535 {
				errs = append(errs, fmt.Errorf("Server port %q is not valid (1 to 65535)", v))
			}
		}
	}
	if _, ok := d.field(KeyEchoRooms); ok {
		if _, err := ParseEchoRooms(s.Get(KeyEchoRooms, "")); err != nil {
			errs = append(errs, err)
		}
	}
	if d.hasStatics() {
		if _, err := ParseStatics(s.Get(KeyStatics, "")); err != nil {
			errs = append(errs, err)
		}
		if _, err := parseExtras(s.Get(KeyOptions, "")); err != nil {
			errs = append(errs, err)
		}
		if err := checkDashboardToken(s); err != nil {
			errs = append(errs, err)
		}
	} else if _, ok := d.field(KeyOptions); ok {
		if _, err := parseOptions(s.Get(KeyOptions, "")); err != nil {
			errs = append(errs, err)
		}
	}
	if _, ok := d.field(KeyTGIFToken); ok {
		if v := s.Get(KeyTGIFToken, ""); v != "" {
			if err := tgifapi.CheckToken(strings.TrimSpace(v)); err != nil {
				errs = append(errs, err)
			}
		}
	}
	for _, r := range s.Reflectors {
		if strings.TrimSpace(r.ID) == "" || strings.TrimSpace(r.Host) == "" {
			errs = append(errs, fmt.Errorf("reflector list entry %q needs a name and a host", r.ID))
		}
	}
	return errors.Join(errs...)
}

// ParseEchoRooms parses the Beacon "Echo rooms" setting: room numbers (1 to
// mode.DialTGMax) separated by commas or white space.
func ParseEchoRooms(v string) ([]uint32, error) {
	var out []uint32
	for _, f := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ';' || unicode.IsSpace(r) }) {
		n, err := strconv.ParseUint(f, 10, 32)
		if err != nil || n < 1 || n > mode.DialTGMax {
			return nil, fmt.Errorf("Echo rooms: %q is not a room number (1 to %d)", f, mode.DialTGMax)
		}
		out = append(out, uint32(n))
	}
	return out, nil
}

// splitAddr parses "host" or "host:port".
func splitAddr(s string) (string, int, error) {
	s = strings.TrimSpace(s)
	if i := strings.LastIndex(s, ":"); i > 0 && !strings.Contains(s[:i], ":") {
		p, err := strconv.Atoi(s[i+1:])
		if err != nil || p <= 0 || p > 65535 {
			return "", 0, fmt.Errorf("address %q has a bad port", s)
		}
		return s[:i], p, nil
	}
	if s == "" {
		return "", 0, errors.New("empty address")
	}
	return s, 0, nil
}

// parseOptions parses "key=value, key=value".
func parseOptions(s string) (map[string]string, error) {
	out := map[string]string{}
	for _, kv := range strings.Split(s, ",") {
		kv = strings.TrimSpace(kv)
		if kv == "" {
			continue
		}
		k, v, ok := strings.Cut(kv, "=")
		if !ok || strings.TrimSpace(k) == "" {
			return nil, fmt.Errorf("network option %q is not key=value", kv)
		}
		out[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	return out, nil
}

// netConfig builds the network's config and identity from the settings.
func (d def) netConfig(env mode.Env, s mode.Settings) (ctl.NetConfig, ctl.Identity, error) {
	// A saved options string of a mode without the field (BrandMeister,
	// TGIF) is ignored and not sent to the network.
	opts := map[string]string{}
	if d.hasStatics() {
		// DMR+: the extra options are client options and master OPTIONS
		// entries; the static talkgroups are written into the OPTIONS string.
		x, err := parseExtras(s.Get(KeyOptions, ""))
		if err != nil {
			return ctl.NetConfig{}, ctl.Identity{}, err
		}
		if opts, err = parseOptions(strings.Join(x.client, ",")); err != nil {
			return ctl.NetConfig{}, ctl.Identity{}, err
		}
		master, err := MasterOptions(env.RFBothSlots, env.RFSlot, s)
		if err != nil {
			return ctl.NetConfig{}, ctl.Identity{}, err
		}
		if _, ok := d.ipsc3(env, s); ok {
			// IPSC3 ignores TS1_n/TS2_n ("Options Ignored"): its statics
			// are the server's call channel. Only the other options go.
			master = strings.Join(x.master, ";")
			if tok := ipsc3DashboardOpt(s); tok != "" {
				if master != "" {
					master += ";"
				}
				master += tok
			}
		}
		if master != "" {
			opts["options"] = master
		}
	} else if _, ok := d.field(KeyOptions); ok {
		var err error
		if opts, err = parseOptions(s.Get(KeyOptions, "")); err != nil {
			return ctl.NetConfig{}, ctl.Identity{}, err
		}
	}
	// The BrandMeister mode on its Homebrew connection is a Homebrew client
	// (ctl.ModeDMR) to the BrandMeister master.
	hb := d.homebrewBM(env, s)
	cm := d.ctlMode
	if hb {
		cm = ctl.ModeDMR
	}
	cfg := ctl.NetConfig{Mode: cm, Enabled: true, Password: s.Get(KeyPassword, ""), Options: opts}
	if _, ok := d.field(KeyAddress); !ok {
		// an old default reflector is ignored
	} else if a := s.Get(KeyAddress, ""); a != "" {
		h, p, err := splitAddr(a)
		if err != nil {
			return ctl.NetConfig{}, ctl.Identity{}, err
		}
		cfg.Address, cfg.Port = h, p
		if hb && (p == 0 || p == bmRewindPort) {
			cfg.Port = bmHomebrewPort // the same master host, on its Homebrew port
		}
	}
	if _, ok := d.field(KeyPort); ok {
		if v := s.Get(KeyPort, strconv.Itoa(ctl.BeaconDefaultPort)); v != "" {
			p, err := strconv.Atoi(v)
			if err != nil || p < 1 || p > 65535 {
				return ctl.NetConfig{}, ctl.Identity{}, fmt.Errorf("server port %q is not valid", v)
			}
			cfg.Port = p
		}
	}
	if hb && cfg.Password == "" {
		return ctl.NetConfig{}, ctl.Identity{}, errors.New(BMPasswordNeed)
	}
	for _, f := range d.fields {
		if f.Key == mode.KeySlot && cm != ctl.ModeTGIF && cm != ctl.ModeBeacon && cm != ctl.ModeDMR {
			continue // the radio's slot, not a network option
		}
		switch f.Key {
		case KeyEchoRooms, KeyAppCaller, KeyShowTG, KeyTuneHold:
			continue // the node's own settings, not network options
		case KeyCallsign, KeyDMRID, KeyPassword, KeyAddress, KeyPort, KeyOptions, KeyStatics, KeyConnection, KeyBMAPIKey, KeyTGIFToken, KeyTimeslots, KeyOptionsFormat, KeyServer, KeyDashboardToken:
			continue
		}
		v := s.Get(f.Key, f.Default)
		if v == "" && f.StationDefault != "" {
			if n := env.StationID(f.StationDefault); n != 0 {
				v = strconv.FormatUint(uint64(n), 10)
			}
		}
		if v != "" {
			cfg.Options[f.Key] = v
		}
	}
	if cm == ctl.ModeBeacon {
		// Beacon is timeslot 2 only: a slot, timeslots or both-slot value saved before the fields went away has no effect.
		delete(cfg.Options, "slot")
		delete(cfg.Options, "rf_slots")
		cfg.Options["slot"] = "2"
		delete(cfg.Options, KeyTalkTG) // the former "Talk on": speech always goes to the room
	} else if env.RFBothSlots && (cm == ctl.ModeTGIF || cm == ctl.ModeDMR) {
		// The hat's two slots both go to this network: log in as a duplex
		// hotspot (slots byte '3') and keep the slot of each call.
		cfg.Options["rf_slots"] = "3"
		if env.RFSlot == 1 || env.RFSlot == 2 {
			// One slot only: the network's own slot is that one. The login
			// stays duplex (rptc_slots below).
			cfg.Options["slot"] = strconv.Itoa(env.RFSlot)
		}
	}
	if env.RFSplit && (cm == ctl.ModeTGIF || cm == ctl.ModeDMR) {
		// Split: a simplex hotspot on the network's TS2, whatever the
		// Timeslot setting says. The node carries it to its radio slot.
		cfg.Options["slot"] = "2"
	}
	if (cm == ctl.ModeTGIF || cm == ctl.ModeBeacon || cm == ctl.ModeDMR) && env.Hat.Set {
		// The hotspot details of the login come from the MMDVM hat.
		h := env.Hat
		cfg.Package = env.HatPackage // the hat's hardware name, as other hotspot software sends it
		cfg.Options["rx_freq"] = strconv.FormatUint(uint64(h.RXHz), 10)
		cfg.Options["tx_freq"] = strconv.FormatUint(uint64(h.TXHz), 10)
		cfg.Options["colour_code"] = strconv.Itoa(h.ColorCode)
		if h.PowerPct >= 0 {
			cfg.Options["power"] = strconv.Itoa(min(h.PowerPct, 99))
		}
		if h.TXHz != h.RXHz {
			// A duplex hat logs in with the duplex slots byte, as other hotspot software
			// does; BrandMeister closes (MSTCL) a login whose split
			// frequencies come with the simplex byte.
			cfg.Options["rptc_slots"] = "3"
		}
	}
	if _, ok := d.ipsc3(env, s); ok {
		ipsc3NetConfig(&cfg)
	}
	id, err := d.identity(env, s, hb)
	if err != nil {
		return ctl.NetConfig{}, ctl.Identity{}, err
	}
	if d.ctlMode == ctl.ModeYSF || d.ctlMode == ctl.ModeM17 || d.ctlMode == ctl.ModeNXDN || d.ctlMode == ctl.ModeP25 || d.ctlMode == ctl.ModeDStar {
		if id.Callsign == "" {
			return ctl.NetConfig{}, ctl.Identity{}, errors.New("set the station callsign or this mode's callsign")
		}
	}
	return cfg, id, nil
}

// identity is who the mode logs in as: the callsign, the DMR ID and, with an
// ESSID (Env.ESSID), the login (repeater) ID. hb says the connection is a Homebrew login.
func (d def) identity(env mode.Env, s mode.Settings, hb bool) (ctl.Identity, error) {
	id := ctl.Identity{Callsign: strings.ToUpper(s.Get(KeyCallsign, env.Callsign))}
	if v := s.Get(KeyDMRID, ""); v != "" {
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil {
			return ctl.Identity{}, fmt.Errorf("DMR ID %q is not valid", v)
		}
		id.DMRID = uint32(n)
	} else {
		id.DMRID = env.DMRID
	}
	if d.usesESSID() && (d.name != mode.BM || hb) {
		// The station ESSID, the same in every Timeslots.
		essid, err := ParseESSID(env.ESSID)
		if err != nil {
			return ctl.Identity{}, err
		}
		if essid != 0 && id.DMRID != 0 {
			id.RepeaterID = loginID(id.DMRID, essid)
		} else if old := s.Get(KeyRepeater, ""); old != "" {
			// A saved Hotspot ID that is not DMR ID + NN: still honored.
			n, err := strconv.ParseUint(old, 10, 32)
			if err != nil || n == 0 {
				return ctl.Identity{}, fmt.Errorf("saved Hotspot ID %q is not valid: set the ESSID in Settings > Station instead", old)
			}
			id.RepeaterID = uint32(n)
			if _, seen := warnedRepeater.LoadOrStore(d.name, struct{}{}); !seen {
				env.Logger().Warn(d.title+": using the old saved Hotspot ID; set the ESSID (two digits) in Settings > Station in its place", "repeater_id", n)
			}
		}
	}
	return id, nil
}

// BMDeviceID is the ID BrandMeister knows the BrandMeister mode's hotspot by
// on its Homebrew connection: exactly the ID the login sends, the DMR ID times
// 100 plus the ESSID, or the DMR ID when no ESSID is set. It is 0 with an
// error when the DMR ID is missing or not valid.
func BMDeviceID(env mode.Env, s mode.Settings) (uint32, error) {
	d, ok := lookupDef(mode.BM)
	if !ok {
		return 0, errors.New("the BrandMeister mode is not available")
	}
	id, err := d.identity(env, s, true)
	if err != nil {
		return 0, err
	}
	dev := id.DMRID
	if id.RepeaterID != 0 {
		dev = id.RepeaterID
	}
	if dev == 0 {
		return 0, errors.New("set the DMR ID first")
	}
	return dev, nil
}

// TGIFDeviceID is the ID TGIF knows the TGIF mode's hotspot by: exactly the ID the login sends, the DMR ID
// times 100 plus the station ESSID, or the DMR ID when no ESSID is set. It is 0 with an error when the DMR ID
// is missing or not valid.
func TGIFDeviceID(env mode.Env, s mode.Settings) (uint32, error) {
	d, ok := lookupDef(mode.TGIF)
	if !ok {
		return 0, errors.New("the TGIF mode is not available")
	}
	id, err := d.identity(env, s, true)
	if err != nil {
		return 0, err
	}
	dev := id.DMRID
	if id.RepeaterID != 0 {
		dev = id.RepeaterID
	}
	if dev == 0 {
		return 0, errors.New("set the DMR ID first")
	}
	return dev, nil
}

// netTarget maps a mode target to the network's target.
func (d def) netTarget(s mode.Settings, cfg ctl.NetConfig, t mode.Target) (ctl.Target, error) {
	id := strings.TrimSpace(t.ID)
	nt := ctl.Target{Name: t.Name, Host: t.Host, Port: t.Port, Slot: t.Slot, Private: t.Private}
	room := id
	if d.name == mode.YSF {
		id, nt.DGID = mode.SplitDGID(id)
		room = mode.JoinDGID(id, nt.DGID)
	}
	if nt.Host == "" {
		if r, ok := s.Reflector(id); ok {
			nt.Host, nt.Port = r.Host, r.Port
			if nt.Name == "" {
				nt.Name = r.Name
			}
		} else if d.target == targetM17 {
			if r, ok := s.Reflector(strings.Fields(id + " ")[0]); ok && id != "" {
				nt.Host, nt.Port = r.Host, r.Port
			}
		} else if d.target == targetDStar {
			if dt, err := dstar.ParseTarget(id); err == nil {
				if r, ok := s.Reflector(dt.Reflector); ok {
					nt.Host, nt.Port = r.Host, r.Port
					if nt.Name == "" || nt.Name == dt.Reflector { // a target saved before the reflectors had names
						nt.Name = r.Name
					}
				}
			}
		}
	}
	switch d.target {
	case targetTG:
		n, err := strconv.ParseUint(id, 10, 32)
		if err != nil || n == 0 || n > 0xFFFFFF {
			return ctl.Target{}, fmt.Errorf("%q is not a talkgroup number", t.ID)
		}
		nt.TG = uint32(n)
		if d.name == mode.BM && nt.TG == parrotTG {
			nt.Private = true // BrandMeister's Parrot is always a private call
		}
		if d.needsHost && nt.Host == "" {
			return ctl.Target{}, fmt.Errorf("talkgroup %d has no reflector address: add it to the reflector list", n)
		}
	case targetReflector:
		if id == "" && nt.Host == "" {
			return ctl.Target{}, errors.New("no reflector given")
		}
		if nt.Host == "" {
			h, p, err := splitAddr(id)
			if err != nil || p == 0 {
				return ctl.Target{}, fmt.Errorf("reflector %q is not in the reflector list and is not host:port", t.ID)
			}
			nt.Host, nt.Port = h, p
		}
		nt.Room = room
	case targetM17:
		f := strings.Fields(strings.ToUpper(id))
		if len(f) != 2 || len(f[1]) != 1 || f[1][0] < 'A' || f[1][0] > 'Z' {
			return ctl.Target{}, fmt.Errorf(`%q is not a reflector and module such as "M17-XXX B"`, t.ID)
		}
		nt.Room = f[0] + " " + f[1]
	case targetDStar:
		dt, err := dstar.ParseTarget(id)
		if err != nil {
			if errors.Is(err, dstar.ErrNoModule) {
				u := strings.ToUpper(id)
				return ctl.Target{}, fmt.Errorf(`%s needs a module: add its letter, such as "%s C"`, u, u)
			}
			return ctl.Target{}, fmt.Errorf(`%q is not a reflector and module such as "XRF757 A" or "REF001 C"`, t.ID)
		}
		if nt.Host == "" {
			return ctl.Target{}, fmt.Errorf("reflector %s has no address: add it to the reflector list, or wait for the D-Star host lists to download", dt.Reflector)
		}
		nt.Room = dt.String()
	}
	return nt, nil
}
