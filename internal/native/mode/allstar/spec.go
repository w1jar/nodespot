// Package allstar is the AllStar mode: an IAX2 link to one AllStar node,
// placed by us or, when turned on, accepted from a node that calls us, with
// the node kept registered with AllStarLink while the mode runs, active or
// in the background.
package allstar

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/w1jar/nodespot/internal/native/iax2"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/register"
	"github.com/w1jar/nodespot/internal/native/statpost"
)

// Setting keys.
const (
	KeyNode         = "node"
	KeyPassword     = "password"
	KeyRegister     = "register"
	KeyKeepReg      = "register_always"
	KeyRegisterURL  = "register_url"
	KeyIntervalS    = "register_interval_s"
	KeyStatPost     = "statpost"
	KeyStatPostURL  = "statpost_url"
	KeyStatPostS    = "statpost_time_s"
	KeyLinkWaitS    = "link_wait_s"
	KeyReconnect    = "reconnect"
	KeyIAXPort      = "iax_port"
	KeyNodeDomain   = "node_domain"
	KeyInbound      = "inbound"
	KeyInboundWho   = "inbound_who"
	KeyInboundAllow = "inbound_allow"
	KeyInboundBlock = "inbound_block"
	KeyInboundApps  = "inbound_apps"
	KeyMonitor      = "monitor_nodes"
	KeyCallHang     = "call_hang"
	KeyTuneHold     = "tune_hold"
	// keyScanSkip is the "Never scan these nodes" list of 1.6.2 to 1.6.5,
	// whose scan links were removed: a saved value is ignored.
	keyScanSkip     = "scan_skip"
	defaultLinkWait = 90
)

// Who may link in (KeyInboundWho).
const (
	WhoAnyone = "Anyone"
	WhoBlock  = "Anyone except the block list"
	WhoAllow  = "Only the allow list"
)

// maxListEntries bounds the allow and block lists.
const maxListEntries = 1000

func init() { mode.Register(Spec()) }

// Spec describes the AllStar mode.
func Spec() mode.Spec {
	return mode.Spec{
		Name:        mode.AllStar,
		Title:       "ASL",
		TargetLabel: "Node",
		TargetHelp:  "The ASL node number to link to.",
		Legacy:      []string{keyScanSkip},
		Fields: []mode.Field{
			{Key: KeyNode, Label: "Node number", Kind: mode.FieldText, Required: true,
				Help: "Your ASL node number."},
			{Key: KeyPassword, Label: "Node password", Kind: mode.FieldPassword, Secret: true,
				Help: "The node password from the ASL portal. Needed to register."},
			{Key: KeyKeepReg, Label: "Keep ASL registration active even when the mode is turned off", Kind: mode.FieldBool, Default: "true",
				Help: "Warning: several nodes registering the same node number conflict, and AllStarLink sends incoming links to whichever registered last. Always use different node numbers (or NNX) on different nodespot instances."},
			{Key: KeyRegister, Label: "Register with ASL", Kind: mode.FieldBool, Default: "true", Advanced: true},
			{Key: KeyRegisterURL, Label: "Registration URL", Kind: mode.FieldText, Default: register.DefaultURL, Advanced: true},
			{Key: KeyIntervalS, Label: "Registration interval (s)", Kind: mode.FieldNumber, Default: "60", Advanced: true},
			{Key: KeyStatPost, Label: "Report status to AllStarLink", Kind: mode.FieldBool, Default: "true", Advanced: true,
				Help: "Sends the node's status (links, keyed or not) to stats.allstarlink.org as a stock node does, so AllStarLink's node pages show it online. No password is sent."},
			{Key: KeyStatPostURL, Label: "Status report URL", Kind: mode.FieldText, Default: statpost.DefaultURL, Advanced: true},
			{Key: KeyStatPostS, Label: "Status report interval (s)", Kind: mode.FieldNumber, Default: "60", Advanced: true,
				Help: "30 to 600 seconds; a value outside that is brought into range."},
			{Key: KeyLinkWaitS, Label: "Wait for registration (s)", Kind: mode.FieldNumber, Default: "90", Advanced: true,
				Help: "How long a link waits for the registration and DNS record before dialing anyway."},
			{Key: KeyReconnect, Label: "Reconnect dropped links", Kind: mode.FieldBool, Default: "true", Advanced: true},
			{Key: KeyMonitor, Label: "Monitor nodes", Kind: mode.FieldList,
				Help: "Up to 3 node numbers to listen to while you are not connected to a node, one call at a time. Separate with commas. A node here never hears you until you connect to it, or key up within the call hang. Each one sends you its audio over its own internet connection, so list only nodes you listen to."},
			{Key: KeyCallHang, Label: "Call hang (s)", Kind: mode.FieldNumber, Default: "10",
				Help: "After a call on a monitored node ends, only that node plays for this many seconds, and a keyup connects to it. 0 turns it off: a monitored node is then listen only."},
			{Key: KeyTuneHold, Label: "Tune hold (min)", Kind: mode.FieldNumber, Default: "15", Advanced: true,
				Help: "A monitored node you connect to or key up on stays connected until this many minutes pass with no voice on it; a kerchunk does not count. Then every monitored node plays again. 0 keeps it until you change it."},
			{Key: KeyInbound, Label: "Accept incoming connections", Kind: mode.FieldBool, Default: "false",
				Help: "Lets other ASL nodes link to this node while ASL is active and not linked. Needs UDP 4569 (or the local IAX2 port) open and forwarded to this device."},
			{Key: KeyInboundWho, Label: "Who can connect", Kind: mode.FieldSelect, Default: WhoAnyone,
				Options: []string{WhoAnyone, WhoBlock, WhoAllow},
				Help:    "Every node must also be registered with ASL at the address it calls from."},
			{Key: KeyInboundApps, Label: "Allow phone apps and Web Transceiver", Kind: mode.FieldBool, Default: "false",
				ShowIf: KeyInbound,
				Help:   "Lets phone apps and the Web Transceiver connect to this node. Each connection is confirmed with AllStarLink's server, which also gives the caller's callsign."},
			{Key: KeyInboundAllow, Label: "Allow list", Kind: mode.FieldList,
				Help: "Node numbers for node links, callsigns for app and Web Transceiver logins. Separate with commas. Used with \"" + WhoAllow + "\"."},
			{Key: KeyInboundBlock, Label: "Block list", Kind: mode.FieldList,
				Help: "Node numbers for node links, callsigns for app and Web Transceiver logins. Separate with commas. Used with \"" + WhoBlock + "\"."},
			{Key: KeyIAXPort, Label: "Local IAX2 port", Kind: mode.FieldNumber, Default: "0", Advanced: true,
				Help: "The port incoming connections arrive on; 0 means 4569. Outgoing links use it too while incoming connections are off (0 picks a free port)."},
			{Key: KeyNodeDomain, Label: "Node DNS zone", Kind: mode.FieldText, Advanced: true},
			mode.RadioSlotField(),
		},
		Validate: validate,
		New: func(env mode.Env, s mode.Settings) (mode.Mode, error) {
			return New(env, s, Options{})
		},
	}
}

// ValidNode reports whether s is an AllStar node number (4 to 7 digits).
func ValidNode(s string) bool {
	if len(s) < 4 || len(s) > 7 {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func validate(s mode.Settings) error {
	var errs []error
	if n := s.Get(KeyNode, ""); !ValidNode(n) {
		errs = append(errs, fmt.Errorf("node number %q must be 4 to 7 digits", n))
	}
	if iv, err := s.Int(KeyIntervalS, 60); err == nil && iv < 60 {
		errs = append(errs, errors.New("registration interval must be at least 60 seconds"))
	}
	if w, err := s.Int(KeyLinkWaitS, defaultLinkWait); err == nil && (w < 0 || w > 600) {
		errs = append(errs, errors.New("registration wait must be 0 to 600 seconds"))
	}
	if p, err := s.Int(KeyIAXPort, 0); err == nil && (p < 0 || p > 65535) {
		errs = append(errs, errors.New("local IAX2 port must be 0 to 65535"))
	}
	if _, err := parseMonitors(s.Get(KeyMonitor, ""), s.Get(KeyNode, "")); err != nil {
		errs = append(errs, fmt.Errorf("monitor nodes: %w", err))
	}
	if v, err := s.Int(KeyCallHang, defaultCallHang); err == nil && (v < 0 || v > maxCallHang) {
		errs = append(errs, fmt.Errorf("call hang must be 0 to %d seconds", maxCallHang))
	}
	if v, err := s.Int(KeyTuneHold, defaultTuneHold); err == nil && (v < 0 || v > maxTuneHold) {
		errs = append(errs, fmt.Errorf("tune hold must be 0 to %d minutes", maxTuneHold))
	}
	allow, err := ParseList(s.Get(KeyInboundAllow, ""))
	if err != nil {
		errs = append(errs, fmt.Errorf("allow list: %w", err))
	}
	if _, err := ParseList(s.Get(KeyInboundBlock, "")); err != nil {
		errs = append(errs, fmt.Errorf("block list: %w", err))
	}
	on, _ := s.Bool(KeyInbound, false)
	if on && err == nil && strings.EqualFold(s.Get(KeyInboundWho, WhoAnyone), WhoAllow) && len(allow) == 0 {
		errs = append(errs, errors.New("the allow list is empty: add the nodes or callsigns that may connect, or choose who can connect"))
	}
	return errors.Join(errs...)
}

// ParseList parses an allow or block list: node numbers and callsigns
// separated by commas, spaces or new lines. Callsigns are kept in upper
// case; duplicates are dropped.
func ParseList(s string) ([]string, error) {
	var out []string
	var bad []string
	for _, f := range strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\n' || r == '\r'
	}) {
		if !allDigits(f) {
			f = strings.ToUpper(f)
		}
		switch {
		case !ValidNode(f) && !validListCallsign(f):
			if len(bad) < 3 {
				if len(f) > 12 {
					f = f[:12] + "..."
				}
				bad = append(bad, fmt.Sprintf("%q", f))
			}
		case !slices.Contains(out, f):
			out = append(out, f)
		}
	}
	if len(bad) > 0 {
		return nil, fmt.Errorf("%s is not a node number (4 to 7 digits) or a callsign", strings.Join(bad, ", "))
	}
	if len(out) > maxListEntries {
		return nil, fmt.Errorf("at most %d entries", maxListEntries)
	}
	return out, nil
}

func allDigits(s string) bool {
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return s != ""
}

// validListCallsign reports whether s (upper case) is a callsign for the
// lists: 3 to 12 letters, digits and slashes, with at least one letter,
// as the callsigns AllStarLink confirms for app callers.
func validListCallsign(s string) bool {
	if len(s) < 3 || len(s) > 12 {
		return false
	}
	letter := false
	for _, c := range s {
		switch {
		case c >= 'A' && c <= 'Z':
			letter = true
		case c >= '0' && c <= '9', c == '/':
		default:
			return false
		}
	}
	return letter
}

// policy builds the incoming link policy from the settings.
func policy(s mode.Settings) iax2.Policy {
	allow, _ := ParseList(s.Get(KeyInboundAllow, ""))
	block, _ := ParseList(s.Get(KeyInboundBlock, ""))
	p := iax2.Policy{Allow: allow, Block: block}
	switch who := s.Get(KeyInboundWho, WhoAnyone); {
	case strings.EqualFold(who, WhoBlock):
		p.Mode = iax2.PolicyBlockList
	case strings.EqualFold(who, WhoAllow):
		p.Mode = iax2.PolicyAllowList
	}
	return p
}
