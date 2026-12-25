package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/w1jar/nodespot/internal/auth"
	"github.com/w1jar/nodespot/internal/helper"
	"github.com/w1jar/nodespot/internal/store"
)

func (s *Server) handleSetupGet(w http.ResponseWriter, r *http.Request) {
	need, err := s.d.Auth.SetupNeeded()
	if err != nil {
		s.internal(w, err)
		return
	}
	// hotspot: this request came in over the setup hotspot (the web UI warns
	// that a login typed there can be read by others in range). station:
	// the node runs but has no callsign yet, so the one-screen station setup
	// follows the first login.
	out := map[string]any{"needed": need, "hotspot": viaHotspot(r), "station": s.nodeJSON().SetupNeeded}
	// An install made from an SD card image (docs/IMAGE.md).
	if need && s.d.FirstRunDir != "" && helper.IsImageInstall(s.d.FirstRunDir) {
		out["systemLogin"] = true
		if fr := s.firstRun(); fr != nil {
			out["firstRun"] = fr
		}
	}
	writeJSON(w, 200, out)
}

// firstRun is the state of an image's first run, nil when there is none or it
// is over.
func (s *Server) firstRun() *helper.FirstRunState {
	if s.d.FirstRunDir == "" {
		return nil
	}
	return helper.ReadFirstRun(s.d.FirstRunDir, s.d.FirstRunRunDir)
}

// firstRunBusy answers 409 while the first run updates the node: setup opens
// afterwards, so that its restart cuts nobody off.
func (s *Server) firstRunBusy(w http.ResponseWriter) bool {
	if s.firstRun() == nil {
		return false
	}
	writeErr(w, http.StatusConflict, "first_run", "the node is still updating itself; setup opens when it is done")
	return true
}

// ImageSetup is the part of the helper that setup needs on an image install.
type ImageSetup interface {
	FirstRunAction(ctx context.Context, action string) error
	SystemLogin(ctx context.Context, user, password string) (bool, error)
}

// setupOpen answers 409 once the account exists.
func (s *Server) setupOpen(w http.ResponseWriter) bool {
	need, err := s.d.Auth.SetupNeeded()
	if err != nil {
		s.internal(w, err)
		return false
	}
	if !need {
		writeErr(w, http.StatusConflict, "setup_done", "setup has already been completed")
	}
	return need
}

func (s *Server) imageSetup(w http.ResponseWriter) ImageSetup {
	if s.d.FirstRunDir == "" || !helper.IsImageInstall(s.d.FirstRunDir) {
		writeErr(w, http.StatusNotFound, "not_available", "this node was not installed from an image")
		return nil
	}
	if s.d.ImageSetup == nil {
		writeErr(w, http.StatusServiceUnavailable, "helper_unavailable", "the nodespot helper is not available")
		return nil
	}
	return s.d.ImageSetup
}

// handleFirstRunAction answers a first run that is offline or failed. It needs
// no login: there is no account yet, and all it can do is try again or skip the
// updates.
func (s *Server) handleFirstRunAction(w http.ResponseWriter, r *http.Request) {
	var in struct{ Action string }
	if !decode(w, r, &in, false) || !s.setupOpen(w) {
		return
	}
	h := s.imageSetup(w)
	if h == nil {
		return
	}
	if in.Action != helper.FirstRunRetry && in.Action != helper.FirstRunContinue {
		writeErr(w, http.StatusBadRequest, "bad_request", "action must be retry or continue")
		return
	}
	if st := s.firstRun(); st == nil || st.State != helper.FirstRunOffline && st.State != helper.FirstRunFailed {
		writeErr(w, http.StatusConflict, "first_run", "the first run is not waiting for an answer")
		return
	}
	if err := h.FirstRunAction(r.Context(), in.Action); err != nil {
		s.helperError(w, err)
		return
	}
	noContent(w)
}

// handleSystemLogin exchanges the Linux user name and password set in
// Raspberry Pi Imager for the setup code: on an image nobody has seen a
// terminal that shows it. Misses count against the same limit as wrong codes.
func (s *Server) handleSystemLogin(w http.ResponseWriter, r *http.Request) {
	var in struct{ Username, Password string }
	if !decode(w, r, &in, false) || !s.setupOpen(w) {
		return
	}
	h := s.imageSetup(w)
	if h == nil || s.firstRunBusy(w) {
		return
	}
	key := auth.Key(auth.ClientIP(r), "setup")
	if ok, retry := s.d.Auth.Limiter.Allow(key); !ok {
		s.rateLimited(w, &auth.RateLimitError{RetryAfter: retry})
		return
	}
	ok, err := h.SystemLogin(r.Context(), strings.TrimSpace(in.Username), in.Password)
	if err != nil {
		s.helperError(w, err)
		return
	}
	if !ok {
		s.d.Auth.Limiter.Fail(key)
		writeErr(w, http.StatusForbidden, "bad_credentials", "incorrect user name or password")
		return
	}
	code, err := s.d.Auth.EnsureSetupCode()
	if err != nil {
		s.internal(w, err)
		return
	}
	if code == "" { // someone else finished setup meanwhile
		writeErr(w, http.StatusConflict, "setup_done", "setup has already been completed")
		return
	}
	s.d.Auth.Limiter.Reset(key)
	writeJSON(w, 200, map[string]string{"code": code})
}

func (s *Server) helperError(w http.ResponseWriter, err error) {
	s.d.Logger.Printf("setup: %v", err)
	writeErr(w, http.StatusServiceUnavailable, "helper_unavailable", "the nodespot helper is not available")
}

func (s *Server) rateLimited(w http.ResponseWriter, err error) bool {
	var rl *auth.RateLimitError
	if !errors.As(err, &rl) {
		return false
	}
	secs := int(rl.RetryAfter/time.Second) + 1
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	writeErr(w, http.StatusTooManyRequests, "rate_limited", "too many attempts, try again later")
	return true
}

func (s *Server) handleSetupPost(w http.ResponseWriter, r *http.Request) {
	var in struct{ Code, Username, Password string }
	if !decode(w, r, &in, false) || s.firstRunBusy(w) {
		return
	}
	tok, _, err := s.d.Auth.CompleteSetup(auth.ClientIP(r), in.Code, strings.TrimSpace(in.Username), in.Password)
	switch {
	case err == nil:
		s.d.Auth.SetCookie(w, r, tok)
		noContent(w)
	case s.rateLimited(w, err):
	case errors.Is(err, auth.ErrSetupDone):
		writeErr(w, http.StatusConflict, "setup_done", "setup has already been completed")
	case errors.Is(err, auth.ErrBadSetupCode):
		writeErr(w, http.StatusForbidden, "bad_setup_code", "incorrect setup code")
	case errors.Is(err, store.ErrExists):
		writeErr(w, http.StatusConflict, "exists", "user already exists")
	default:
		// Validation errors (username/password rules) are safe to show.
		if strings.HasPrefix(err.Error(), "username") || strings.HasPrefix(err.Error(), "password") {
			writeErr(w, http.StatusBadRequest, "bad_request", err.Error())
			return
		}
		s.internal(w, err)
	}
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var in struct{ Username, Password string }
	if !decode(w, r, &in, false) {
		return
	}
	tok, u, err := s.d.Auth.Login(auth.ClientIP(r), strings.TrimSpace(in.Username), in.Password)
	switch {
	case err == nil:
		s.d.Auth.SetCookie(w, r, tok)
		writeJSON(w, 200, userJSON(u))
	case s.rateLimited(w, err):
	case errors.Is(err, auth.ErrBadCredentials):
		writeErr(w, http.StatusUnauthorized, "bad_credentials", "incorrect username or password")
	default:
		s.internal(w, err)
	}
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if tok := auth.TokenFrom(r); tok != "" {
		_ = s.d.Auth.EndSession(tok)
	}
	s.d.Auth.ClearCookie(w, r)
	noContent(w)
}

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request, u store.User) {
	writeJSON(w, 200, userJSON(u))
}

func (s *Server) handlePassword(w http.ResponseWriter, r *http.Request, u store.User) {
	var in struct{ Current, New string }
	if !decode(w, r, &in, false) {
		return
	}
	full, err := s.d.Store.UserByID(u.ID)
	if err != nil {
		s.internal(w, err)
		return
	}
	key := auth.Key(auth.ClientIP(r), "pw:"+u.Username)
	if ok, _ := s.d.Auth.Limiter.Allow(key); !ok {
		writeErr(w, http.StatusTooManyRequests, "rate_limited", "too many attempts, try again later")
		return
	}
	ok, _ := auth.VerifyPassword(in.Current, full.PWHash)
	if !ok {
		s.d.Auth.Limiter.Fail(key)
		writeErr(w, http.StatusForbidden, "bad_credentials", "current password is incorrect")
		return
	}
	if err := auth.ValidatePassword(in.New); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	hash, err := auth.HashPassword(in.New)
	if err != nil {
		s.internal(w, err)
		return
	}
	if err := s.d.Store.UpdateUserPassword(u.ID, hash); err != nil {
		s.internal(w, err)
		return
	}
	s.d.Auth.Limiter.Reset(key)
	// Sign out other devices; keep this session.
	_ = s.d.Store.DeleteUserSessions(u.ID, auth.SessionHash(auth.TokenFrom(r)))
	noContent(w)
}
