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
	linux, err := s.d.Auth.LinuxLogin()
	if err != nil {
		s.internal(w, err)
		return
	}
	// hotspot: this request came in over the setup hotspot (the web UI warns
	// that a login typed there can be read by others in range). station:
	// the node runs but has no callsign yet, so the one-screen station setup
	// follows the first login. needed: nobody has signed in yet. linuxLogin:
	// Linux users of this computer sign in, not the node's own account.
	out := map[string]any{"needed": need, "linuxLogin": linux, "hotspot": viaHotspot(r), "station": s.nodeJSON().SetupNeeded}
	// An install made from an SD card image (docs/IMAGE.md).
	if fr := s.firstRun(); need && fr != nil {
		out["firstRun"] = fr
	} else if need && s.d.Auth.NobodyCanLogin(r.Context()) {
		out["nobody"] = true // no Linux user could sign in; the page says what to do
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

// firstRunBusy answers 409 while the first run updates the node: sign-in opens
// afterwards, so that its restart cuts nobody off.
func (s *Server) firstRunBusy(w http.ResponseWriter) bool {
	if need, err := s.d.Auth.SetupNeeded(); err == nil && !need || s.firstRun() == nil {
		return false
	}
	writeErr(w, http.StatusConflict, "first_run", "the node is still updating itself; you can sign in when it is done")
	return true
}

// ImageSetup is the part of the helper that setup needs on an image install.
type ImageSetup interface {
	FirstRunAction(ctx context.Context, action string) error
}

// setupOpen answers 409 once somebody has signed in.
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
// no login: nobody can sign in yet, and all it can do is try again or skip the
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

func (s *Server) helperError(w http.ResponseWriter, err error) {
	s.d.Logger.Printf("%v", err)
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

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var in struct{ Username, Password string }
	if !decode(w, r, &in, false) || s.firstRunBusy(w) {
		return
	}
	tok, u, err := s.d.Auth.Login(r.Context(), auth.ClientIP(r), strings.TrimSpace(in.Username), in.Password)
	switch {
	case err == nil:
		s.d.Auth.SetCookie(w, r, tok)
		writeJSON(w, 200, userJSON(u))
	case s.rateLimited(w, err):
	case errors.Is(err, auth.ErrBadCredentials):
		writeErr(w, http.StatusUnauthorized, "bad_credentials", "incorrect username or password")
	case errors.Is(err, auth.ErrLinuxUnavailable):
		s.helperError(w, err)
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
	err := s.d.Auth.ChangePassword(r.Context(), auth.ClientIP(r), u, in.Current, in.New, auth.TokenFrom(r))
	var bad *auth.PasswordError
	switch {
	case err == nil:
		s.audit(u, "password.change", map[string]any{"linux": u.Linux})
		noContent(w)
	case s.rateLimited(w, err):
	case errors.Is(err, auth.ErrBadCredentials):
		writeErr(w, http.StatusForbidden, "bad_credentials", "current password is incorrect")
	case errors.As(err, &bad):
		writeErr(w, http.StatusBadRequest, "bad_request", bad.Error())
	case errors.Is(err, auth.ErrLinuxUnavailable):
		s.helperError(w, err)
	default:
		s.internal(w, err)
	}
}
