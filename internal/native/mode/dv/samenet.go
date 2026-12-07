package dv

import (
	"fmt"
	"slices"
	"strings"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// loginNetworkBM is the key of the BrandMeister network in LoginNetworks.
const loginNetworkBM = "brandmeister"

// LoginNetworks names the DMR networks mode name logs in to as a Homebrew hotspot, for the check that two modes
// do not log in to one network with the same hotspot ID (see SameLoginNetwork). The keys are "brandmeister" (the
// BrandMeister mode on its Homebrew connection, or DMR+ pointed at a BrandMeister master of the host list) and
// "host:<master host>" (the master the mode logs in to: TGIF's default, or the DMR+ address). BrandMeister over
// Rewind logs in with the plain DMR ID and is not counted. A mode that is not a DMR login has none.
func LoginNetworks(env mode.Env, name string, s mode.Settings) []string {
	d, ok := lookupDef(name)
	if !ok || !d.login {
		return nil
	}
	var keys []string
	host := ""
	if a := s.Get(KeyAddress, ""); a != "" {
		if h, _, err := splitAddr(a); err == nil {
			host = h
		}
	}
	switch {
	case d.name == mode.BM:
		if !d.homebrewBM(env, s) {
			return nil
		}
		keys = append(keys, loginNetworkBM)
	case d.name == mode.TGIF:
		if host == "" {
			host = ctl.TGIFAddress
		}
	case d.bmMaster(env, s):
		keys = append(keys, loginNetworkBM)
	}
	if host != "" {
		keys = append(keys, "host:"+strings.ToLower(host))
	}
	return keys
}

// SameLoginNetwork reports whether mode a (settings sa) and mode b (settings sb) log in to the same DMR network,
// and the network's name for a message: "BrandMeister" or the master host. Two modes on one network would share
// the station's hotspot ID (the same ESSID), so a node that runs both at once (Split) refuses the second.
func SameLoginNetwork(env mode.Env, a string, sa mode.Settings, b string, sb mode.Settings) (string, bool) {
	ka, kb := LoginNetworks(env, a, sa), LoginNetworks(env, b, sb)
	for _, k := range ka {
		if !slices.Contains(kb, k) {
			continue
		}
		if k == loginNetworkBM {
			return "BrandMeister", true
		}
		return strings.TrimPrefix(k, "host:"), true
	}
	return "", false
}

// SameLoginNetworkMessage is the refusal text: other already uses the hotspot ID on slot, and mode can't log in
// to the same network with it. network is SameLoginNetwork's name. names gives the title of a mode (the name of a
// DMR+ connection); nil or an empty answer means the built-in title.
func SameLoginNetworkMessage(other string, slot int, name, network string, names func(id string) string) string {
	title := func(n string) string {
		if names != nil {
			if t := names(n); t != "" {
				return t
			}
		}
		if d, ok := lookupDef(n); ok {
			return d.title
		}
		return n
	}
	via := ""
	if mode.IsDMRPlus(name) && network == "BrandMeister" {
		via = " to a BrandMeister master"
	}
	return fmt.Sprintf("%s already uses this hotspot ID on TS%d; %s%s can't log in to %s with the same ID. Stop %s first.",
		title(other), slot, title(name), via, network, title(other))
}
