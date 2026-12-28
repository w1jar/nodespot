package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"

	"github.com/w1jar/nodespot/internal/ambeserver/app"
	"github.com/w1jar/nodespot/internal/ambeserver/config"
	"github.com/w1jar/nodespot/internal/ambeserver/control"
	"github.com/w1jar/nodespot/internal/ambeserver/devices"
	"github.com/w1jar/nodespot/internal/store"
)

// Ambe is this machine's AMBE server (nodespot-ambe). control.Client
// implements it.
type Ambe interface {
	Status(ctx context.Context) (app.Status, error)
	Change(ctx context.Context, s config.Settings) (app.Status, error)
}

// AmbeOnlyHost is the part of the helper that makes this machine only an AMBE
// server, or a node again (sys_ambeonly.go).
type AmbeOnlyHost interface {
	AmbeOnly(ctx context.Context, on bool) error
}

// AmbeJSON is the answer of the /api/ambe routes.
type AmbeJSON struct {
	// Running is false while the AMBE server cannot be reached; there is no
	// status then.
	Running bool `json:"running"`
	// AmbeOnly is set on a machine that is only an AMBE server.
	AmbeOnly bool `json:"ambeOnly"`
	*app.Status
	// Uses says what the node uses each serial port for that it needs itself,
	// by the paths in Devices: no stick can be there.
	Uses map[string]string `json:"uses"`
}

func (s *Server) ambeRoutes() {
	m := s.mux
	m.HandleFunc("GET /api/ambe", s.authed(s.handleAmbeGet))
	m.HandleFunc("PUT /api/ambe", s.authed(s.handleAmbePut))
	m.HandleFunc("PUT /api/ambe/only", s.authed(s.handleAmbeOnlyPut))
}

// ambeOnly reports whether this machine is only an AMBE server.
func (s *Server) ambeOnly() bool {
	file := s.d.AmbeOnlyFile
	if file == "" {
		file = config.AmbeOnlyFile
	}
	_, err := os.Stat(file)
	return err == nil
}

func (s *Server) handleAmbeGet(w http.ResponseWriter, r *http.Request, _ store.User) {
	if s.d.Ambe == nil {
		s.ambeError(w, control.ErrUnavailable)
		return
	}
	st, err := s.d.Ambe.Status(r.Context())
	if errors.Is(err, control.ErrUnavailable) {
		writeJSON(w, 200, AmbeJSON{AmbeOnly: s.ambeOnly(), Uses: map[string]string{}})
		return
	}
	if err != nil {
		s.ambeError(w, err)
		return
	}
	s.writeAmbe(w, r, st)
}

func (s *Server) writeAmbe(w http.ResponseWriter, r *http.Request, st app.Status) {
	out := AmbeJSON{Running: true, AmbeOnly: s.ambeOnly(), Status: &st, Uses: map[string]string{}}
	if use, err := s.serialUse(r); err == nil {
		for _, d := range st.Devices {
			if what := use(d.Path); what != "" {
				out.Uses[d.Path] = what
			}
		}
	}
	writeJSON(w, 200, out)
}

// serialUse is what the node uses a serial port for ("" nothing). It fails if
// there is a node and it does not say.
func (s *Server) serialUse(r *http.Request) (func(path string) string, error) {
	if s.ambeOnly() {
		return func(string) string { return "" }, nil
	}
	if s.d.Node == nil {
		return nil, errors.New("there is no node")
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	st, err := s.d.Node.Station(ctx)
	return st.SerialUse, err
}

// handleAmbePut gives the AMBE server new settings. A stick on a port of the
// node's own radio is refused: the server's data would go to the radio.
func (s *Server) handleAmbePut(w http.ResponseWriter, r *http.Request, u store.User) {
	var in config.Settings
	if !decode(w, r, &in, false) {
		return
	}
	if s.d.Ambe == nil {
		s.ambeError(w, control.ErrUnavailable)
		return
	}
	use, err := s.serialUse(r)
	for _, e := range in.Encoders {
		if e.Type != config.Stick || e.Device == devices.Auto {
			continue
		}
		if err != nil {
			writeErr(w, http.StatusServiceUnavailable, "node_unavailable",
				"the node does not answer, so it is not known whether its radio is on "+e.Device+"; try again in a moment")
			return
		}
		if what := use(e.Device); what != "" {
			writeErr(w, http.StatusBadRequest, "bad_request", fmt.Sprintf("%s: %s is the port of %s", e.Name, e.Device, what))
			return
		}
	}
	st, err := s.d.Ambe.Change(r.Context(), in)
	if err != nil {
		s.ambeError(w, err)
		return
	}
	shared := 0
	for _, e := range st.Settings.Encoders {
		if e.Share {
			shared++
		}
	}
	s.audit(u, "ambe.save", map[string]any{"encoders": len(in.Encoders), "shared": shared})
	s.writeAmbe(w, r, st)
}

// handleAmbeOnlyPut turns the node of this machine off, so that it is only an
// AMBE server, or on again.
func (s *Server) handleAmbeOnlyPut(w http.ResponseWriter, r *http.Request, u store.User) {
	var in struct {
		On bool `json:"on"`
	}
	if !decode(w, r, &in, false) {
		return
	}
	h, ok := s.d.SysHost.(AmbeOnlyHost)
	if !ok || h == nil {
		writeErr(w, http.StatusServiceUnavailable, "system_unavailable", "not available: not installed from a package")
		return
	}
	err := h.AmbeOnly(r.Context(), in.On)
	s.audit(u, "ambe.only", map[string]any{"on": in.On, "ok": err == nil})
	s.broadcastNodeStatus() // it says whether there is a node
	if err != nil {
		s.systemError(w, err)
		return
	}
	s.handleAmbeGet(w, r, u)
}

func (s *Server) ambeError(w http.ResponseWriter, err error) {
	var invalid control.Invalid
	switch {
	case errors.As(err, &invalid):
		writeErr(w, http.StatusBadRequest, "bad_request", invalid.Reason)
	case errors.Is(err, control.ErrUnavailable):
		writeErr(w, http.StatusServiceUnavailable, "ambe_unavailable", control.ErrUnavailable.Error())
	default:
		writeErr(w, http.StatusBadGateway, "ambe_error", err.Error())
	}
}
