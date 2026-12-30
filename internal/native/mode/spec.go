package mode

import (
	"context"
	"errors"
	"fmt"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"log/slog"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// FieldKind says how the UI should edit a Field.
type FieldKind string

// Field kinds.
const (
	FieldText     FieldKind = "text"
	FieldNumber   FieldKind = "number"
	FieldPassword FieldKind = "password"
	FieldBool     FieldKind = "bool"
	FieldSelect   FieldKind = "select"
	// FieldList is free text of several lines, such as a list of node
	// numbers; the mode's Validate checks it.
	FieldList FieldKind = "list"
)

// Field is one setting of a mode.
type Field struct {
	Key      string    `json:"key"`
	Label    string    `json:"label"`
	Kind     FieldKind `json:"kind"`
	Required bool      `json:"required,omitempty"`
	// Secret fields are never returned by the control API. Saving an
	// empty value keeps the stored one.
	Secret bool `json:"secret,omitempty"`
	// WriteOnly marks a Secret the form shows as "Password set" (its label) with Replace
	// and Clear instead of an input (the QSO One password).
	WriteOnly bool     `json:"writeOnly,omitempty"`
	Default   string   `json:"default,omitempty"`
	Options   []string `json:"options,omitempty"` // FieldSelect choices
	// OptionLabels gives the UI a text for an option whose stored value
	// reads badly ("1" shows as "TS1 only"). An option without one shows as it is.
	OptionLabels map[string]string `json:"optionLabels,omitempty"`
	Help         string            `json:"help,omitempty"`
	Advanced     bool              `json:"advanced,omitempty"`
	// StationDefault names the station value this field falls back to when
	// left empty: StationCallsign, StationDMRID or StationNXDNID. A Required
	// field with a StationDefault is required only when the station has no
	// such value.
	StationDefault string `json:"stationDefault,omitempty"`
	// StationSuffix is added to the station value when the mode uses it
	// (EchoLink adds "-L" to the station callsign). The UI shows it in the
	// "from station" hint.
	StationSuffix string `json:"stationSuffix,omitempty"`
	// StationSuffixFrom names a FieldSelect of the same mode whose chosen
	// option ends in a suffix in parentheses, such as "Repeater (-R)". That
	// suffix replaces StationSuffix while the select holds such an option.
	StationSuffixFrom string `json:"stationSuffixFrom,omitempty"`
	// HostList names a host list (GET /api/hostlists?mode=<HostList>) the
	// UI offers as a picker for this text field: HostListBM,
	// HostListDMROther or HostListIPSC3. A pick fills the field with the list entry's host
	// (host:port when the list gives a port); the UI also keeps an
	// "Other..." choice to type a value. The saved value is always plain
	// text, so the field works the same without the list.
	HostList string `json:"hostList,omitempty"`
	// HatOnly marks a field that matters only when an MMDVM hat is fitted
	// (Env.Hat.Set): the UI hides it otherwise and the mode ignores it.
	HatOnly bool `json:"hatOnly,omitempty"`
	// Managed marks a field the UI edits somewhere else (the BrandMeister
	// card keeps its API key): the settings form leaves it out.
	Managed bool `json:"managed,omitempty"`
	// ShowIf names a FieldBool of the same mode: the UI shows this field
	// only while that one is on. "key=value" instead shows it only while
	// that field (of any kind) has that value. The value is kept and checked either way.
	ShowIf string `json:"showIf,omitempty"`
}

// BrandMeister connections (the BrandMeister mode's "connection" setting).
const (
	ConnRewind   = "rewind"   // Rewind / Open DMR Terminal: one talkgroup on one slot, no timeout
	ConnHomebrew = "homebrew" // a Homebrew (MMDVM hotspot) login: both slots, dynamic talkgroups
)

// BMConnection is the connection the BrandMeister mode uses: always Rewind
// with no hat; with a hat the "connection" setting, or when it is unset
// Homebrew, on a simplex hat as well as a duplex one.
func BMConnection(env Env, s Settings) string {
	if !env.Hat.Set {
		return ConnRewind
	}
	switch strings.ToLower(s.Get("connection", "")) {
	case ConnRewind:
		return ConnRewind
	case ConnHomebrew:
		return ConnHomebrew
	}
	return ConnHomebrew
}

// Host lists a Field can be picked from (Field.HostList).
const (
	HostListBM       = "bm"            // BrandMeister masters of the DMR list
	HostListDMROther = "dmr-other"     // the DMR list without BrandMeister, TGIF and the IPSC3 servers
	HostListIPSC3    = "ipsc3-masters" // the IPSC3 servers' addresses (an IPSC3 connection)
)

// Station values a Field can fall back to (Field.StationDefault).
const (
	StationCallsign = "callsign"
	StationDMRID    = "dmrId"
	StationNXDNID   = "nxdnId"
)

// Settings is what the operator saved for one mode.
type Settings struct {
	// Values holds the Field values by Key.
	Values map[string]string `json:"values,omitempty"`
	// Favorites are targets the operator saved for quick selection.
	Favorites []Target `json:"favorites,omitempty"`
	// Reflectors maps target IDs to addresses for modes that connect to a
	// host (YSF, P25, NXDN, M17), so a target can be picked by ID alone.
	Reflectors []Target `json:"reflectors,omitempty"`
	// Clear names Secret fields to delete from the saved settings. It is
	// only read by a save request (Spec.CheckClear, Spec.Merge); Merge
	// drops it, so it is never stored.
	Clear []string `json:"clear,omitempty"`
}

// Get returns the value of key, or def when it is unset or blank.
func (s Settings) Get(key, def string) string {
	if v, ok := s.Values[key]; ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return def
}

// Int returns key as an integer, or def when it is unset.
func (s Settings) Int(key string, def int) (int, error) {
	v := s.Get(key, "")
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf("%s: %q is not a whole number", key, v)
	}
	return n, nil
}

// Bool returns key as a boolean, or def when it is unset.
func (s Settings) Bool(key string, def bool) (bool, error) {
	v := s.Get(key, "")
	if v == "" {
		return def, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, fmt.Errorf("%s: %q is not true or false", key, v)
	}
	return b, nil
}

// Clone returns a deep copy.
func (s Settings) Clone() Settings {
	out := Settings{
		Favorites:  append([]Target(nil), s.Favorites...),
		Reflectors: append([]Target(nil), s.Reflectors...),
	}
	if s.Values != nil {
		out.Values = make(map[string]string, len(s.Values))
		for k, v := range s.Values {
			out.Values[k] = v
		}
	}
	return out
}

// Reflector looks id up in Reflectors (case-insensitive).
func (s Settings) Reflector(id string) (Target, bool) {
	for _, r := range s.Reflectors {
		if strings.EqualFold(strings.TrimSpace(r.ID), strings.TrimSpace(id)) {
			return r, true
		}
	}
	return Target{}, false
}

// Env is what the node gives every mode.
type Env struct {
	// Callsign is the station callsign.
	Callsign string
	// DMRID and NXDNID are the station's optional digital IDs (0 = unset).
	// A mode uses them when its own ID setting is empty.
	DMRID  uint32
	NXDNID uint32
	// Version is nodespot's own version, for the reports a mode sends
	// about itself (AllStar status reports). Empty: unknown.
	Version string
	// Log is where the mode logs. Never log a password.
	Log *slog.Logger
	// Now is the clock (time.Now when nil).
	Now func() time.Time
	// MD380 is the address of the software AMBE vocoder AMBE vocoder (DMR and YSF).
	MD380 string
	// MD380Timeout bounds one vocoder request (0 = the vocoder default).
	MD380Timeout time.Duration
	// AMBE, when set, is the AMBE vocoder every mode shares (an AMBE-3000
	// chip); MD380 is then not used.
	AMBE vocoder.AMBE
	// RFBothSlots is set when the node's duplex MMDVM hat sends both of its
	// slots to this mode (a DMR network): the login says so, calls of both
	// slots are delivered, and a call from RF goes out on the slot it came
	// in on (CallHeader.Slot in SendHeader).
	RFBothSlots bool
	// RFSlot limits a mode that runs on both slots (RFBothSlots) to one of
	// them, 1 or 2 (0: both). The login still says duplex; a call on the
	// other slot is not passed on in either direction, and every target
	// gets this slot.
	RFSlot int
	// RFSplit is set when the node's duplex MMDVM hat runs a different mode
	// on each timeslot (Split). The mode gets one slot and logs in as a
	// simplex hotspot; a DMR network always uses its own TS2, whichever
	// radio slot it runs on (the node translates the slot).
	RFSplit bool
	// ESSID is the station ESSID the DMR networks log in with: "" (none) or two digits, 01 to 99. The login
	// (repeater) ID is the DMR ID * 100 + ESSID, or the plain DMR ID with none. It is the same whatever the
	// Timeslots. BrandMeister over Rewind ignores it.
	ESSID string
	// Hat is the node's MMDVM hat, for the Homebrew login details (zero
	// value: no hat).
	Hat Hat
	// HatPackage is the hat's hardware name for the Homebrew login's package
	// field ("MMDVM_MMDVM_HS"), asked at each login because the modem
	// reports it only once it has opened. Nil or "": the client's default.
	// Not compared when the modes are rebuilt: a new name is used from the
	// next login.
	HatPackage func() string
	// Title is the name the operator gave a DMR+ connection, for the mode
	// built from it (empty for any other mode, which has a fixed title).
	Title string
	// IsBMMaster tells whether a master address (host name or IP, as typed)
	// is a BrandMeister master of the DMR host list. Nil: unknown, so no
	// master counts as BrandMeister.
	IsBMMaster func(host string) bool
	// BMDropDynamics drops, through the BrandMeister API (the node holds the
	// key), the dynamic talkgroups the master holds on network slot 1 or 2 of
	// the node's device; it blocks until done or ctx ends and reports
	// success. Only the BrandMeister mode with an API key uses it, at login on
	// the slots it has nothing to tune on. Nil: none.
	BMDropDynamics func(ctx context.Context, slot int) bool
	// TGName names a talkgroup of a DMR network (network is "bm" or "tgif")
	// from the downloaded talkgroup lists: "World-wide" for 91. Empty: the
	// list does not know it. Nil: no lists.
	TGName func(network, tg string) string
	// IPSC3 finds the IPSC3 server at a master address (host name or IP, as
	// typed): the downloaded directory and talkgroup lists, else the built-in
	// servers (KnownIPSC3, no talkgroups). Nil: only the built-in servers.
	IPSC3 func(host string) (IPSC3Server, bool)
}

// IPSC3Server finds the IPSC3 server at host through e.IPSC3, else among the
// built-in servers.
func (e Env) IPSC3Server(host string) (IPSC3Server, bool) {
	if e.IPSC3 != nil {
		if s, ok := e.IPSC3(host); ok {
			return s, true
		}
	}
	return KnownIPSC3Server(host)
}

// Hat is what a Homebrew master is told about the node's MMDVM hat in the
// login config packet: the frequencies as configured (without the board's
// trim offsets, as other hotspot software reports its frequencies), the
// color code and the power.
type Hat struct {
	// Set is true when the radio preset is mmdvm and a receive frequency is set.
	Set bool
	// RXHz and TXHz are the configured frequencies in Hz. A simplex hat has
	// TXHz = RXHz.
	RXHz, TXHz uint32
	ColorCode  int
	// PowerPct is the RF power as a percentage, 0 to 99; -1 when the hat has
	// no power setting.
	PowerPct int
}

// Logger returns e.Log, or a logger that discards.
func (e Env) Logger() *slog.Logger {
	if e.Log != nil {
		return e.Log
	}
	return slog.New(slog.DiscardHandler)
}

// Clock returns e.Now, or time.Now.
func (e Env) Clock() func() time.Time {
	if e.Now != nil {
		return e.Now
	}
	return time.Now
}

// Spec describes a mode: its settings and how to build it.
type Spec struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	// TargetLabel and TargetHelp tell the UI what a Target ID is for
	// this mode ("Node", "Talkgroup", ...).
	TargetLabel string  `json:"targetLabel"`
	TargetHelp  string  `json:"targetHelp,omitempty"`
	Fields      []Field `json:"fields"`
	// NeedsHost: targets need an address (from Reflectors or Target.Host).
	NeedsHost bool `json:"needsHost,omitempty"`
	// NeedsAMBE: the mode's voice is AMBE, which the software AMBE vocoder
	// encodes and decodes (the UI offers to install it).
	NeedsAMBE bool `json:"needsAmbe,omitempty"`
	// Experimental: the mode works but is little tried; the UI says so.
	Experimental bool `json:"experimental,omitempty"`
	// AMBEFor, when set, decides NeedsAMBE from the saved settings (the
	// echo test needs the vocoder only when its codec is AMBE). See
	// Spec.AMBENeeded.
	AMBEFor func(Settings) bool `json:"-"`
	// Legacy lists setting keys that older configs may still hold. They are
	// accepted and ignored, and dropped when the settings are next saved.
	Legacy []string `json:"-"`
	// Compat lists setting keys of older configs that are no longer fields
	// but are still honored: Check accepts them and a save keeps them.
	Compat []string `json:"-"`
	// Migrate rewrites older settings into the current ones at start (for
	// example a saved ID into the field that replaced it). stationDMRID is
	// the station's DMR ID (0 = unset). It reports whether it changed anything.
	Migrate func(s Settings, stationDMRID uint32) (Settings, bool) `json:"-"`
	// Normalize rewrites settings at every save (Merge), after the values are
	// merged: DMR+ moves hand-typed static talkgroups into its list (optional).
	Normalize func(Settings) Settings `json:"-"`
	// Needs lists settings that are required under the environment and
	// settings but not by the field list alone (optional).
	Needs func(Env, Settings) []Need `json:"-"`
	// Warn lists non-blocking remarks on the settings under the environment,
	// shown with the mode's settings (optional).
	Warn func(Env, Settings) []string `json:"-"`
	// Validate checks settings beyond Required fields (optional).
	Validate func(Settings) error `json:"-"`
	// New builds the mode from validated settings.
	New func(Env, Settings) (Mode, error) `json:"-"`
}

// Need is a setting that must be set, with the text that says why.
type Need struct {
	Field Field
	Msg   string
}

// AMBENeeded reports whether the mode needs the software AMBE vocoder with the
// settings s: AMBEFor when the spec has one, else NeedsAMBE.
func (sp Spec) AMBENeeded(s Settings) bool {
	if sp.AMBEFor != nil {
		return sp.AMBEFor(s)
	}
	return sp.NeedsAMBE
}

// Field returns the field with key.
func (sp Spec) Field(key string) (Field, bool) {
	for _, f := range sp.Fields {
		if f.Key == key {
			return f, true
		}
	}
	return Field{}, false
}

// StationValue returns the station value named by a Field.StationDefault
// as text ("" when the station has none).
func (e Env) StationValue(name string) string {
	switch name {
	case StationCallsign:
		return strings.ToUpper(strings.TrimSpace(e.Callsign))
	case StationDMRID, StationNXDNID:
		if n := e.StationID(name); n != 0 {
			return strconv.FormatUint(uint64(n), 10)
		}
	}
	return ""
}

// StationID returns the station ID named by a Field.StationDefault, or 0.
func (e Env) StationID(name string) uint32 {
	switch name {
	case StationDMRID:
		return e.DMRID
	case StationNXDNID:
		return e.NXDNID
	}
	return 0
}

// Missing returns the Required fields that have no value in s and no
// station fallback in env. A mode with none missing is ready to use.
func (sp Spec) Missing(env Env, s Settings) []Field {
	var out []Field
	for _, f := range sp.Fields {
		if f.Required && s.Get(f.Key, f.Default) == "" && env.StationValue(f.StationDefault) == "" {
			out = append(out, f)
		}
	}
	if sp.Needs != nil {
		for _, n := range sp.Needs(env, s) {
			if !slices.ContainsFunc(out, func(f Field) bool { return f.Key == n.Field.Key }) {
				out = append(out, n.Field)
			}
		}
	}
	return out
}

// Warnings returns the spec's non-blocking remarks on s under env.
func (sp Spec) Warnings(env Env, s Settings) []string {
	if sp.Warn == nil {
		return nil
	}
	return sp.Warn(env, s)
}

// MissingText says why each setting of Needs is required.
func (sp Spec) MissingText(env Env, s Settings) []string {
	var out []string
	if sp.Needs != nil {
		for _, n := range sp.Needs(env, s) {
			out = append(out, n.Msg)
		}
	}
	return out
}

// IsLegacy reports whether key is a Legacy setting.
func (sp Spec) IsLegacy(key string) bool {
	for _, k := range sp.Legacy {
		if k == key {
			return true
		}
	}
	return false
}

// Check validates s against the spec with no station values: a field with a
// StationDefault must be set. See CheckEnv.
func (sp Spec) Check(s Settings) error { return sp.CheckEnv(Env{}, s) }

// CheckEnv validates s against the spec: required fields, numbers,
// booleans, select choices, then Validate. A required field with a
// StationDefault may be empty when env has that station ID. All problems
// are reported together.
func (sp Spec) CheckEnv(env Env, s Settings) error {
	var errs []error
	for _, f := range sp.Fields {
		v := s.Get(f.Key, f.Default)
		if v == "" {
			if f.Required && env.StationValue(f.StationDefault) == "" {
				errs = append(errs, fmt.Errorf("%s: %s is required", sp.Title, f.Label))
			}
			continue
		}
		switch f.Kind {
		case FieldNumber:
			if _, err := strconv.Atoi(v); err != nil {
				errs = append(errs, fmt.Errorf("%s: %s must be a whole number", sp.Title, f.Label))
			}
		case FieldBool:
			if _, err := strconv.ParseBool(v); err != nil {
				errs = append(errs, fmt.Errorf("%s: %s must be true or false", sp.Title, f.Label))
			}
		case FieldSelect:
			ok := false
			for _, o := range f.Options {
				if strings.EqualFold(o, v) {
					ok = true
				}
			}
			if !ok {
				errs = append(errs, fmt.Errorf("%s: %s must be one of %s", sp.Title, f.Label, strings.Join(f.Options, ", ")))
			}
		}
	}
	if sp.Needs != nil {
		for _, n := range sp.Needs(env, s) {
			errs = append(errs, fmt.Errorf("%s: %s", sp.Title, n.Msg))
		}
	}
	for k := range s.Values {
		if _, ok := sp.Field(k); !ok && !sp.IsLegacy(k) && !slices.Contains(sp.Compat, k) {
			errs = append(errs, fmt.Errorf("%s: unknown setting %q", sp.Title, k))
		}
	}
	if len(errs) == 0 && sp.Validate != nil {
		if err := sp.Validate(s); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", sp.Title, err))
		}
	}
	return errors.Join(errs...)
}

// BlankSecrets returns the required Secret fields that are blank in s.
func (sp Spec) BlankSecrets(s Settings) []Field {
	var out []Field
	for _, f := range sp.Fields {
		if f.Required && f.Secret && strings.TrimSpace(s.Values[f.Key]) == "" {
			out = append(out, f)
		}
	}
	return out
}

// CheckSaved is CheckEnv for settings kept in the node config, where a
// required password may be blank: cleared in Settings, or restored from a
// backup that had none. Such a mode reports the password missing and does
// not start (Build runs CheckEnv), but its other settings are kept.
func (sp Spec) CheckSaved(env Env, s Settings) error {
	blank := sp.BlankSecrets(s)
	if len(blank) == 0 {
		return sp.CheckEnv(env, s)
	}
	chk := s.Clone()
	if chk.Values == nil {
		chk.Values = map[string]string{}
	}
	for _, f := range blank {
		chk.Values[f.Key] = "-"
	}
	return sp.CheckEnv(env, chk)
}

// Redact returns s with every Secret field blanked, for the control API.
// A blank secret that is set reads as "set" in the second return value.
func (sp Spec) Redact(s Settings) (Settings, map[string]bool) {
	out := s.Clone()
	set := map[string]bool{}
	for _, f := range sp.Fields {
		if !f.Secret {
			continue
		}
		if out.Values[f.Key] != "" {
			set[f.Key] = true
		}
		delete(out.Values, f.Key)
	}
	return out, set
}

// CheckClear validates upd.Clear: every key must be a Secret field of the
// spec, and upd must not set a new value for it at the same time.
func (sp Spec) CheckClear(upd Settings) error {
	for _, k := range upd.Clear {
		if f, ok := sp.Field(k); !ok || !f.Secret {
			return fmt.Errorf("%s: %q is not a saved password", sp.Title, k)
		}
		if strings.TrimSpace(upd.Values[k]) != "" {
			return fmt.Errorf("%s: cannot set and clear %q in one save", sp.Title, k)
		}
	}
	return nil
}

// Merge applies an update from the control API onto old: secrets left
// blank in upd keep their old values, except those named in upd.Clear
// (checked by CheckClear; others are ignored here), which are removed. An
// update with no values and a Clear list changes nothing else.
// Favorites and Reflectors are taken
// from upd when it has them (nil keeps the old list).
func (sp Spec) Merge(old, upd Settings) Settings {
	out := upd.Clone()
	if out.Values == nil {
		out.Values = map[string]string{}
	}
	for _, f := range sp.Fields {
		if f.Secret && strings.TrimSpace(out.Values[f.Key]) == "" && old.Values[f.Key] != "" && !slices.Contains(upd.Clear, f.Key) {
			out.Values[f.Key] = old.Values[f.Key]
		}
	}
	out.Clear = nil
	for _, k := range sp.Compat {
		if _, set := upd.Values[k]; !set && old.Values[k] != "" {
			out.Values[k] = old.Values[k]
		}
	}
	if len(upd.Values) == 0 && len(upd.Clear) > 0 {
		// A request that only clears passwords leaves every other value as it is.
		for k, v := range old.Values {
			if !slices.Contains(upd.Clear, k) {
				out.Values[k] = v
			}
		}
	}
	for k, v := range out.Values {
		if strings.TrimSpace(v) == "" || sp.IsLegacy(k) {
			delete(out.Values, k)
		}
	}
	// A managed value is edited by its own card, never by the form: a form
	// that was loaded before the card changed it must not undo the change.
	for _, f := range sp.Fields {
		if f.Managed && !f.Secret {
			if v := old.Values[f.Key]; v != "" {
				out.Values[f.Key] = v
			} else {
				delete(out.Values, f.Key)
			}
		}
	}
	if upd.Favorites == nil {
		out.Favorites = append([]Target(nil), old.Favorites...)
	}
	if upd.Reflectors == nil {
		out.Reflectors = append([]Target(nil), old.Reflectors...)
	}
	if sp.Normalize != nil {
		out = sp.Normalize(out)
	}
	return out
}

// Secrets returns every non-empty secret value in s, so a logger can scrub
// them.
func (sp Spec) Secrets(s Settings) []string {
	var out []string
	for _, f := range sp.Fields {
		if f.Secret && s.Values[f.Key] != "" {
			out = append(out, s.Values[f.Key])
		}
	}
	return out
}

var (
	regMu sync.RWMutex
	reg   = map[string]Spec{}
	fams  = map[string]Family{}
)

// Family is a mode kind with any number of user-defined instances (the DMR+
// connections): it registers no Spec of its own, but builds one for each ID
// of the family.
type Family struct {
	// Base is the mode ID of the first instance (DMR).
	Base string
	// Title is the title of the instance with the Base ID when no better
	// one is given.
	Title string
	// Make builds the spec of instance id titled title.
	Make func(id, title string) Spec
}

// Register adds a mode. Mode packages call it from init. It panics on a
// duplicate or incomplete spec.
func Register(sp Spec) {
	if sp.Name == "" || sp.New == nil {
		panic("mode: Register needs a Name and New")
	}
	regMu.Lock()
	defer regMu.Unlock()
	if _, dup := reg[sp.Name]; dup {
		panic("mode: duplicate " + sp.Name)
	}
	reg[sp.Name] = sp
}

// RegisterFamily adds a mode family (see Family). It panics on a duplicate or
// incomplete family.
func RegisterFamily(f Family) {
	if f.Base == "" || f.Make == nil {
		panic("mode: RegisterFamily needs a Base and Make")
	}
	regMu.Lock()
	defer regMu.Unlock()
	if _, dup := fams[f.Base]; dup {
		panic("mode: duplicate family " + f.Base)
	}
	fams[f.Base] = f
}

// Lookup returns the spec of a registered mode, or of a DMR+ connection ID
// ("dmr" or "dmr:<slug>"). A connection's spec is titled by its ID ("DMR+" for
// the first one), since the registry does not know the names the operator
// gave: use LookupNamed where the name is at hand. The settings, checks and
// secrets are the same for every connection.
func Lookup(name string) (Spec, bool) {
	return LookupNamed(name, "")
}

// LookupNamed is Lookup with the title of a connection (its name). The title
// is ignored for a mode that is not a connection.
func LookupNamed(name, title string) (Spec, bool) {
	regMu.RLock()
	defer regMu.RUnlock()
	if sp, ok := reg[name]; ok {
		return sp, true
	}
	f, ok := fams[BaseOf(name)]
	if !ok || !IsDMRPlus(name) {
		return Spec{}, false
	}
	if title == "" {
		title = name
		if name == f.Base {
			title = f.Title
		}
	}
	return f.Make(name, title), true
}

// order is the display order; unknown names sort after it by name.
var order = []string{AllStar, EchoLink, BM, TGIF, DMR, YSF, P25, NXDN, M17, DStar, Beacon, EchoTest}

// Specs returns every registered mode in display order. The members of a
// family (the DMR+ connections) are not part of it: see SpecsFor.
func Specs() []Spec { return SpecsFor(nil) }

// SpecsFor returns every registered mode in display order, with one spec for
// each of conns (titled by its name) where the family goes, after TGIF.
func SpecsFor(conns []Connection) []Spec {
	regMu.RLock()
	defer regMu.RUnlock()
	rank := func(n string) int {
		for i, o := range order {
			if o == n {
				return i
			}
		}
		return len(order)
	}
	out := make([]Spec, 0, len(reg)+len(conns))
	for _, sp := range reg {
		out = append(out, sp)
	}
	sort.Slice(out, func(i, j int) bool {
		ri, rj := rank(out[i].Name), rank(out[j].Name)
		if ri != rj {
			return ri < rj
		}
		return out[i].Name < out[j].Name
	})
	var fam []Spec
	for _, c := range conns {
		if f, ok := fams[BaseOf(c.ID)]; ok && IsDMRPlus(c.ID) {
			fam = append(fam, f.Make(c.ID, c.Name))
		}
	}
	if len(fam) == 0 {
		return out
	}
	at := len(out)
	for i, sp := range out {
		if rank(sp.Name) > rank(DMR) {
			at = i
			break
		}
	}
	return append(out[:at], append(fam, out[at:]...)...)
}

// Build checks s and builds the named mode.
func Build(name string, env Env, s Settings) (Mode, error) {
	sp, ok := LookupNamed(name, env.Title)
	if !ok {
		return nil, fmt.Errorf("mode %q is not available", name)
	}
	if err := sp.CheckEnv(env, s); err != nil {
		return nil, err
	}
	m, err := sp.New(env, s)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", sp.Title, err)
	}
	return m, nil
}
