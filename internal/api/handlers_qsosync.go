package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/w1jar/nodespot/internal/auth"
	"github.com/w1jar/nodespot/internal/qsosync"
	"github.com/w1jar/nodespot/internal/store"
)

// QSO log sync between nodes (docs/QSO_SYNC.md). The UI endpoints need a session; the endpoints another node calls take a
// pairing code (pair) or the token pairing gave (changes) instead, and reach nothing but the QSO log.
func (s *Server) qsoSyncRoutes() {
	m := s.mux
	m.HandleFunc("GET /api/qsosync", s.authed(s.handleQSOSyncStatus))
	m.HandleFunc("POST /api/qsosync/code", s.authed(s.handleQSOSyncCode))
	m.HandleFunc("POST /api/qsosync/connect", s.authed(s.handleQSOSyncConnect))
	m.HandleFunc("POST /api/qsosync/sync", s.authed(s.handleQSOSyncNow))
	m.HandleFunc("POST /api/qsosync/find", s.authed(s.handleQSOSyncFind))
	m.HandleFunc("DELETE /api/qsosync/host", s.authed(s.handleQSOSyncForget))
	m.HandleFunc("DELETE /api/qsosync/clients", s.authed(s.handleQSOSyncRevoke))
	// Called by the other node.
	m.HandleFunc("POST /api/qsosync/pair", s.handleQSOSyncPair)
	m.HandleFunc("GET /api/qsosync/changes", s.syncAuthed(s.handleQSOSyncChangesGet))
	m.HandleFunc("POST /api/qsosync/changes", s.syncAuthed(s.handleQSOSyncChangesPost))
}

func (s *Server) qsoSync(w http.ResponseWriter) *qsosync.Service {
	if s.d.QSOSync == nil {
		writeErr(w, http.StatusServiceUnavailable, "qsosync_unavailable", "QSO sync is not available")
	}
	return s.d.QSOSync
}

func (s *Server) writeQSOSyncStatus(w http.ResponseWriter, q *qsosync.Service) {
	st, err := q.Status()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "cannot read the sync state")
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleQSOSyncStatus(w http.ResponseWriter, r *http.Request, u store.User) {
	if q := s.qsoSync(w); q != nil {
		s.writeQSOSyncStatus(w, q)
	}
}

func (s *Server) handleQSOSyncCode(w http.ResponseWriter, r *http.Request, u store.User) {
	q := s.qsoSync(w)
	if q == nil {
		return
	}
	c, err := q.NewCode()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "cannot make a code")
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) handleQSOSyncConnect(w http.ResponseWriter, r *http.Request, u store.User) {
	q := s.qsoSync(w)
	if q == nil {
		return
	}
	var in struct {
		URL  string `json:"url"`
		Code string `json:"code"`
	}
	if !decode(w, r, &in, false) {
		return
	}
	if _, err := qsosync.NormalizeURL(in.URL); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if len(qsosync.NormalizeCode(in.Code)) != 20 {
		writeErr(w, http.StatusBadRequest, "bad_request", "the pairing code has 20 characters")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if err := q.Connect(ctx, in.URL, in.Code); err != nil {
		writeErr(w, http.StatusBadGateway, "sync_failed", err.Error())
		return
	}
	s.writeQSOSyncStatus(w, q)
}

func (s *Server) handleQSOSyncFind(w http.ResponseWriter, r *http.Request, u store.User) {
	q := s.qsoSync(w)
	if q == nil {
		return
	}
	nodes, err := q.Find(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "find_failed", "cannot look for other nodes: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"nodes": nodes})
}

func (s *Server) handleQSOSyncNow(w http.ResponseWriter, r *http.Request, u store.User) {
	q := s.qsoSync(w)
	if q == nil {
		return
	}
	st, err := q.Status()
	if err == nil && st.Client == nil {
		writeErr(w, http.StatusConflict, "not_paired", "this node is not paired with another node")
		return
	}
	q.Kick() // runs in the background; the UI polls the status while syncing
	// Give Run a moment to start, so the status the UI gets says syncing.
	for i := 0; i < 10; i++ {
		if st, err := q.Status(); err == nil && st.Client != nil && st.Client.Syncing {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	s.writeQSOSyncStatus(w, q)
}

func (s *Server) handleQSOSyncForget(w http.ResponseWriter, r *http.Request, u store.User) {
	q := s.qsoSync(w)
	if q == nil {
		return
	}
	if err := q.ForgetHost(); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "cannot unpair")
		return
	}
	s.writeQSOSyncStatus(w, q)
}

func (s *Server) handleQSOSyncRevoke(w http.ResponseWriter, r *http.Request, u store.User) {
	q := s.qsoSync(w)
	if q == nil {
		return
	}
	if err := q.RevokeClients(); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "cannot unpair")
		return
	}
	s.writeQSOSyncStatus(w, q)
}

// ---------------------------------------------------------------- called by the other node

// handleQSOSyncPair gives a node that has this node's pairing code a sync token. Failures count against the caller's IP in
// the login rate limiter; the code itself is voided after 5 wrong tries.
func (s *Server) handleQSOSyncPair(w http.ResponseWriter, r *http.Request) {
	q := s.qsoSync(w)
	if q == nil {
		return
	}
	key := auth.Key(auth.ClientIP(r), "\x00qsosync")
	if ok, retry := s.d.Auth.Limiter.Allow(key); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
		writeErr(w, http.StatusTooManyRequests, "rate_limited", "too many attempts; try again later")
		return
	}
	var in qsosync.PairRequest
	if !decode(w, r, &in, false) {
		return
	}
	token, name, err := q.Pair(in.Code, in.Name)
	if errors.Is(err, qsosync.ErrBadCode) {
		s.d.Auth.Limiter.Fail(key)
		writeErr(w, http.StatusForbidden, "bad_code", err.Error())
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "cannot pair")
		return
	}
	s.d.Auth.Limiter.Reset(key)
	writeJSON(w, http.StatusOK, qsosync.PairResponse{Token: token, Name: name})
}

// syncAuthed wraps a handler for another node: it needs a sync token (Authorization: Bearer). Wrong tokens count against
// the caller's IP like failed logins.
func (s *Server) syncAuthed(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := s.qsoSync(w)
		if q == nil {
			return
		}
		key := auth.Key(auth.ClientIP(r), "\x00qsosync")
		if ok, retry := s.d.Auth.Limiter.Allow(key); !ok {
			w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
			writeErr(w, http.StatusTooManyRequests, "rate_limited", "too many attempts; try again later")
			return
		}
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			writeErr(w, http.StatusUnauthorized, "unauthorized", "sync token required")
			return
		}
		if _, ok := q.Authenticate(strings.TrimSpace(token)); !ok {
			s.d.Auth.Limiter.Fail(key)
			writeErr(w, http.StatusUnauthorized, "unauthorized", "unknown sync token")
			return
		}
		h(w, r)
	}
}

func (s *Server) handleQSOSyncChangesGet(w http.ResponseWriter, r *http.Request) {
	since, err := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	if err != nil || since < 0 {
		writeErr(w, http.StatusBadRequest, "bad_request", "since must be a number")
		return
	}
	limit := store.SyncPageMax
	if v := r.URL.Query().Get("limit"); v != "" {
		if limit, err = strconv.Atoi(v); err != nil || limit <= 0 {
			writeErr(w, http.StatusBadRequest, "bad_request", "invalid limit")
			return
		}
	}
	page, err := s.d.Store.SyncChanges(since, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "cannot read the QSO log")
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) handleQSOSyncChangesPost(w http.ResponseWriter, r *http.Request) {
	var in qsosync.ChangesRequest
	if !decodeMax(w, r, &in, false, qsosync.MaxRequestBody) {
		return
	}
	if len(in.QSOs) > qsosync.MaxItems || len(in.Deleted) > qsosync.MaxItems {
		writeErr(w, http.StatusRequestEntityTooLarge, "too_large", "too many changes in one request")
		return
	}
	res, err := s.d.Store.ApplySync(in.QSOs, in.Deleted)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "cannot store the changes")
		return
	}
	writeJSON(w, http.StatusOK, res)
}
