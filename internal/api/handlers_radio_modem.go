package api

import (
	"context"
	"net/http"

	"github.com/w1jar/nodespot/internal/helper"
	"github.com/w1jar/nodespot/internal/store"
)

// RFHost is the part of the helper that prepares the Pi for an MMDVM hat
// (sys_rf.go). A SystemHost without it gives 503 on those routes.
type RFHost interface {
	RFPrepare(ctx context.Context) (helper.RFPrepareResult, error)
	RFDeviceCheck(ctx context.Context) (helper.RFDeviceCheck, error)
}

var (
	_ RFHost = (*helper.Client)(nil)
	_ RFHost = (*helper.DemoSystem)(nil)
)

// modemRoutes are the MMDVM modem (the mmdvm radio preset). The modem's
// unique ID is never part of an answer: the node does not pass it on.
func (s *Server) modemRoutes() {
	m := s.mux
	m.HandleFunc("GET /api/radio/modem", s.authed(s.handleModemGet))
	m.HandleFunc("POST /api/radio/modem/reset", s.authed(s.handleModemReset))
	m.HandleFunc("GET /api/radio/modem/rxtune", s.authed(s.handleRXTuneGet))
	m.HandleFunc("POST /api/radio/modem/rxtune", s.authed(s.handleRXTunePost))
	m.HandleFunc("GET /api/radio/device-check", s.authed(s.handleRFDeviceCheck))
	m.HandleFunc("POST /api/radio/prepare", s.authed(s.handleRFPrepare))
}

// handleModemGet reports the modem: board, firmware, state and flags.
func (s *Server) handleModemGet(w http.ResponseWriter, r *http.Request, _ store.User) {
	if !s.nodeReady(w) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	mi, err := s.d.Node.ModemStatus(ctx)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	writeJSON(w, 200, mi)
}

// handleModemReset closes the modem's serial port and opens it again.
func (s *Server) handleModemReset(w http.ResponseWriter, r *http.Request, u store.User) {
	if !s.nodeReady(w) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	mi, err := s.d.Node.ModemReset(ctx)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	s.audit(u, "radio.modem.reset", nil)
	writeJSON(w, 200, mi)
}

// handleRXTuneGet reports the hat's receive tuner.
func (s *Server) handleRXTuneGet(w http.ResponseWriter, r *http.Request, _ store.User) {
	if !s.nodeReady(w) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	t, err := s.d.Node.RXTune(ctx, "status", nil)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	writeJSON(w, 200, t)
}

// handleRXTunePost starts the receive tuner (the node restarts into it),
// saves its offset, discards it or searches again.
func (s *Server) handleRXTunePost(w http.ResponseWriter, r *http.Request, u store.User) {
	var in struct {
		Action   string `json:"action"`
		OffsetHz *int   `json:"offsetHz"`
	}
	if !decode(w, r, &in, false) {
		return
	}
	switch in.Action {
	case "start", "save", "discard", "again":
	default:
		writeErr(w, http.StatusBadRequest, "bad_request", "action must be start, save, discard or again")
		return
	}
	if in.Action == "save" && in.OffsetHz == nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "save needs offsetHz")
		return
	}
	if in.Action != "save" {
		in.OffsetHz = nil
	}
	if !s.nodeReady(w) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	t, err := s.d.Node.RXTune(ctx, in.Action, in.OffsetHz)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	detail := map[string]any{"action": in.Action}
	if in.OffsetHz != nil {
		detail["offsetHz"] = *in.OffsetHz
	}
	s.audit(u, "radio.modem.rxtune", detail)
	writeJSON(w, 200, t)
}

func (s *Server) rfHost(w http.ResponseWriter) RFHost {
	h, ok := s.d.SysHost.(RFHost)
	if !ok || h == nil {
		writeErr(w, http.StatusServiceUnavailable, "system_unavailable", "not available: not installed from a package")
		return nil
	}
	return h
}

// handleRFDeviceCheck reports the hat's serial port and the boot settings.
func (s *Server) handleRFDeviceCheck(w http.ResponseWriter, r *http.Request, _ store.User) {
	h := s.rfHost(w)
	if h == nil {
		return
	}
	c, err := h.RFDeviceCheck(r.Context())
	if err != nil {
		s.systemError(w, err)
		return
	}
	out := rfDeviceCheckOut{RFDeviceCheck: c}
	// The I2C bus of the display is part of the same check; a failure there
	// leaves it out rather than failing the serial check.
	if ih, ok := s.d.SysHost.(I2CHost); ok && ih != nil {
		bus, addr := s.displayWiring(r)
		if ic, err := ih.I2CDeviceCheck(r.Context(), bus, addr); err == nil {
			out.I2C = &ic
		}
	}
	// A Nextion screen's port is checked the same way.
	if s.d.Node != nil {
		ctx, cancel := nodeCtx(r)
		if st, err := s.d.Node.DisplayStatus(ctx); err == nil {
			out.Nextion = s.nextionCheck(ctx, st)
		}
		cancel()
	}
	writeJSON(w, 200, out)
}

// rfDeviceCheckOut is the device check: the serial port of the hat and, when
// the helper can check it, the display's I2C bus.
type rfDeviceCheckOut struct {
	helper.RFDeviceCheck
	I2C *helper.I2CDeviceCheck `json:"i2c,omitempty"`
	// Nextion is the way to a Nextion screen, when one is set up.
	Nextion *NextionCheck `json:"nextion,omitempty"`
}

// handleRFPrepare frees the Pi's UART for the hat (serial console off,
// Bluetooth moved off it) and says whether a reboot is needed.
func (s *Server) handleRFPrepare(w http.ResponseWriter, r *http.Request, u store.User) {
	h := s.rfHost(w)
	if h == nil {
		return
	}
	res, err := h.RFPrepare(r.Context())
	if err != nil {
		s.audit(u, "radio.prepare", map[string]any{"ok": false})
		s.systemError(w, err)
		return
	}
	s.audit(u, "radio.prepare", map[string]any{"ok": true, "changes": len(res.Changes), "reboot": res.RebootNeeded})
	s.d.Logger.Printf("radio: Pi prepared for the MMDVM hat by %s (%d changes, reboot needed: %v)", u.Username, len(res.Changes), res.RebootNeeded)
	writeJSON(w, 200, res)
}
