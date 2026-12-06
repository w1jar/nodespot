package api

import (
	"net/http"
	"strconv"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/store"
)

// DMR+ static talkgroups (docs/DV.md). DMR+ has no API: the node keeps the
// static talkgroups in the mode's settings and sends them in the login
// OPTIONS, so a change saves the settings and logs in again (the link drops
// for a moment). The answer is the new list.

const dmrMaxGroup = 16777215

func (s *Server) dmrRoutes() {
	m := s.mux
	m.HandleFunc("POST /api/modes/{mode}/statics", s.authed(s.handleDMRAddStatic))
	m.HandleFunc("DELETE /api/modes/{mode}/statics/{slot}/{group}", s.authed(s.handleDMRRemoveStatic))
	// The first DMR+ connection's older address.
	m.HandleFunc("POST /api/dmr/static", s.authed(s.handleDMRAddStatic))
	m.HandleFunc("DELETE /api/dmr/static/{slot}/{group}", s.authed(s.handleDMRRemoveStatic))
}

func checkDMRStatic(w http.ResponseWriter, slot, group int) bool {
	if slot != 1 && slot != 2 {
		writeErr(w, 400, "bad_slot", "the timeslot must be 1 or 2")
		return false
	}
	if group < 1 || group > dmrMaxGroup {
		writeErr(w, 400, "bad_group", "a talkgroup is a number from 1 to 16777215")
		return false
	}
	return true
}

// dmrConn is the DMR+ connection of the request: the {mode} of the path, or
// "dmr" on the older /api/dmr/static routes.
func (s *Server) dmrConn(w http.ResponseWriter, r *http.Request) (string, bool) {
	if r.PathValue("mode") == "" {
		return mode.DMR, true
	}
	id, ok := s.pathMode(w, r)
	if ok && !mode.IsDMRPlus(id) {
		writeErr(w, 400, "bad_mode", "only a DMR+ connection has static talkgroups")
		return "", false
	}
	return id, ok
}

func (s *Server) dmrAct(w http.ResponseWriter, r *http.Request, u store.User, action string, slot, group int) {
	id, ok := s.dmrConn(w, r)
	if !ok || !s.nodeReady(w) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	st, err := s.d.Node.DMRStaticOn(ctx, id, action, slot, group)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	s.audit(u, "dmr."+action, map[string]any{"mode": id, "slot": slot, "group": group})
	writeJSON(w, 200, st)
}

func (s *Server) handleDMRAddStatic(w http.ResponseWriter, r *http.Request, u store.User) {
	var in bmSlotGroup
	if !decode(w, r, &in, false) {
		return
	}
	if checkDMRStatic(w, in.Slot, in.Group) {
		s.dmrAct(w, r, u, node.DMRAddStatic, in.Slot, in.Group)
	}
}

func (s *Server) handleDMRRemoveStatic(w http.ResponseWriter, r *http.Request, u store.User) {
	slot, err1 := strconv.Atoi(r.PathValue("slot"))
	group, err2 := strconv.Atoi(r.PathValue("group"))
	if err1 != nil {
		slot = 0
	}
	if err2 != nil {
		group = 0
	}
	if checkDMRStatic(w, slot, group) {
		s.dmrAct(w, r, u, node.DMRRemoveStatic, slot, group)
	}
}
