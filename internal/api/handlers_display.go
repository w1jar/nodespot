package api

import (
	"context"
	"net/http"
	"os"

	"github.com/w1jar/nodespot/internal/helper"
	"github.com/w1jar/nodespot/internal/native/display"
	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/store"
)

// I2CHost is the part of the helper that prepares the Pi's I2C bus for the
// display (sys_i2c.go). A SystemHost without it gives 503 on those routes and
// leaves the I2C part out of the device check.
type I2CHost interface {
	I2CPrepare(ctx context.Context, bus int, addr uint8) (helper.I2CPrepareResult, error)
	I2CDeviceCheck(ctx context.Context, bus int, addr uint8) (helper.I2CDeviceCheck, error)
}

var (
	_ I2CHost = (*helper.Client)(nil)
	_ I2CHost = (*helper.DemoSystem)(nil)
)

// displayRoutes are the small I2C OLED display. All admin only.
func (s *Server) displayRoutes() {
	m := s.mux
	m.HandleFunc("GET /api/display", s.authed(store.RoleAdmin, s.handleDisplayGet))
	m.HandleFunc("POST /api/display/test", s.authed(store.RoleAdmin, s.handleDisplayTest))
	m.HandleFunc("POST /api/display/prepare", s.authed(store.RoleAdmin, s.handleDisplayPrepare))
}

// displayWiring is the saved bus and address of the display (the defaults
// when unset or the node cannot be asked).
func (s *Server) displayWiring(r *http.Request) (int, uint8) {
	bus, addr := 1, uint8(0x3c)
	if s.d.Node == nil {
		return bus, addr
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	if st, err := s.d.Node.DisplayStatus(ctx); err == nil {
		bus = st.Bus
		if a, err := parseAddr(st.Address); err == nil {
			addr = a
		}
	}
	return bus, addr
}

func parseAddr(s string) (uint8, error) { return node.ParseI2CAddress(s) }

// handleDisplayGet reports the display: enabled, found, the error when it
// is not, and the chip and wiring.
func (s *Server) handleDisplayGet(w http.ResponseWriter, r *http.Request, _ store.User) {
	if !s.nodeReady(w) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	st, err := s.d.Node.DisplayStatus(ctx)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	writeJSON(w, 200, displayOut{Status: st, Nextion: s.nextionCheck(ctx, st)})
}

// displayOut is the display's status and, for a Nextion screen, whether its
// port is there.
type displayOut struct {
	display.Status
	Nextion *NextionCheck `json:"nextion,omitempty"`
}

// NextionCheck is whether the way to a Nextion screen is there: for a serial
// port, that the device exists; for "modem", that the MMDVM hat is present.
type NextionCheck struct {
	Port string `json:"port"`
	// Modem is true for the hat's own port.
	Modem bool `json:"modem"`
	// Exists is true when the serial device exists (a serial port).
	Exists bool `json:"exists"`
	// HatPresent is true when the MMDVM modem is open (the modem port).
	HatPresent bool `json:"hatPresent"`
	// Problem says in plain words what is wrong; empty when all is well.
	Problem string `json:"problem,omitempty"`
}

// nextionCheck checks the way to the Nextion screen the settings name. It is
// nil when the display is not a Nextion screen with a port.
func (s *Server) nextionCheck(ctx context.Context, st display.Status) *NextionCheck {
	if st.Type != display.TypeNextion || st.Port == "" {
		return nil
	}
	c := &NextionCheck{Port: st.Port}
	if st.Port == display.PortModem {
		c.Modem = true
		mi, err := s.d.Node.ModemStatus(ctx)
		switch {
		case err != nil:
			c.Problem = "The node could not be asked about the modem."
		case !mi.Configured:
			c.Problem = "The radio is not set to the MMDVM modem, so there is no hat port."
		case !mi.Running:
			c.Problem = "The modem starts after the node restarts."
		case !mi.Connected:
			c.Problem = "The MMDVM modem is not answering: no hat found."
		default:
			c.HatPresent = true
		}
		return c
	}
	fi, err := os.Stat(st.Port)
	switch {
	case err != nil:
		c.Problem = "There is no such serial port. Check the wiring, the adapter and that the serial port is turned on."
	case fi.Mode()&os.ModeCharDevice == 0:
		c.Problem = "That is not a serial port."
	default:
		c.Exists = true
	}
	return c
}

// handleDisplayTest shows the test pattern for about ten seconds. It is
// refused (409) while the display is switched off in the settings.
func (s *Server) handleDisplayTest(w http.ResponseWriter, r *http.Request, u store.User) {
	if !s.nodeReady(w) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	st, err := s.d.Node.DisplayTest(ctx)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	s.audit(u, "display.test", nil)
	writeJSON(w, 200, st)
}

// handleDisplayPrepare turns the Pi's I2C bus on and loads i2c-dev at boot,
// and says whether a reboot is needed.
func (s *Server) handleDisplayPrepare(w http.ResponseWriter, r *http.Request, u store.User) {
	h, ok := s.d.SysHost.(I2CHost)
	if !ok || h == nil {
		writeErr(w, http.StatusServiceUnavailable, "system_unavailable", "not available: not installed from a package")
		return
	}
	bus, addr := s.displayWiring(r)
	res, err := h.I2CPrepare(r.Context(), bus, addr)
	if err != nil {
		s.audit(u, "display.prepare", map[string]any{"ok": false})
		s.systemError(w, err)
		return
	}
	s.audit(u, "display.prepare", map[string]any{"ok": true, "changes": len(res.Changes), "reboot": res.RebootNeeded})
	s.d.Logger.Printf("display: I2C prepared by %s (%d changes, reboot needed: %v)", u.Username, len(res.Changes), res.RebootNeeded)
	writeJSON(w, 200, res)
}
