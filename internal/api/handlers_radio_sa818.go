package api

import (
	"context"
	"net/http"

	"github.com/w1jar/nodespot/internal/helper"
	"github.com/w1jar/nodespot/internal/native/radio"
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
	m.HandleFunc("GET /api/radio/sa818/serial", s.authed(s.handleSA818SerialCheck))
	m.HandleFunc("POST /api/radio/sa818/serial/prepare", s.authed(s.handleSA818SerialPrepare))
}

func (s *Server) sa818SerialHost(w http.ResponseWriter) SA818SerialHost {
	h, ok := s.d.SysHost.(SA818SerialHost)
	if !ok || h == nil {
		writeErr(w, http.StatusServiceUnavailable, "system_unavailable", "not available: not installed from a package")
		return nil
	}
	return h
}

// modemConfigured reports whether the radio is (or after a restart will be)
// an MMDVM hat or a K4H818. The hat is on the Pi's serial port, so nothing
// may be sent to that port as an SA818 command: the probe is skipped. A
// K4H818 is not sent SA818 commands either (what it does with them is not
// documented, docs/K4H818.md).
func (s *Server) modemConfigured(r *http.Request) bool {
	if s.d.Node == nil {
		return false
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	d, err := s.d.Node.RadioInfo(ctx)
	if err != nil {
		return false
	}
	return d.Interface.Preset == radio.PresetMMDVM || (d.Resolved != nil && d.Resolved.Preset == radio.PresetMMDVM) ||
		d.Interface.K4H818 || (d.Resolved != nil && d.Resolved.K4H818)
}

// handleSA818SerialCheck reports the Pi's serial port. ?probe=1 also sends the
// SA818 one AT+DMOCONNECT, never when the login console is on the port, and
// never when an MMDVM hat is the configured radio.
func (s *Server) handleSA818SerialCheck(w http.ResponseWriter, r *http.Request, _ store.User) {
	h := s.sa818SerialHost(w)
	if h == nil {
		return
	}
	probe := r.URL.Query().Get("probe") == "1" && !s.modemConfigured(r)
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
