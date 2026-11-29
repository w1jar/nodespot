package api

import (
	"context"
	"net/http"

	"github.com/w1jar/nodespot/internal/helper"
	"github.com/w1jar/nodespot/internal/store"
)

// SA818SerialHost is the part of the helper that checks and prepares the
// Pi's serial port for an SA818 on the UART (the SHARI PiHat and Pi Zero
// board; sys_sa818serial.go). A SystemHost without it gives 503 on these
// routes.
type SA818SerialHost interface {
	SA818SerialCheck(ctx context.Context, probe bool) (helper.SA818SerialCheck, error)
	SA818SerialPrepare(ctx context.Context) (helper.SA818SerialPrepareResult, error)
}

func (s *Server) radioSA818Routes() {
	m := s.mux
	m.HandleFunc("GET /api/radio/sa818/serial", s.authed(store.RoleAdmin, s.handleSA818SerialCheck))
	m.HandleFunc("POST /api/radio/sa818/serial/prepare", s.authed(store.RoleAdmin, s.handleSA818SerialPrepare))
}

func (s *Server) sa818SerialHost(w http.ResponseWriter) SA818SerialHost {
	h, ok := s.d.SysHost.(SA818SerialHost)
	if !ok || h == nil {
		writeErr(w, http.StatusServiceUnavailable, "system_unavailable", "not available: not installed from a package")
		return nil
	}
	return h
}

// handleSA818SerialCheck reports the Pi's serial port. ?probe=1 also sends the
// SA818 one AT+DMOCONNECT, never when the login console is on the port.
func (s *Server) handleSA818SerialCheck(w http.ResponseWriter, r *http.Request, _ store.User) {
	h := s.sa818SerialHost(w)
	if h == nil {
		return
	}
	probe := r.URL.Query().Get("probe") == "1"
	res, err := h.SA818SerialCheck(r.Context(), probe)
	if err != nil {
		s.systemError(w, err)
		return
	}
	writeJSON(w, 200, res)
}

// handleSA818SerialPrepare enables the Pi's UART and takes the login console
// off it. It takes effect after a reboot (rebootNeeded in the answer).
func (s *Server) handleSA818SerialPrepare(w http.ResponseWriter, r *http.Request, u store.User) {
	h := s.sa818SerialHost(w)
	if h == nil {
		return
	}
	res, err := h.SA818SerialPrepare(r.Context())
	if err != nil {
		s.audit(u, "radio.sa818.serial.prepare", map[string]any{"ok": false})
		s.systemError(w, err)
		return
	}
	s.audit(u, "radio.sa818.serial.prepare", map[string]any{"ok": true, "method": res.Method, "changes": len(res.Changes)})
	s.d.Logger.Printf("radio: SA818 serial port prepared by %s (%s, %d changes)", u.Username, res.Method, len(res.Changes))
	writeJSON(w, 200, res)
}
