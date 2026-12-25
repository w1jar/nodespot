package api

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
	"github.com/w1jar/nodespot/internal/store"
)

// DMR+ connections: user-defined, named DMR+ logins (docs/DV.md). Each is a
// mode of its own with the ID the node made for it ("dmr", "dmr:k3x9a2").
// Its settings, statics and favorites are those of a mode: /api/modes/{id}.

func (s *Server) connectionRoutes() {
	m := s.mux
	m.HandleFunc("GET /api/connections/presets", s.authed(s.handleConnectionPresets))
	m.HandleFunc("POST /api/connections", s.authed(s.handleConnectionAdd))
	m.HandleFunc("PATCH /api/connections/{id}", s.authed(s.handleConnectionRename))
	m.HandleFunc("DELETE /api/connections/{id}", s.authed(s.handleConnectionDelete))
}

func (s *Server) handleConnectionPresets(w http.ResponseWriter, _ *http.Request, _ store.User) {
	writeJSON(w, 200, dv.Presets())
}

func (s *Server) handleConnectionAdd(w http.ResponseWriter, r *http.Request, u store.User) {
	var in struct {
		Preset string `json:"preset"`
		Name   string `json:"name"`
	}
	if !decode(w, r, &in, false) || !s.nodeReady(w) {
		return
	}
	if in.Preset == "" {
		in.Preset = dv.PresetCustom
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	cn, err := s.d.Node.AddConnection(ctx, in.Preset, in.Name)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	s.audit(u, "connection.add", map[string]any{"id": cn.ID, "name": cn.Name, "preset": cn.Preset})
	s.refreshModes(r.Context())
	s.nodeChanged()
	writeJSON(w, 201, cn)
}

func (s *Server) handleConnectionRename(w http.ResponseWriter, r *http.Request, u store.User) {
	id := strings.ToLower(r.PathValue("id"))
	if !reModeName.MatchString(id) || !mode.IsDMRPlus(id) {
		writeErr(w, 400, "bad_mode", "not a DMR+ connection")
		return
	}
	var in struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &in, false) || !s.nodeReady(w) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	cn, err := s.d.Node.RenameConnection(ctx, id, in.Name)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	s.audit(u, "connection.rename", map[string]any{"id": cn.ID, "name": cn.Name})
	s.refreshModes(r.Context())
	s.nodeChanged()
	writeJSON(w, 200, cn)
}

// handleConnectionDelete removes a connection and what the node does not
// keep for it: its favorites, its entry in the hidden, added and order lists; its
// schedules are switched off (not deleted: the operator may want to point
// them at another mode).
func (s *Server) handleConnectionDelete(w http.ResponseWriter, r *http.Request, u store.User) {
	id := strings.ToLower(r.PathValue("id"))
	if !reModeName.MatchString(id) || !mode.IsDMRPlus(id) {
		writeErr(w, 400, "bad_mode", "not a DMR+ connection")
		return
	}
	if !s.nodeReady(w) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	if err := s.d.Node.DeleteConnection(ctx, id); err != nil {
		s.nodeErr(w, err)
		return
	}
	detail := map[string]any{"id": id}
	if st := s.d.Store; st != nil {
		if n, err := st.DeleteFavoritesOf(id); err == nil {
			detail["favoritesDeleted"] = n
			s.saveFavorites()
		} else {
			s.d.Logger.Printf("connection %s: delete favorites: %v", id, err)
		}
		var off []int64
		if l, err := st.ListSchedules(); err == nil {
			for _, x := range l {
				if x.Mode == id && x.Enabled {
					if err := st.SetScheduleEnabled(x.ID, false); err == nil {
						off = append(off, x.ID)
					}
				}
			}
		}
		detail["schedulesDisabled"] = off
		if h := s.settings().HiddenModes; slices.Contains(h, id) {
			b, _ := json.Marshal(slices.DeleteFunc(slices.Clone(h), func(m string) bool { return m == id }))
			if err := st.SetSetting(settingHiddenModes, string(b)); err == nil {
				s.hub.broadcast(sseMsg{all: frame("settings", s.settings())})
			}
		}
		if a := s.settings().AddedModes; a != nil && slices.Contains(*a, id) {
			b, _ := json.Marshal(slices.DeleteFunc(slices.Clone(*a), func(m string) bool { return m == id }))
			if err := st.SetSetting(settingAddedModes, string(b)); err == nil {
				s.hub.broadcast(sseMsg{all: frame("settings", s.settings())})
			}
		}
		if o := s.settings().ModeOrder; slices.Contains(o, id) {
			b, _ := json.Marshal(slices.DeleteFunc(slices.Clone(o), func(m string) bool { return m == id }))
			if err := st.SetSetting(settingModeOrder, string(b)); err == nil {
				s.hub.broadcast(sseMsg{all: frame("settings", s.settings())})
			}
		}
	}
	s.audit(u, "connection.delete", detail)
	s.refreshModes(r.Context())
	s.nodeChanged()
	noContent(w)
}
