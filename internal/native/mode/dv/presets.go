package dv

import "github.com/w1jar/nodespot/internal/native/mode"

// Connection presets: what a new DMR+ connection starts with. A preset only
// pre-fills the connection's settings (and names a few masters to pick
// from); once the connection exists it is an ordinary one and the operator
// can change every field.
const (
	PresetFreeSTAR = "freestar"
	PresetIPSC2    = "ipsc2"
	PresetCustom   = "custom"
)

// Preset is one starting point for a DMR+ connection.
type Preset struct {
	ID string `json:"id"`
	// Name is the connection name suggested for it.
	Name string `json:"name"`
	// Hosts are the masters the network runs, the first being the default.
	// Empty for a preset that uses the DMR+ host list (HostList).
	Hosts []string `json:"hosts,omitempty"`
	// HostList names the host list the master is picked from when Hosts is
	// empty (mode.HostListDMROther).
	HostList string `json:"hostList,omitempty"`
	// Port is the master port of the network (informational: the settings
	// use port 62031 when the address has none).
	Port int `json:"port,omitempty"`
	// Values are the settings the connection starts with. The password is
	// the network's public shared one, not a secret.
	Values map[string]string `json:"-"`
}

var presets = []Preset{
	{
		ID: PresetFreeSTAR, Name: "FreeSTAR", Port: 62031,
		Hosts: []string{
			"dmr.freestar.network", "usa.freestar.network", "nzdmr.freestar.network", "es.freestar.network",
			"europe.freestar.network", "mx.freestar.network", "gr.freestar.network", "california.freestar.network",
			"apollo.dmr.uk.pe", "digital.irn.radio",
		},
		Values: map[string]string{KeyAddress: "dmr.freestar.network", KeyPassword: "passw0rd", KeyOptionsFormat: OptionsFreeDMR},
	},
	{
		ID: PresetIPSC2, Name: "DMR+ IPSC2", Port: 62031, HostList: mode.HostListDMROther,
	},
	{
		ID: PresetCustom, Name: "Custom", HostList: mode.HostListDMROther,
	},
}

// Presets lists the connection presets in display order.
func Presets() []Preset {
	out := make([]Preset, len(presets))
	copy(out, presets)
	return out
}

// PresetByID finds a preset.
func PresetByID(id string) (Preset, bool) {
	for _, p := range presets {
		if p.ID == id {
			return p, true
		}
	}
	return Preset{}, false
}

// Settings are the settings a new connection of the preset starts with.
func (p Preset) Settings() mode.Settings {
	s := mode.Settings{Values: map[string]string{}}
	for k, v := range p.Values {
		s.Values[k] = v
	}
	return s
}
