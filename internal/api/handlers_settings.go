package api

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/w1jar/nodespot/internal/store"
)

const (
	settingHiddenModes = "modes.hidden"  // a JSON array of mode names
	settingModeOrder   = "modes.order"   // a JSON array of mode names, in the order the user wants them
	settingAddedModes  = "modes.added"   // a JSON array of mode names: the modes in the Dashboard's mode row; unset on a node from before 1.5.0
	settingStaticOrder = "statics.order" // a JSON object: mode name to the user's order of its talkgroups in Tune (statics and favorite talkgroups)
	settingPTTHold     = "ptt.hold"      // "true": the browser's talk button is held; unset: one press starts, the next stops
	settingPTTSpace    = "ptt.space"     // "false": Space works as the button does; unset: Space is always held
)

// maxStaticOrder bounds one mode's static-order list, and maxStaticModes the
// number of modes that have one.
const (
	maxStaticOrder = 256
	maxStaticModes = 32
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
	// StaticOrder is the order the user put each mode's talkgroups in Tune
	// in (statics and favorite talkgroups share it; mode name to talkgroup
	// numbers; default none). Talkgroups a list does not name follow the
	// listed ones in the default order; a listed talkgroup that is neither a
	// static nor a favorite any more is skipped by clients. The network's
	// own profile is not touched.
	StaticOrder map[string][]uint32 `json:"staticOrder"`
	// WebPTT is the switch "Push-to-talk from the browser" (PUT
	// /api/audio/ptt), here so that every open page follows a change.
	WebPTT bool `json:"webPtt"`
	// HoldToTalk is how the push-to-talk button in the browser works: true
	// talks while it is held, false (the default) starts with one press and
	// stops with the next.
	HoldToTalk bool `json:"holdToTalk"`
	// SpaceHolds makes the Space bar talk only while it is held, whatever
	// HoldToTalk says (the default). False: Space works as the button does.
	SpaceHolds bool `json:"spaceHolds"`
	// ListenMoved: the node came from a version with Listen on the Dashboard's
	// tiles, and nobody has dismissed the note that says where it is now.
	ListenMoved bool `json:"listenMoved"`
}

// settings reads the global settings; unset or unreadable values fall back
// to their defaults.
func (s *Server) settings() SettingsJSON {
	out := SettingsJSON{HiddenModes: []string{}, ModeOrder: []string{}, StaticOrder: map[string][]uint32{}, SpaceHolds: true}
	if s.d.ListenMovedFile != "" {
		_, err := os.Stat(s.d.ListenMovedFile)
		out.ListenMoved = err == nil
	}
	if s.d.Store == nil {
		return out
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
	if v, err := s.d.Store.GetSetting(settingStaticOrder); err == nil && v != "" {
		var m map[string][]uint32
		if json.Unmarshal([]byte(v), &m) == nil {
			for k, l := range m {
				if l, ok := cleanStaticOrder(l); ok && reModeName.MatchString(k) && len(l) > 0 {
					out.StaticOrder[k] = l
				}
			}
		}
	}
	out.WebPTT = PTTEnabled(s.d.Store)
	if v, err := s.d.Store.GetSetting(settingPTTHold); err == nil {
		out.HoldToTalk = v == "true"
	}
	if v, err := s.d.Store.GetSetting(settingPTTSpace); err == nil {
		out.SpaceHolds = v != "false"
	}
	return out
}

// handleTalkKeysPut changes how the browser's push-to-talk button and the
// Space bar work, for every browser; a setting left out is not changed.
func (s *Server) handleTalkKeysPut(w http.ResponseWriter, r *http.Request, u store.User) {
	var in struct {
		HoldToTalk *bool `json:"holdToTalk"`
		SpaceHolds *bool `json:"spaceHolds"`
	}
	if !decode(w, r, &in, false) {
		return
	}
	if in.HoldToTalk == nil && in.SpaceHolds == nil {
		writeErr(w, 400, "bad_request", "holdToTalk or spaceHolds (true or false) is required")
		return
	}
	changed := map[string]any{}
	for _, c := range []struct {
		key, name string
		v         *bool
	}{{settingPTTHold, "holdToTalk", in.HoldToTalk}, {settingPTTSpace, "spaceHolds", in.SpaceHolds}} {
		if c.v == nil {
			continue
		}
		if err := s.d.Store.SetSetting(c.key, strconv.FormatBool(*c.v)); err != nil {
			s.internal(w, err)
			return
		}
		changed[c.name] = *c.v
	}
	s.audit(u, "ptt.keys", changed)
	out := s.settings()
	s.hub.broadcast(sseMsg{all: frame("settings", out)})
	writeJSON(w, 200, out)
}

// handleListenMovedDismiss removes the note about Listen's new place, for every
// browser. Dismissing it again is fine.
func (s *Server) handleListenMovedDismiss(w http.ResponseWriter, _ *http.Request, _ store.User) {
	if f := s.d.ListenMovedFile; f != "" {
		if err := os.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
			s.internal(w, err)
			return
		}
	}
	out := s.settings()
	s.hub.broadcast(sseMsg{all: frame("settings", out)})
	writeJSON(w, 200, out)
}

// cleanStaticOrder cleans a user's talkgroup order (statics and favorite
// talkgroups): it dedupes talkgroups but keeps their order (the first
// mention wins); ok is false for a talkgroup outside 1 to 16777215 or too
// many of them.
func cleanStaticOrder(in []uint32) ([]uint32, bool) {
	seen := map[uint32]bool{}
	out := []uint32{}
	for _, tg := range in {
		if tg == 0 || tg > 0xFFFFFF {
			return nil, false
		}
		if !seen[tg] {
			seen[tg] = true
			out = append(out, tg)
		}
	}
	return out, len(out) <= maxStaticOrder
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
// mode row). The modes' settings, favorites and schedules are not touched; a
// mode taken off the row that runs in the background is stopped.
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
	if s.d.Node != nil {
		// A mode taken off the row stops running in the background. Ask the node: the
		// watched status can still lag a select made just before.
		ctx, cancel := nodeCtx(r)
		if cur, err := s.d.Node.Status(ctx); err == nil {
			s.dropHiddenBackground(ctx, cur)
		} else if cur, ok := s.nw.status(); ok {
			s.dropHiddenBackground(ctx, cur)
		}
		cancel()
	}
	s.audit(u, "modes.added", map[string]any{"addedModes": l})
	out := s.settings()
	s.hub.broadcast(sseMsg{all: frame("settings", out)})
	writeJSON(w, 200, out)
}

// handleStaticOrderPut replaces the user's talkgroup order (statics and favorite
// talkgroups) of one mode
// ({mode, order}; an empty order goes back to the default order). The
// statics themselves, on the node and on the network, are not touched.
func (s *Server) handleStaticOrderPut(w http.ResponseWriter, r *http.Request, u store.User) {
	var in struct {
		Mode  string    `json:"mode"`
		Order *[]uint32 `json:"order"`
	}
	if !decode(w, r, &in, false) {
		return
	}
	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	if !reModeName.MatchString(mode) || in.Order == nil {
		writeErr(w, 400, "bad_request", "mode (a mode name) and order (a list of talkgroups) are required")
		return
	}
	l, ok := cleanStaticOrder(*in.Order)
	if !ok {
		writeErr(w, 400, "bad_request", "order must be at most 256 talkgroups from 1 to 16777215")
		return
	}
	all := s.settings().StaticOrder
	if len(l) == 0 {
		delete(all, mode)
	} else {
		all[mode] = l
	}
	if len(all) > maxStaticModes {
		writeErr(w, 400, "bad_request", "too many modes with a static order")
		return
	}
	b, _ := json.Marshal(all)
	if err := s.d.Store.SetSetting(settingStaticOrder, string(b)); err != nil {
		s.internal(w, err)
		return
	}
	s.audit(u, "statics.order", map[string]any{"mode": mode, "order": l})
	out := s.settings()
	s.hub.broadcast(sseMsg{all: frame("settings", out)})
	writeJSON(w, 200, out)
}

func (s *Server) handleSettingsGet(w http.ResponseWriter, r *http.Request, _ store.User) {
	writeJSON(w, 200, s.settings())
}
