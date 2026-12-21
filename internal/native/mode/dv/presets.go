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

	// IPSC3 servers (ipsc3.go): one preset each, as each is a network of
	// its own with its own talkgroups.
	PresetVKDMR        = "ipsc3-vkdmr"
	PresetIPSC3ZL      = "ipsc3-zl"
	PresetIPSC3UK      = "ipsc3-uk"
	PresetIPSC3US      = "ipsc3-us"
	PresetIPSC3FreeDMR = "ipsc3-freedmr-uk"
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
	// IPSC3: the server's MMDVM address from https://api.ipsc3.net (the
	// primary port first) and its HAMNET address from the Pi-Star host
	// file. The Server setting is IPSC3 so the connection stays one when
	// the operator types another address of the server.
	ipsc3Preset(PresetVKDMR, "VKDMR", 55555, "ipsc3.vkdmr.com:55555", "44.136.160.146:55555"),
	ipsc3Preset(PresetIPSC3ZL, "IPSC3 ZL", 55555, "zl.ipsc3.net:55555", "zl.ipsc3.net", "44.136.160.151:55555"),
	ipsc3Preset(PresetIPSC3UK, "IPSC3 UK", 62031, "uk.ipsc3.net", "uk.ipsc3.net:55555", "172.237.116.153:55555"),
	ipsc3Preset(PresetIPSC3US, "IPSC3 US", 62031, "us.ipsc3.net", "us.ipsc3.net:55555", "62.146.230.148:55555"),
	ipsc3Preset(PresetIPSC3FreeDMR, "FreeDMR-UK IPSC3", 62031, "ipsc3.freedmr.uk", "ipsc3.freedmr.uk:55555"),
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

// ipsc3Preset is the preset of an IPSC3 server: hosts are its addresses,
// host:port where the port is not 62031, the first the default.
func ipsc3Preset(id, name string, port int, hosts ...string) Preset {
	return Preset{ID: id, Name: name, Port: port, Hosts: hosts,
		Values: map[string]string{KeyAddress: hosts[0], KeyPassword: "passw0rd", KeyServer: ServerIPSC3}}
}
