// Package echolink is the EchoLink mode: a directory login while EchoLink
// is the active mode, and one outgoing connection to a station,
// conference or node number.
package echolink

import (
	"errors"
	"strings"

	"github.com/w1jar/nodespot/internal/native/mode"
)

// Setting keys.
const (
	KeyCallsign = "callsign"
	KeyNodeType = "nodetype"
	KeyPassword = "password"
	KeyName     = "name"
	KeyLocation = "location"
	KeyInfo     = "info"
	KeyServers  = "servers"
)

// Node types for KeyNodeType. The select stores the option text.
const (
	NodeSimplex   = "Simplex link (-L)"
	NodeRepeater  = "Repeater (-R)"
	suffixSimplex = "-L"
	suffixRepeat  = "-R"
)

// nodeSuffix is the callsign suffix of a saved node type; anything else,
// including no value (an older config), is the simplex link's -L.
func nodeSuffix(v string) string {
	if strings.EqualFold(strings.TrimSpace(v), NodeRepeater) {
		return suffixRepeat
	}
	return suffixSimplex
}

func init() { mode.Register(Spec()) }

// Spec describes the EchoLink mode.
func Spec() mode.Spec {
	return mode.Spec{
		Name:        mode.EchoLink,
		Title:       "EchoLink",
		TargetLabel: "Station",
		TargetHelp:  "A callsign, conference (*NAME*) or EchoLink node number.",
		Fields: []mode.Field{
			{Key: KeyNodeType, Label: "Node type", Kind: mode.FieldSelect,
				Options: []string{NodeSimplex, NodeRepeater}, Default: NodeSimplex,
				Help: "A node with a radio logs in as CALLSIGN-L (simplex link) or CALLSIGN-R (repeater)."},
			{Key: KeyCallsign, Label: "EchoLink callsign", Kind: mode.FieldText, Required: true,
				StationDefault: mode.StationCallsign, StationSuffix: suffixSimplex, StationSuffixFrom: KeyNodeType,
				Help: "A radio node needs its own EchoLink registration for CALLSIGN-L (or CALLSIGN-R for a repeater). It is separate from the callsign you use in the EchoLink phone app and has its own password. Register and validate it at echolink.org before connecting. Leave empty to use the station callsign with the suffix of the node type."},
			{Key: KeyPassword, Label: "EchoLink password", Kind: mode.FieldPassword, Required: true, Secret: true,
				Help: "The password of the CALLSIGN-L or CALLSIGN-R registration. It is not the password of your plain callsign in the phone app."},
			{Key: KeyName, Label: "Name", Kind: mode.FieldText, Help: "Shown to the stations you connect to."},
			{Key: KeyLocation, Label: "Location", Kind: mode.FieldText, Help: "Shown in the EchoLink directory."},
			{Key: KeyInfo, Label: "Station info", Kind: mode.FieldText, Advanced: true},
			mode.DialPrefixField(mode.EchoLink),
			mode.UnlinkTGField(mode.EchoLink),
			{Key: KeyServers, Label: "Directory servers", Kind: mode.FieldText, Advanced: true,
				Help: "Comma-separated host or host:port list. Default: the public EchoLink servers."},
			mode.RadioSlotField(),
		},
		Validate: func(s mode.Settings) error {
			if c := s.Get(KeyCallsign, ""); c != "" && strings.ContainsAny(c, " \t,") {
				return errors.New("EchoLink callsign must not contain spaces or commas")
			}
			return errors.Join(mode.CheckDMRRadio(mode.EchoLink, s)...)
		},
		New: func(env mode.Env, s mode.Settings) (mode.Mode, error) {
			return New(env, s, Options{})
		},
	}
}
