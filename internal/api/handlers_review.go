package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/store"
)

// The level review (docs/MMDVM.md): recorded network calls, replayed at
// settings the owner chooses. A call is shown with its caller (callsign and
// ID) and talkgroup, which are public on-air data. The recordings (other
// stations' voices) never leave the node: no route here returns audio or AMBE
// data except the wav of one call the owner plays in the browser.

func (s *Server) reviewRoutes() {
	m := s.mux
	m.HandleFunc("GET /api/radio/hat/review", s.authed(s.handleReviewList))
	m.HandleFunc("POST /api/radio/hat/review/replay", s.authed(s.handleReviewReplay))
	m.HandleFunc("POST /api/radio/hat/review/export", s.authed(s.handleReviewExport))
	m.HandleFunc("DELETE /api/radio/hat/review", s.authed(s.handleReviewDeleteAll))
	m.HandleFunc("POST /api/radio/hat/review/{id}/wav", s.authed(s.handleReviewWAV))
	m.HandleFunc("POST /api/radio/hat/review/{id}/play", s.authed(s.handleReviewPlay))
	m.HandleFunc("POST /api/radio/hat/review/{id}/rate", s.authed(s.handleReviewRate))
	m.HandleFunc("DELETE /api/radio/hat/review/{id}", s.authed(s.handleReviewDelete))
}

// reviewBody is what the review POSTs take.
type reviewBody struct {
	Params  *node.LevelParams `json:"params"`
	IDs     []string          `json:"ids"`
	Limit   int               `json:"limit"`
	Verdict string            `json:"verdict"`
	Note    string            `json:"note"`
}

// reviewCtx bounds a review call: a replay decodes recordings, so it gets
// more time than the other node calls.
func reviewCtx(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), 90*time.Second)
}

// reviewCall runs one hat_review action and answers with out.
func (s *Server) reviewCall(w http.ResponseWriter, r *http.Request, a node.ReviewArgs, out any) bool {
	if !s.nodeReady(w) {
		return false
	}
	ctx, cancel := reviewCtx(r)
	defer cancel()
	if err := s.d.Node.HatReview(ctx, a, out); err != nil {
		s.nodeErr(w, err)
		return false
	}
	return true
}

// reviewID checks the {id} of the path.
func reviewID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !node.ValidRecID(id) {
		writeErr(w, http.StatusBadRequest, "bad_request", "not a recording")
		return "", false
	}
	return id, true
}

func (s *Server) handleReviewList(w http.ResponseWriter, r *http.Request, _ store.User) {
	a := node.ReviewArgs{Action: "list"}
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			writeErr(w, http.StatusBadRequest, "bad_request", "limit is not a number")
			return
		}
		a.Limit = n
	}
	var out json.RawMessage
	if s.reviewCall(w, r, a, &out) {
		writeRaw(w, out)
	}
}

func (s *Server) handleReviewReplay(w http.ResponseWriter, r *http.Request, _ store.User) {
	var b reviewBody
	if !decode(w, r, &b, true) {
		return
	}
	if !validIDs(w, b.IDs) {
		return
	}
	var out json.RawMessage
	if s.reviewCall(w, r, node.ReviewArgs{Action: "replay", Params: b.Params, IDs: b.IDs, Limit: b.Limit}, &out) {
		writeRaw(w, out)
	}
}

func (s *Server) handleReviewWAV(w http.ResponseWriter, r *http.Request, _ store.User) {
	id, ok := reviewID(w, r)
	if !ok {
		return
	}
	var b reviewBody
	if !decode(w, r, &b, true) {
		return
	}
	var out node.ReviewWAV
	if !s.reviewCall(w, r, node.ReviewArgs{Action: "wav", ID: id, Params: b.Params}, &out) {
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", strconv.Itoa(len(out.WAV)))
	_, _ = w.Write(out.WAV)
}

func (s *Server) handleReviewPlay(w http.ResponseWriter, r *http.Request, u store.User) {
	id, ok := reviewID(w, r)
	if !ok {
		return
	}
	var b reviewBody
	if !decode(w, r, &b, true) {
		return
	}
	var out node.ReviewPlay
	if !s.reviewCall(w, r, node.ReviewArgs{Action: "play", ID: id, Params: b.Params}, &out) {
		return
	}
	s.audit(u, "radio.hat.review.play", nil)
	writeJSON(w, 200, out)
}

func (s *Server) handleReviewRate(w http.ResponseWriter, r *http.Request, u store.User) {
	id, ok := reviewID(w, r)
	if !ok {
		return
	}
	var b reviewBody
	if !decode(w, r, &b, false) {
		return
	}
	switch b.Verdict {
	case node.RateGood, node.RateQuiet, node.RateLoud:
	default:
		writeErr(w, http.StatusBadRequest, "bad_request", "the rating is good, quiet or loud")
		return
	}
	var out json.RawMessage
	if !s.reviewCall(w, r, node.ReviewArgs{Action: "rate", ID: id, Params: b.Params, Verdict: b.Verdict, Note: b.Note}, &out) {
		return
	}
	s.audit(u, "radio.hat.review.rate", map[string]any{"verdict": b.Verdict})
	writeRaw(w, out)
}

func (s *Server) handleReviewDelete(w http.ResponseWriter, r *http.Request, u store.User) {
	id, ok := reviewID(w, r)
	if !ok {
		return
	}
	var out json.RawMessage
	if !s.reviewCall(w, r, node.ReviewArgs{Action: "delete", ID: id}, &out) {
		return
	}
	s.audit(u, "radio.hat.review.delete", nil)
	writeRaw(w, out)
}

func (s *Server) handleReviewDeleteAll(w http.ResponseWriter, r *http.Request, u store.User) {
	var out json.RawMessage
	if !s.reviewCall(w, r, node.ReviewArgs{Action: "delete", All: true}, &out) {
		return
	}
	s.audit(u, "radio.hat.review.delete_all", nil)
	writeRaw(w, out)
}

// handleReviewExport answers the export as a download: JSON, or CSV with
// ?format=csv. The numbers, callers, talkgroups and ratings; no audio. See node.ReviewExport.
func (s *Server) handleReviewExport(w http.ResponseWriter, r *http.Request, u store.User) {
	var b reviewBody
	if !decode(w, r, &b, true) {
		return
	}
	if !validIDs(w, b.IDs) {
		return
	}
	var x node.ReviewExport
	if !s.reviewCall(w, r, node.ReviewArgs{Action: "export", Params: b.Params, IDs: b.IDs, Limit: b.Limit}, &x) {
		return
	}
	s.audit(u, "radio.hat.review.export", nil)
	stamp := time.Now().UTC().Format("20060102-150405")
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	if r.URL.Query().Get("format") == "csv" {
		h.Set("Content-Type", "text/csv; charset=utf-8")
		h.Set("Content-Disposition", `attachment; filename="level-review-`+stamp+`.csv"`)
		_, _ = w.Write(node.ReviewCSV(&x))
		return
	}
	body, err := json.MarshalIndent(x, "", "  ")
	if err != nil {
		s.internal(w, err)
		return
	}
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Content-Disposition", `attachment; filename="level-review-`+stamp+`.json"`)
	_, _ = w.Write(append(body, '\n'))
}

func validIDs(w http.ResponseWriter, ids []string) bool {
	if len(ids) > 5000 {
		writeErr(w, http.StatusBadRequest, "bad_request", "too many recordings")
		return false
	}
	for _, id := range ids {
		if !node.ValidRecID(id) {
			writeErr(w, http.StatusBadRequest, "bad_request", "not a recording")
			return false
		}
	}
	return true
}

// writeRaw answers 200 with a JSON document the node made.
func writeRaw(w http.ResponseWriter, b json.RawMessage) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(200)
	_, _ = w.Write(append(b, '\n'))
}
