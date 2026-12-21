package mode

import (
	"strings"
	"time"
)

// IPSC3 is the Rust DMR server that replaces DMR+ IPSC2 on some networks
// (VKDMR, ZL, UK, US, FreeDMR-UK; https://wiki.ipsc3.net). A hotspot logs in
// with the same Homebrew login as DMR+, but the talkgroups work differently:
// a dynamic talkgroup is linked ("camped") by a first, unrouted key-up and
// drops after a per-talkgroup idle timeout of seconds, TG 400 unlinks, and
// each network has one static call channel defined on the server.

// IPSC3Server is what the node knows of an IPSC3 master: its directory entry
// at api.ipsc3.net and the talkgroups of its own API.
type IPSC3Server struct {
	// ID is the directory's ID, such as "ipsc3-vkdmr".
	ID string `json:"id"`
	// Name is a short name for the card, such as "VKDMR".
	Name string `json:"name"`
	// Hosts are the host names and addresses the server is reached at.
	Hosts []string `json:"hosts"`
	// Talkgroups are the server's talkgroups, by number. Empty when the
	// list has not been downloaded: then no talkgroup is refused.
	Talkgroups []IPSC3Talkgroup `json:"talkgroups,omitempty"`
}

// IPSC3Talkgroup is one talkgroup of an IPSC3 server.
type IPSC3Talkgroup struct {
	TG   uint32 `json:"tg"`
	Name string `json:"name,omitempty"`
	// Slot is the talkgroup's timeslot on a duplex hotspot (1 or 2; 0 unknown).
	Slot int `json:"slot,omitempty"`
	// Static is a talkgroup the server sends without a link (the call
	// channel, such as 505 on VKDMR).
	Static bool `json:"static,omitempty"`
	// ListenOnly is a talkgroup that can be heard but not talked on.
	ListenOnly bool `json:"listenOnly,omitempty"`
	// CampTimeout is how long the server keeps the link of a dynamic
	// talkgroup with no voice on it, in seconds (0: unknown).
	CampTimeout int `json:"campTimeout,omitempty"`
}

// The IPSC3 talkgroups that are not on a server's list but always work.
const (
	IPSC3UnlinkTG = 400  // ends the link (hangup)
	IPSC3ScanTG   = 777  // scan (not used by the node yet)
	IPSC3DataTG   = 9998 // data
	IPSC3ParrotTG = 9990 // parrot, a group or private call
)

// IPSC3Special reports whether tg is one of the server's built-in talkgroups.
func IPSC3Special(tg uint32) bool {
	switch tg {
	case IPSC3UnlinkTG, IPSC3ScanTG, IPSC3DataTG, IPSC3ParrotTG:
		return true
	}
	return false
}

// Talkgroup finds tg on the server's list.
func (s IPSC3Server) Talkgroup(tg uint32) (IPSC3Talkgroup, bool) {
	for _, t := range s.Talkgroups {
		if t.TG == tg {
			return t, true
		}
	}
	return IPSC3Talkgroup{}, false
}

// Statics are the server's static talkgroups (its call channel).
func (s IPSC3Server) Statics() []IPSC3Talkgroup {
	var out []IPSC3Talkgroup
	for _, t := range s.Talkgroups {
		if t.Static {
			out = append(out, t)
		}
	}
	return out
}

// CampTimeout is the link timeout of tg on the server; 0 when unknown.
func (s IPSC3Server) CampTimeout(tg uint32) time.Duration {
	if t, ok := s.Talkgroup(tg); ok && t.CampTimeout > 0 {
		return time.Duration(t.CampTimeout) * time.Second
	}
	return 0
}

// HasHost reports whether host (a name or address, any case) is one of the
// server's.
func (s IPSC3Server) HasHost(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	for _, h := range s.Hosts {
		if strings.EqualFold(h, host) {
			return true
		}
	}
	return false
}

// KnownIPSC3 are the IPSC3 servers built in, with no talkgroups: the
// directory at api.ipsc3.net, downloaded with the host lists, adds them and
// may add more servers. The addresses are those of the host names and of
// the Pi-Star DMR host list's HAMNET entries.
var KnownIPSC3 = []IPSC3Server{
	{ID: "ipsc3-vkdmr", Name: "VKDMR", Hosts: []string{"ipsc3.vkdmr.com", "44.136.160.146"}},
	{ID: "ipsc3-zl", Name: "ZL", Hosts: []string{"zl.ipsc3.net", "44.136.160.151"}},
	{ID: "ipsc3-uk", Name: "UK", Hosts: []string{"uk.ipsc3.net", "172.237.116.153"}},
	{ID: "ipsc3-us", Name: "US", Hosts: []string{"us.ipsc3.net", "62.146.230.148"}},
	{ID: "ipsc3-freedmr-uk", Name: "FreeDMR-UK", Hosts: []string{"ipsc3.freedmr.uk"}},
}

// KnownIPSC3Server is the built-in server at host.
func KnownIPSC3Server(host string) (IPSC3Server, bool) {
	for _, s := range KnownIPSC3 {
		if s.HasHost(host) {
			return s, true
		}
	}
	return IPSC3Server{}, false
}
