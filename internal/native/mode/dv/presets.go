package dv

import (
	"net"
	"slices"
	"strconv"
	"strings"

	"github.com/w1jar/nodespot/internal/native/mode"
)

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

// The kinds of preset: each is its own entry in the web's Add mode list.
const (
	KindDMRPlus  = "dmrplus"  // a DMR+ (IPSC2) master or one the operator types
	KindFreeSTAR = "freestar" // the FreeSTAR network (FreeDMR / SystemX masters)
	KindIPSC3    = "ipsc3"    // one IPSC3 server; a node has at most one connection to each
)

// Preset is one starting point for a DMR+ connection.
type Preset struct {
	ID string `json:"id"`
	// Kind is the entry of the Add mode list it belongs to (KindDMRPlus, ...).
	Kind string `json:"kind"`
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
		ID: PresetFreeSTAR, Kind: KindFreeSTAR, Name: "FreeSTAR", Port: 62031,
		Hosts: []string{
			"dmr.freestar.network", "usa.freestar.network", "nzdmr.freestar.network", "es.freestar.network",
			"europe.freestar.network", "mx.freestar.network", "gr.freestar.network", "california.freestar.network",
			"apollo.dmr.uk.pe", "digital.irn.radio",
		},
		Values: map[string]string{KeyAddress: "dmr.freestar.network", KeyPassword: "passw0rd", KeyOptionsFormat: OptionsFreeDMR},
	},
	{
		ID: PresetIPSC2, Kind: KindDMRPlus, Name: "DMR+ IPSC2", Port: 62031, HostList: mode.HostListDMROther,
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
		ID: PresetCustom, Kind: KindDMRPlus, Name: "Custom", HostList: mode.HostListDMROther,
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
	return Preset{ID: id, Kind: KindIPSC3, Name: name, Port: port, Hosts: hosts,
		Values: map[string]string{KeyAddress: hosts[0], KeyPassword: "passw0rd", KeyServer: ServerIPSC3}}
}

// IPSC3Address is an IPSC3 server's address for the master picker: Name is
// the server's preset name, Host and Port its default address (Port 0 for
// 62031), Others the hosts of its other addresses, which are the same
// server.
type IPSC3Address struct {
	Name   string
	Host   string
	Port   int
	Others []string
}

// IPSC3Addresses are the IPSC3 server presets, one per server, in preset
// order: the master picker of an IPSC3 connection.
func IPSC3Addresses() []IPSC3Address {
	var out []IPSC3Address
	for _, p := range presets {
		if p.Kind != KindIPSC3 || len(p.Hosts) == 0 {
			continue
		}
		a := IPSC3Address{Name: p.Name, Host: p.Hosts[0]}
		if host, port, err := net.SplitHostPort(a.Host); err == nil {
			a.Host = host
			if n, err := strconv.Atoi(port); err == nil && n != 62031 {
				a.Port = n
			}
		}
		for _, h := range p.Hosts[1:] {
			if h = presetHost(h); h != presetHost(a.Host) && !slices.Contains(a.Others, h) {
				a.Others = append(a.Others, h)
			}
		}
		out = append(out, a)
	}
	return out
}

// IPSC3Master is the IPSC3 server preset whose master address is address,
// by its host (any of the server's addresses, whatever the port): one
// server, one connection. ok is false for any other address.
func IPSC3Master(address string) (Preset, bool) {
	h := presetHost(address)
	if h == "" {
		return Preset{}, false
	}
	for _, p := range presets {
		if p.Kind != KindIPSC3 {
			continue
		}
		for _, a := range p.Hosts {
			if presetHost(a) == h {
				return p, true
			}
		}
	}
	return Preset{}, false
}

// presetHost is the host of a master address ("uk.ipsc3.net:55555" ->
// "uk.ipsc3.net"), lower case, without a trailing dot.
func presetHost(a string) string {
	a = strings.ToLower(strings.TrimSpace(a))
	if h, _, err := net.SplitHostPort(a); err == nil {
		a = h
	}
	return strings.TrimSuffix(strings.Trim(a, "[]"), ".")
}

// PresetAddress is the master address a connection of the preset starts
// with ("" for one with none, such as Custom).
func (p Preset) PresetAddress() string { return p.Values[KeyAddress] }
