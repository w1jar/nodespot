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

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/native/mode"

	// The networks register themselves with internal/dv/network.
	_ "github.com/w1jar/nodespot/internal/dv/network/bm"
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
	KeyESSID    = "essid"       // two digits added to the DMR ID: the login ID is DMR ID * 100 + ESSID
	KeyRepeater = "repeater_id" // the saved login ID of older configs (see migrateRepeaterID)
	KeyAddress  = "address"     // host or host:port of the master
	KeyOptions  = "options"     // extra network options, "key=value, key=value"
	// KeyConnection picks how the BrandMeister mode connects with an MMDVM hat: mode.ConnRewind or mode.ConnHomebrew.
	KeyConnection = "connection"
	// KeyBMAPIKey is the BrandMeister API key of the SelfCare account (a secret). Only the BrandMeister
	// card uses it, to manage the device's static talkgroups; it never reaches the network client.
	KeyBMAPIKey = "bm_api_key"
	// KeyTimeslots limits a DMR network on both slots of a duplex hat to one.
	KeyTimeslots = "timeslots"
	// KeyDMRDialPrefix and KeyDMRUnlinkTG are the talkgroups a DMR radio on
	// an MMDVM hat uses to link and unlink a YSF or NXDN reflector.
	KeyDMRDialPrefix = "dmr_dial_prefix"
	KeyDMRUnlinkTG   = "dmr_unlink_tg"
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
)

// def is one DV mode.
type def struct {
	name, title string
	ctlMode     string
	login       bool // logs in to a master (DMR networks)
	target      targetKind
	needsHost   bool // a target must resolve to a host (P25)
	ambe        bool // the network carries AMBE voice, so the software AMBE vocoder is needed
	label, help string
	fields      []mode.Field
	legacy      []string // setting keys of older configs, ignored (see mode.Spec.Legacy)
	check       func(mode.Settings) error
}

var dmrIDField = mode.Field{Key: KeyDMRID, Label: "DMR ID", Kind: mode.FieldNumber, Required: true,
	StationDefault: mode.StationDMRID, Help: "Your 7-digit DMR radio ID."}

// essidField is the optional two-digit suffix of the Homebrew login ID.
var essidField = mode.Field{Key: KeyESSID, Label: "ESSID", Kind: mode.FieldNumber,
	Help: "Two digits added to your DMR ID to give this hotspot its own ID (for example a second hotspot). Leave empty to use the DMR ID."}

// bmESSIDField is the ESSID of the BrandMeister mode: only a Homebrew login uses it.
var bmESSIDField = func() mode.Field {
	f := essidField
	f.HatOnly = true
	f.Help += " Used by the Homebrew connection only."
	return f
}()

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
	"On a simplex hat the choice makes little difference. Left on Automatic, a duplex hat uses Homebrew and a simplex hat uses Rewind."

var bmConnectionField = mode.Field{Key: KeyConnection, Label: "Connection", Kind: mode.FieldSelect,
	Options: []string{mode.ConnHomebrew, mode.ConnRewind}, HatOnly: true, Help: BMConnectionHelp}

// bmAPIKeyField is edited by the BrandMeister card, not by the settings form (Managed).
var bmAPIKeyField = mode.Field{Key: KeyBMAPIKey, Label: "BrandMeister API key", Kind: mode.FieldPassword, Secret: true, Managed: true, HatOnly: true,
	Help: "Created in BrandMeister SelfCare, Profile settings, API keys. Used only to manage this hotspot's static talkgroups."}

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

// The defaults and limits of the DMR radio numbers; the same as rf's
// DefaultDialPrefix, DefaultUnlinkTG, MaxDialPrefix and EchoTG (rf cannot be
// imported here; the node tests check they agree).
const (
	refDialPrefix = 7
	refUnlinkTG   = 4000
	maxDialPrefix = 166 // prefix*100000+99999 must fit in 24 bits
	echoTG        = 9990
)

// dmrDialPrefixField and dmrUnlinkTGField are the numbers of a DMR radio
// talking to a YSF or NXDN reflector (see rf.Reflector).
var dmrDialPrefixField = mode.Field{Key: KeyDMRDialPrefix, Label: "DMR dial prefix", Kind: mode.FieldNumber,
	Default: strconv.Itoa(refDialPrefix), HatOnly: true, Advanced: true,
	Help: "On a DMR radio, this prefix and a five-digit reflector number link that reflector (7 and 12345: TG 712345)."}

var dmrUnlinkTGField = mode.Field{Key: KeyDMRUnlinkTG, Label: "DMR unlink talkgroup", Kind: mode.FieldNumber,
	Default: strconv.Itoa(refUnlinkTG), HatOnly: true, Advanced: true,
	Help: "On a DMR radio, a call to this talkgroup unlinks the reflector."}

// ReflectorRadio is the dial prefix and the unlink talkgroup a mode's
// settings give a DMR radio (the defaults when unset or not valid).
func ReflectorRadio(s mode.Settings) (prefix, unlink uint32) {
	prefix, unlink = refDialPrefix, refUnlinkTG
	if p, err := parseDialPrefix(s.Get(KeyDMRDialPrefix, "")); err == nil && p != 0 {
		prefix = p
	}
	if u, err := parseUnlinkTG(s.Get(KeyDMRUnlinkTG, ""), prefix); err == nil && u != 0 {
		unlink = u
	}
	return prefix, unlink
}

// parseDialPrefix parses a DMR dial prefix: 1 to 167, so that prefix and
// five digits stay within 24 bits. "" is 0, nil (the default).
func parseDialPrefix(v string) (uint32, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, nil
	}
	n, err := strconv.ParseUint(v, 10, 32)
	if err != nil || n < 1 || n > maxDialPrefix {
		return 0, fmt.Errorf("DMR dial prefix %q is not valid: use a number from 1 to %d", v, maxDialPrefix)
	}
	return uint32(n), nil
}

// parseUnlinkTG parses a DMR unlink talkgroup: 1 to 16777215, not the echo
// test and not a talkgroup that the dial prefix uses. "" is 0, nil.
func parseUnlinkTG(v string, prefix uint32) (uint32, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, nil
	}
	n, err := strconv.ParseUint(v, 10, 32)
	if err != nil || n < 1 || n > 0xFFFFFF {
		return 0, fmt.Errorf("DMR unlink talkgroup %q is not valid: use a number from 1 to 16777215", v)
	}
	if n == echoTG {
		return 0, fmt.Errorf("DMR unlink talkgroup %d is the echo test: use another number", n)
	}
	if lo := uint64(prefix) * 100000; prefix != 0 && n >= lo && n <= lo+99999 {
		return 0, fmt.Errorf("DMR unlink talkgroup %d is in the dial range of prefix %d (%d to %d): use another number", n, prefix, lo, lo+99999)
	}
	return uint32(n), nil
}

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

var defs = []def{
	{
		ambe: true, name: mode.BM, title: "BrandMeister", ctlMode: ctl.ModeBM, login: true, target: targetTG,
		label: "Talkgroup", help: "A BrandMeister talkgroup number. 9990 is the Parrot.",
		fields: []mode.Field{
			dmrIDField,
			bmESSIDField,
			callsignField(false),
			bmConnectionField,
			timeslotsField,
			bmAPIKeyField,
			{Key: KeyPassword, Label: "Hotspot password", Kind: mode.FieldPassword, Required: true, Secret: true,
				Help: "The hotspot security password from your BrandMeister self-care page."},
			{Key: KeyAddress, Label: "Master server", Kind: mode.FieldText, Required: true, HostList: mode.HostListBM,
				Help: "The BrandMeister master closest to you. Rewind uses port 54006 and Homebrew 62031, unless you type host:port."},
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
			essidField,
			callsignField(false),
			{Key: KeyPassword, Label: "Hotspot password", Kind: mode.FieldPassword, Required: true, Secret: true,
				Help: "The hotspot security password from your TGIF profile."},
			advanced(KeyAddress, "Master server", mode.FieldText, "", "Leave empty for the TGIF master (tgif.network, port 62031)."),
			timeslotsField,
			slotField,
		},
	},
	{
		ambe: true, name: mode.DMR, title: "DMR+", ctlMode: ctl.ModeDMR, login: true, target: targetTG,
		label: "Talkgroup", help: "A talkgroup number on the master.",
		fields: []mode.Field{
			dmrIDField,
			essidField,
			callsignField(false),
			{Key: KeyPassword, Label: "Master password", Kind: mode.FieldPassword, Secret: true},
			{Key: KeyAddress, Label: "Master server", Kind: mode.FieldText, Required: true, HostList: mode.HostListDMROther,
				Help: "A Homebrew (MMDVM) master, host or host:port (port 62031 when none is given)."},
			timeslotsField,
			dmrSlotField,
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
			dmrDialPrefixField,
			dmrUnlinkTGField,
			optionsField,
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
			dmrDialPrefixField,
			dmrUnlinkTGField,
			optionsField,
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
		},
		legacy: []string{KeyAddress},
	},
}

func init() {
	for _, d := range defs {
		mode.Register(d.spec())
	}
}

func (d def) spec() mode.Spec {
	return mode.Spec{
		Name: d.name, Title: d.title, TargetLabel: d.label, TargetHelp: d.help,
		Fields: d.fields, Legacy: d.legacy, NeedsHost: d.needsHost || d.target == targetReflector, NeedsAMBE: d.ambe,
		Validate: func(s mode.Settings) error { return d.validate(s) },
		Compat:   d.compat(), Migrate: d.migrate(), Needs: d.needs, Warn: d.warn, Normalize: d.normalize(),
		New: func(env mode.Env, s mode.Settings) (mode.Mode, error) {
			return New(d.name, env, s, Options{})
		},
	}
}

// BMPasswordNeed is the text shown when the DMR mode points at a BrandMeister
// master and has no password.
const BMPasswordNeed = "Set the hotspot security password from BrandMeister SelfCare"

// BMHatWarning is shown when the DMR mode logs in to a BrandMeister master
// and the node has no MMDVM hat.
const BMHatWarning = "BrandMeister limits Homebrew logins from nodes without an MMDVM hat: audio can stop after the first transmission. Use the BrandMeister mode instead."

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

// hasESSID is true for the Homebrew modes (TGIF, DMR), which log in as a repeater ID.
func (d def) hasESSID() bool { _, ok := d.field(KeyESSID); return ok }

// hasRepeater is true for the modes that migrate a saved repeater_id (TGIF, DMR).
func (d def) hasRepeater() bool { return d.hasESSID() && d.name != mode.BM }

func (d def) compat() []string {
	if d.hasRepeater() {
		return []string{KeyRepeater}
	}
	return nil
}

// hasStatics is true for DMR+, whose static talkgroups travel in the login OPTIONS.
func (d def) hasStatics() bool { return d.name == mode.DMR }

// normalize is the step of a settings save: DMR+ moves hand-typed TS1_n and
// TS2_n options into its static talkgroup list.
func (d def) normalize() func(mode.Settings) mode.Settings {
	if !d.hasStatics() {
		return nil
	}
	return FoldStatics
}

func (d def) migrate() func(mode.Settings, uint32) (mode.Settings, bool) {
	if !d.hasRepeater() {
		return nil
	}
	return func(s mode.Settings, station uint32) (mode.Settings, bool) { return migrateRepeaterID(s, station) }
}

// parseESSID parses an ESSID: one or two digits, 1 to 99. "" is no ESSID (0, nil).
func parseESSID(v string) (uint32, error) {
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

// loginID is the repeater ID a Homebrew login uses: DMR ID * 100 + ESSID, as
// Pi-Star and MMDVMHost do, or the plain DMR ID with no ESSID (0).
func loginID(dmrID, essid uint32) uint32 {
	if essid == 0 {
		return dmrID
	}
	return dmrID*100 + essid
}

// migrateRepeaterID moves a saved repeater_id of older configs into the ESSID
// field: DMR ID * 100 + NN (NN 1 to 99) becomes ESSID NN, and the plain DMR ID
// becomes empty. Any other value stays (honored as a fallback, see netConfig).
func migrateRepeaterID(s mode.Settings, station uint32) (mode.Settings, bool) {
	raw, has := s.Values[KeyRepeater]
	if !has {
		return s, false
	}
	out := s.Clone()
	rid, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 32)
	if strings.TrimSpace(raw) == "" {
		delete(out.Values, KeyRepeater)
		return out, true
	}
	if err != nil {
		return s, false
	}
	dmr := uint64(station)
	if v := s.Get(KeyDMRID, ""); v != "" {
		if n, err := strconv.ParseUint(v, 10, 32); err == nil {
			dmr = n
		}
	}
	if dmr == 0 {
		return s, false
	}
	switch {
	case rid == dmr:
		delete(out.Values, KeyRepeater)
	case rid > dmr*100 && rid <= dmr*100+99:
		if s.Get(KeyESSID, "") == "" {
			out.Values[KeyESSID] = fmt.Sprintf("%02d", rid-dmr*100)
		}
		delete(out.Values, KeyRepeater)
	default:
		return s, false
	}
	return out, true
}

var warnedRepeater sync.Map // mode name -> struct{}: the old repeater_id was logged once

func lookupDef(name string) (def, bool) {
	for _, d := range defs {
		if d.name == name {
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
	if d.hasESSID() {
		if _, err := parseESSID(s.Get(KeyESSID, "")); err != nil {
			errs = append(errs, err)
		}
	}
	if _, ok := d.field(KeyAddress); !ok {
		// no address setting: an old default reflector is ignored
	} else if v := s.Get(KeyAddress, ""); v != "" {
		if _, _, err := splitAddr(v); err != nil {
			errs = append(errs, err)
		}
	}
	if _, ok := d.field(KeyDMRDialPrefix); ok {
		p, err := parseDialPrefix(s.Get(KeyDMRDialPrefix, ""))
		if err != nil {
			errs = append(errs, err)
			p = 0
		}
		if p == 0 {
			p = refDialPrefix
		}
		if _, err := parseUnlinkTG(s.Get(KeyDMRUnlinkTG, ""), p); err != nil {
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
	} else if _, ok := d.field(KeyOptions); ok {
		if _, err := parseOptions(s.Get(KeyOptions, "")); err != nil {
			errs = append(errs, err)
		}
	}
	for _, r := range s.Reflectors {
		if strings.TrimSpace(r.ID) == "" || strings.TrimSpace(r.Host) == "" {
			errs = append(errs, fmt.Errorf("reflector list entry %q needs a name and a host", r.ID))
		}
	}
	return errors.Join(errs...)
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
		master, err := MasterOptions(env.RFBothSlots, s)
		if err != nil {
			return ctl.NetConfig{}, ctl.Identity{}, err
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
	if hb && cfg.Password == "" {
		return ctl.NetConfig{}, ctl.Identity{}, errors.New(BMPasswordNeed)
	}
	for _, f := range d.fields {
		switch f.Key {
		case KeyCallsign, KeyDMRID, KeyPassword, KeyAddress, KeyOptions, KeyStatics, KeyESSID, KeyConnection, KeyBMAPIKey, KeyTimeslots, KeyDMRDialPrefix, KeyDMRUnlinkTG:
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
	if env.RFBothSlots && (cm == ctl.ModeTGIF || cm == ctl.ModeDMR) {
		// The hat's two slots both go to this network: log in as a duplex
		// hotspot (slots byte '3') and keep the slot of each call.
		cfg.Options["rf_slots"] = "3"
		if env.RFSlot == 1 || env.RFSlot == 2 {
			// One slot only: the network's own slot is that one. The login
			// stays duplex (rptc_slots below).
			cfg.Options["slot"] = strconv.Itoa(env.RFSlot)
		}
	}
	if (cm == ctl.ModeTGIF || cm == ctl.ModeDMR) && env.Hat.Set {
		// The hotspot details of the login come from the MMDVM hat.
		h := env.Hat
		cfg.Options["rx_freq"] = strconv.FormatUint(uint64(h.RXHz), 10)
		cfg.Options["tx_freq"] = strconv.FormatUint(uint64(h.TXHz), 10)
		cfg.Options["colour_code"] = strconv.Itoa(h.ColorCode)
		if h.PowerPct >= 0 {
			cfg.Options["power"] = strconv.Itoa(min(h.PowerPct, 99))
		}
		if h.TXHz != h.RXHz {
			// A duplex hat logs in with the duplex slots byte, as MMDVMHost
			// does; BrandMeister closes (MSTCL) a login whose split
			// frequencies come with the simplex byte.
			cfg.Options["rptc_slots"] = "3"
		}
	}
	id, err := d.identity(env, s, hb)
	if err != nil {
		return ctl.NetConfig{}, ctl.Identity{}, err
	}
	if d.ctlMode == ctl.ModeYSF || d.ctlMode == ctl.ModeM17 || d.ctlMode == ctl.ModeNXDN || d.ctlMode == ctl.ModeP25 {
		if id.Callsign == "" {
			return ctl.NetConfig{}, ctl.Identity{}, errors.New("set the station callsign or this mode's callsign")
		}
	}
	return cfg, id, nil
}

// identity is who the mode logs in as: the callsign, the DMR ID and, with an
// ESSID, the login (repeater) ID. hb says the connection is a Homebrew login.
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
	if d.hasESSID() && (d.name != mode.BM || hb) {
		essid, err := parseESSID(s.Get(KeyESSID, ""))
		if err != nil {
			return ctl.Identity{}, err
		}
		if essid != 0 && id.DMRID != 0 {
			id.RepeaterID = loginID(id.DMRID, essid)
		} else if old := s.Get(KeyRepeater, ""); old != "" {
			// A saved Hotspot ID that is not DMR ID + NN: still honored.
			n, err := strconv.ParseUint(old, 10, 32)
			if err != nil || n == 0 {
				return ctl.Identity{}, fmt.Errorf("saved Hotspot ID %q is not valid: set an ESSID instead", old)
			}
			id.RepeaterID = uint32(n)
			if _, seen := warnedRepeater.LoadOrStore(d.name, struct{}{}); !seen {
				env.Logger().Warn(d.title+": using the old saved Hotspot ID; set an ESSID (two digits) in its place", "repeater_id", n)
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

// netTarget maps a mode target to the network's target.
func (d def) netTarget(s mode.Settings, cfg ctl.NetConfig, t mode.Target) (ctl.Target, error) {
	id := strings.TrimSpace(t.ID)
	nt := ctl.Target{Name: t.Name, Host: t.Host, Port: t.Port, Slot: t.Slot, Private: t.Private}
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
		}
	}
	switch d.target {
	case targetTG:
		n, err := strconv.ParseUint(id, 10, 32)
		if err != nil || n == 0 || n > 0xFFFFFF {
			return ctl.Target{}, fmt.Errorf("%q is not a talkgroup number", t.ID)
		}
		nt.TG = uint32(n)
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
		nt.Room = id
	case targetM17:
		f := strings.Fields(strings.ToUpper(id))
		if len(f) != 2 || len(f[1]) != 1 || f[1][0] < 'A' || f[1][0] > 'Z' {
			return ctl.Target{}, fmt.Errorf(`%q is not a reflector and module such as "M17-XXX B"`, t.ID)
		}
		nt.Room = f[0] + " " + f[1]
	}
	return nt, nil
}
