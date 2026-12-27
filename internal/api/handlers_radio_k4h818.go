package api

import (
	"context"
	"net/http"
	"time"

	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/store"
)

// k4h818Timeout bounds a node call that runs a K4H818 session: up to three
// handshake attempts of about 4 s each, then one command per register
// (internal/native/radio/k4h818).
const k4h818Timeout = 45 * time.Second

// K4H818JSON is GET /api/radio/k4h818: whether the radio interface has a
// K4H818, its serial device, and what the node last
// did with it, from the node's state file. Reading it sends nothing to the
// module.
type K4H818JSON struct {
	Available   bool   `json:"available"`
	Device      string `json:"device,omitempty"`
	DeviceError string `json:"deviceError,omitempty"`
	Port        string `json:"port,omitempty"`
	Reset       string `json:"reset,omitempty"`
	node.K4H818Detail
}

func (s *Server) radioK4H818Routes() {
	m := s.mux
	m.HandleFunc("GET /api/radio/k4h818", s.authed(s.handleK4H818Get))
	m.HandleFunc("POST /api/radio/k4h818/read", s.authed(s.handleK4H818Read))
}

func (s *Server) handleK4H818Get(w http.ResponseWriter, r *http.Request, _ store.User) {
	if !s.nodeReady(w) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	d, err := s.d.Node.RadioInfo(ctx)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	out := K4H818JSON{Available: d.Interface.K4H818, Device: d.K4H818Device, DeviceError: d.K4H818DeviceError,
		Port: d.Interface.K4H818Port, Reset: d.Interface.K4H818Reset, K4H818Detail: node.K4H818Detail{Untested: d.Interface.K4H818Untested()}}
	if d.K4H818 != nil {
		out.K4H818Detail = *d.K4H818
	}
	writeJSON(w, 200, out)
}

// handleK4H818Read reads the K4H818's firmware version and settings. It
// resets the module into setup mode and back, so it is audited, but it
// writes nothing.
func (s *Server) handleK4H818Read(w http.ResponseWriter, r *http.Request, u store.User) {
	if !s.nodeReady(w) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), k4h818Timeout)
	defer cancel()
	res, err := s.d.Node.K4H818Read(ctx)
	s.audit(u, "radio.k4h818.read", map[string]any{"ok": err == nil})
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	writeJSON(w, 200, res)
}
