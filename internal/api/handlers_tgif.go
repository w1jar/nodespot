package api

import (
	"net/http"
	"strconv"

	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/store"
	"github.com/w1jar/nodespot/internal/tgifapi"
)

// The TGIF statics card (docs/DV.md): the static talkgroups of the TGIF
// mode's own hotspot on TGIF, through the TGIF Static Talkgroups API. Like
// the BrandMeister card the node makes the calls: it holds the API token, a
// secret of the TGIF mode that no answer here ever contains (the card learns
// only tokenSet). GET answers from the node's cache and asks TGIF only with
// ?refresh=1; a lock or unlock is the only write. The device is the one the
// mode logs in as; no request names a device.
//
// TGIF failures are 409 node_refused with a message in plain words, never
// 401, which would log the operator out.

func (s *Server) tgifRoutes() {
	m := s.mux
	m.HandleFunc("GET /api/tgif", s.authed(s.handleTGIFGet))
	m.HandleFunc("POST /api/tgif/static", s.authed(s.handleTGIFAddStatic))
	m.HandleFunc("DELETE /api/tgif/static/{slot}/{group}", s.authed(s.handleTGIFRemoveStatic))
}

func (s *Server) handleTGIFGet(w http.ResponseWriter, r *http.Request, _ store.User) {
	if !s.nodeReady(w) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	st, err := s.d.Node.TGIFCard(ctx, r.URL.Query().Get("refresh") == "1")
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	writeJSON(w, 200, st)
}

func (s *Server) tgifAct(w http.ResponseWriter, r *http.Request, u store.User, action string, slot, group int) {
	if !s.nodeReady(w) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	st, err := s.d.Node.TGIFAction(ctx, action, slot, group)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	s.audit(u, "tgif."+action, map[string]any{"slot": slot, "group": group})
	writeJSON(w, 200, st)
}

func (s *Server) handleTGIFAddStatic(w http.ResponseWriter, r *http.Request, u store.User) {
	var in struct {
		Slot  int `json:"slot"`
		Group int `json:"group"`
	}
	if !decode(w, r, &in, false) {
		return
	}
	if err := tgifapi.CheckGroup(in.Group); err != nil {
		writeErr(w, 400, "bad_group", err.Error())
		return
	}
	if err := tgifapi.CheckSlot(in.Slot); err != nil {
		writeErr(w, 400, "bad_slot", err.Error())
		return
	}
	s.tgifAct(w, r, u, node.TGIFAddStatic, in.Slot, in.Group)
}

func (s *Server) handleTGIFRemoveStatic(w http.ResponseWriter, r *http.Request, u store.User) {
	slot, err1 := strconv.Atoi(r.PathValue("slot"))
	group, err2 := strconv.Atoi(r.PathValue("group"))
	if err1 != nil || tgifapi.CheckSlot(slot) != nil {
		writeErr(w, 400, "bad_slot", "the timeslot must be 1 or 2")
		return
	}
	if err2 != nil || group < 1 || group > tgifapi.MaxGroup {
		writeErr(w, 400, "bad_group", "a talkgroup is a number from 1 to 16777215")
		return
	}
	s.tgifAct(w, r, u, node.TGIFRemoveStatic, slot, group)
}
