package api

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"

	"github.com/w1jar/nodespot/internal/store"
)

const (
	settingFavScan     = "favstats.enabled"
	settingHiddenModes = "modes.hidden" // a JSON array of mode names
	settingModeOrder   = "modes.order"  // a JSON array of mode names, in the order the user wants them
	settingAddedModes  = "modes.added"  // a JSON array of mode names: the modes in the Dashboard's mode row; unset on a node from before 1.5.0
)

// maxHiddenModes bounds the hidden-modes list.
const maxHiddenModes = 32

// maxModeOrder bounds the mode-order list (more than the hidden list: it may
// name every mode, and a node can have several connections of a mode).
const maxModeOrder = 64

// SettingsJSON is the API Settings object. The connect defaults ("Disconnect
// before Connect" on, "Disconnect before Monitor" off) are fixed in the UI and
// are not settings; a user's own choice is kept in their browser.
type SettingsJSON struct {
	// FavoritesScan is the favorites activity scan switch (default off).
	FavoritesScan bool `json:"favoritesScan"`
	// HiddenModes are the modes the user hid from the Modes row and the
	// mode pickers (default none). Hiding keeps a mode's settings, its
	// favorites and its schedules.
	HiddenModes []string `json:"hiddenModes"`
	// ModeOrder is the order the user put the modes in (default none: the
	// built-in order). Names the list does not mention follow the listed
	// ones in their built-in order; unknown names are ignored by clients.
	ModeOrder []string `json:"modeOrder"`
	// AddedModes are the modes in the Dashboard's mode row (and the mode
	// pickers). null while the setting was never saved on a node that
	// existed before 1.5.0: the UI then takes every mode that is not in
	// HiddenModes. A new node starts with [].
	AddedModes *[]string `json:"addedModes"`
}

// settings reads the global settings; unset or unreadable values fall back
// to their defaults.
func (s *Server) settings() SettingsJSON {
	out := SettingsJSON{HiddenModes: []string{}, ModeOrder: []string{}}
	if s.d.Store == nil {
		return out
	}
	if v, err := s.d.Store.GetSetting(settingFavScan); err == nil {
		out.FavoritesScan = v == "true"
	}
	if v, err := s.d.Store.GetSetting(settingHiddenModes); err == nil && v != "" {
		var l []string
		if json.Unmarshal([]byte(v), &l) == nil {
			if l, ok := cleanModeNames(l); ok {
				out.HiddenModes = l
			}
		}
	}
	if v, err := s.d.Store.GetSetting(settingModeOrder); err == nil && v != "" {
		var l []string
		if json.Unmarshal([]byte(v), &l) == nil {
			if l, ok := cleanModeOrder(l); ok {
				out.ModeOrder = l
			}
		}
	}
	if v, err := s.d.Store.GetSetting(settingAddedModes); err == nil && v != "" {
		var l []string
		if json.Unmarshal([]byte(v), &l) == nil {
			if l, ok := cleanModeOrder(l); ok {
				out.AddedModes = &l
			}
		}
	}
	return out
}

// cleanModeOrder lower-cases and dedupes mode names but keeps their order
// (the first mention wins); ok is false when one is not a mode name or
// there are too many.
func cleanModeOrder(in []string) ([]string, bool) {
	seen := map[string]bool{}
	out := []string{}
	for _, n := range in {
		n = strings.ToLower(strings.TrimSpace(n))
		if !reModeName.MatchString(n) {
			return nil, false
		}
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out, len(out) <= maxModeOrder
}

// cleanModeNames lower-cases, sorts and dedupes mode names; ok is false
// when one is not a mode name or there are too many.
func cleanModeNames(in []string) ([]string, bool) {
	seen := map[string]bool{}
	out := []string{}
	for _, n := range in {
		n = strings.ToLower(strings.TrimSpace(n))
		if !reModeName.MatchString(n) {
			return nil, false
		}
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	if len(out) > maxHiddenModes {
		return nil, false
	}
	sort.Strings(out)
	return out, true
}

// handleHiddenModesPut replaces the hidden-modes list. The modes
// themselves are not touched.
func (s *Server) handleHiddenModesPut(w http.ResponseWriter, r *http.Request, u store.User) {
	var in struct {
		HiddenModes *[]string `json:"hiddenModes"`
	}
	if !decode(w, r, &in, false) {
		return
	}
	if in.HiddenModes == nil {
		writeErr(w, 400, "bad_request", "hiddenModes (a list of mode names) is required")
		return
	}
	l, ok := cleanModeNames(*in.HiddenModes)
	if !ok {
		writeErr(w, 400, "bad_request", "hiddenModes must be at most 32 mode names")
		return
	}
	b, _ := json.Marshal(l)
	if err := s.d.Store.SetSetting(settingHiddenModes, string(b)); err != nil {
		s.internal(w, err)
		return
	}
	s.audit(u, "modes.hidden", map[string]any{"hiddenModes": l})
	out := s.settings()
	f := frame("settings", out)
	s.hub.broadcast(sseMsg{all: f})
	writeJSON(w, 200, out)
}

// handleModeOrderPut replaces the mode order. The modes themselves are not
// touched.
func (s *Server) handleModeOrderPut(w http.ResponseWriter, r *http.Request, u store.User) {
	var in struct {
		ModeOrder *[]string `json:"modeOrder"`
	}
	if !decode(w, r, &in, false) {
		return
	}
	if in.ModeOrder == nil {
		writeErr(w, 400, "bad_request", "modeOrder (a list of mode names) is required")
		return
	}
	l, ok := cleanModeOrder(*in.ModeOrder)
	if !ok {
		writeErr(w, 400, "bad_request", "modeOrder must be at most 64 mode names")
		return
	}
	b, _ := json.Marshal(l)
	if err := s.d.Store.SetSetting(settingModeOrder, string(b)); err != nil {
		s.internal(w, err)
		return
	}
	s.audit(u, "modes.order", map[string]any{"modeOrder": l})
	out := s.settings()
	s.hub.broadcast(sseMsg{all: frame("settings", out)})
	writeJSON(w, 200, out)
}

// handleAddedModesPut replaces the list of added modes (the Dashboard's
// mode row). The modes themselves, their settings, favorites and schedules
// are not touched.
func (s *Server) handleAddedModesPut(w http.ResponseWriter, r *http.Request, u store.User) {
	var in struct {
		AddedModes *[]string `json:"addedModes"`
	}
	if !decode(w, r, &in, false) {
		return
	}
	if in.AddedModes == nil {
		writeErr(w, 400, "bad_request", "addedModes (a list of mode names) is required")
		return
	}
	l, ok := cleanModeOrder(*in.AddedModes)
	if !ok {
		writeErr(w, 400, "bad_request", "addedModes must be at most 64 mode names")
		return
	}
	b, _ := json.Marshal(l)
	if err := s.d.Store.SetSetting(settingAddedModes, string(b)); err != nil {
		s.internal(w, err)
		return
	}
	if s.d.HostLists != nil {
		s.d.HostLists.PokeBeacon() // Beacon may have been added or removed
	}
	s.audit(u, "modes.added", map[string]any{"addedModes": l})
	out := s.settings()
	s.hub.broadcast(sseMsg{all: frame("settings", out)})
	writeJSON(w, 200, out)
}

func (s *Server) handleSettingsGet(w http.ResponseWriter, r *http.Request, _ store.User) {
	writeJSON(w, 200, s.settings())
}
