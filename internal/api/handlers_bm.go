package api

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/w1jar/nodespot/internal/bmapi"
	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/store"
)

// The BrandMeister card (docs/DV.md): the talkgroups of the BrandMeister
// mode's own hotspot on BrandMeister, through the BrandMeister API v2. The
// node makes the calls: it holds the API key, a secret of the BrandMeister
// mode that no answer here ever contains (the card learns only keySet), and it
// caches BrandMeister's answers for a minute. The device is the one the mode
// logs in as; no request names a device.
//
// BrandMeister failures are 409 node_refused with BrandMeister's message
// (a refused key reads "API key refused"), never 401, which would log the
// operator out.

func (s *Server) bmRoutes() {
	m := s.mux
	m.HandleFunc("GET /api/bm", s.authed(store.RoleAdmin, s.handleBMGet))
	m.HandleFunc("POST /api/bm/static", s.authed(store.RoleAdmin, s.handleBMAddStatic))
	m.HandleFunc("DELETE /api/bm/static/{slot}/{group}", s.authed(store.RoleAdmin, s.handleBMRemoveStatic))
	m.HandleFunc("POST /api/bm/drop-dynamic", s.authed(store.RoleAdmin, s.handleBMDropDynamic))
	m.HandleFunc("POST /api/bm/drop-call-route", s.authed(store.RoleAdmin, s.handleBMDropCallRoute))
	m.HandleFunc("PUT /api/bm/key", s.authed(store.RoleAdmin, s.handleBMKeyPut))
	m.HandleFunc("DELETE /api/bm/key", s.authed(store.RoleAdmin, s.handleBMKeyDelete))
}

func (s *Server) handleBMGet(w http.ResponseWriter, r *http.Request, _ store.User) {
	if !s.nodeReady(w) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	st, err := s.d.Node.BMCard(ctx)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	writeJSON(w, 200, st)
}

// bmSlotGroup is the body of the static talkgroup requests.
type bmSlotGroup struct {
	Slot  int `json:"slot"`
	Group int `json:"group"`
}

// bmAct runs one change on the node and answers the new card.
func (s *Server) bmAct(w http.ResponseWriter, r *http.Request, u store.User, action string, slot, group int) {
	if !s.nodeReady(w) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	st, err := s.d.Node.BMAction(ctx, action, slot, group)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	s.audit(u, "bm."+action, map[string]any{"slot": slot, "group": group})
	writeJSON(w, 200, st)
}

func (s *Server) handleBMAddStatic(w http.ResponseWriter, r *http.Request, u store.User) {
	var in bmSlotGroup
	if !decode(w, r, &in, false) {
		return
	}
	if err := bmapi.CheckGroup(in.Group); err != nil {
		writeErr(w, 400, "bad_group", err.Error())
		return
	}
	if err := bmapi.CheckDropSlot(in.Slot); err != nil {
		writeErr(w, 400, "bad_slot", err.Error())
		return
	}
	s.bmAct(w, r, u, node.BMAddStatic, in.Slot, in.Group)
}

func (s *Server) handleBMRemoveStatic(w http.ResponseWriter, r *http.Request, u store.User) {
	slot, err1 := strconv.Atoi(r.PathValue("slot"))
	group, err2 := strconv.Atoi(r.PathValue("group"))
	if err1 != nil || bmapi.CheckDropSlot(slot) != nil {
		writeErr(w, 400, "bad_slot", "the timeslot must be 0, 1 or 2")
		return
	}
	if err2 != nil || group < 1 || group > bmapi.MaxGroup {
		writeErr(w, 400, "bad_group", "a talkgroup is a number from 1 to 16777215")
		return
	}
	s.bmAct(w, r, u, node.BMRemoveStatic, slot, group)
}

func (s *Server) bmSlotAction(w http.ResponseWriter, r *http.Request, u store.User, action string) {
	var in struct {
		Slot int `json:"slot"`
	}
	if !decode(w, r, &in, false) {
		return
	}
	if err := bmapi.CheckDropSlot(in.Slot); err != nil {
		writeErr(w, 400, "bad_slot", err.Error())
		return
	}
	s.bmAct(w, r, u, action, in.Slot, 0)
}

func (s *Server) handleBMDropDynamic(w http.ResponseWriter, r *http.Request, u store.User) {
	s.bmSlotAction(w, r, u, node.BMDropDynamic)
}

func (s *Server) handleBMDropCallRoute(w http.ResponseWriter, r *http.Request, u store.User) {
	s.bmSlotAction(w, r, u, node.BMDropCallRoute)
}

// handleBMKeyPut saves the API key on the node. The key is in the request
// only; it is not audited, logged or answered.
func (s *Server) handleBMKeyPut(w http.ResponseWriter, r *http.Request, u store.User) {
	var in struct {
		Key string `json:"key"`
	}
	if !decode(w, r, &in, false) {
		return
	}
	if err := node.CheckBMKey(strings.TrimSpace(in.Key)); err != nil {
		writeErr(w, 400, "bad_key", err.Error())
		return
	}
	s.bmKey(w, r, u, in.Key, false)
}

func (s *Server) handleBMKeyDelete(w http.ResponseWriter, r *http.Request, u store.User) {
	s.bmKey(w, r, u, "", true)
}

func (s *Server) bmKey(w http.ResponseWriter, r *http.Request, u store.User, key string, clear bool) {
	if !s.nodeReady(w) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	st, err := s.d.Node.BMKey(ctx, key, clear)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	if clear {
		s.audit(u, "bm.key.clear", nil)
	} else {
		s.audit(u, "bm.key.set", nil)
	}
	writeJSON(w, 200, st)
}
