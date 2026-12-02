package api_test

import (
	"sync"
	"testing"

	"github.com/w1jar/nodespot/internal/api"
	"github.com/w1jar/nodespot/internal/helper"
	"github.com/w1jar/nodespot/internal/native/display"
	"github.com/w1jar/nodespot/internal/native/node"
)

type stubDisplay struct {
	mu    sync.Mutex
	tests int
	err   error
	// st, when set, is the status reported.
	st *display.Status
}

func (d *stubDisplay) Status() display.Status {
	if d.st != nil {
		return *d.st
	}
	return display.Status{Enabled: true, Found: true, Controller: "sh1106", Bus: 1, Address: "0x3d"}
}
func (d *stubDisplay) Test() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.err != nil {
		return d.err
	}
	d.tests++
	return nil
}

func TestDisplayRoutes(t *testing.T) {
	sd := &stubDisplay{}
	e := newEnv(t, opts{display: sd})
	var st display.Status
	if c := e.do("admin", "GET", "/api/display", nil, &st); c != 200 || !st.Enabled || !st.Found || st.Controller != "sh1106" {
		t.Fatalf("%d %+v", c, st)
	}
	if c := e.do("admin", "POST", "/api/display/test", nil, &st); c != 200 || sd.tests != 1 {
		t.Fatalf("%d, %d tests", c, sd.tests)
	}
	aud, _ := e.st.ListAudit(5)
	if len(aud) == 0 || aud[0].Action != "display.test" {
		t.Fatalf("audit %+v", aud)
	}
	sd.err = display.ErrDisabled
	expectErr(t, e, "admin", "POST", "/api/display/test", nil, 409, "node_refused")
	for _, role := range []string{"op", "viewer"} {
		expectErr(t, e, role, "GET", "/api/display", nil, 403, "forbidden")
		expectErr(t, e, role, "POST", "/api/display/test", nil, 403, "forbidden")
		expectErr(t, e, role, "POST", "/api/display/prepare", nil, 403, "forbidden")
	}
	if sd.tests != 1 {
		t.Errorf("a refused call reached the display: %d tests", sd.tests)
	}
}

// Without a display runner the status follows the saved settings.
func TestDisplayStatusFromSettings(t *testing.T) {
	cfg := testNodeConfig()
	bus := 0
	cfg.Station.Display = &node.DisplayConfig{Enabled: true, Controller: "sh1106", Bus: &bus, Address: "0x3d"}
	e := newEnv(t, opts{nodeCfg: cfg})
	var st display.Status
	if c := e.do("admin", "GET", "/api/display", nil, &st); c != 200 ||
		!st.Enabled || st.Found || st.Controller != "sh1106" || st.Bus != 0 || st.Address != "0x3d" {
		t.Fatalf("%d %+v", c, st)
	}
	expectErr(t, e, "admin", "POST", "/api/display/test", nil, 409, "node_refused")
	e.stopNode()
	expectErr(t, e, "admin", "GET", "/api/display", nil, 503, "node_unavailable")
}

func TestDisplayPrepareAndDeviceCheck(t *testing.T) {
	cfg := testNodeConfig()
	cfg.Station.Display = &node.DisplayConfig{Enabled: true, Address: "0x3d"}
	fs := newFakeSys()
	e := newEnv(t, opts{sysHost: fs, nodeCfg: cfg})
	var res helper.I2CPrepareResult
	if c := e.do("admin", "POST", "/api/display/prepare", nil, &res); c != 200 || !res.RebootNeeded || len(res.Changes) != 1 {
		t.Fatalf("%d %+v", c, res)
	}
	if fs.got() != "i2c-prepare 1 0x3d" {
		t.Fatalf("calls %q", fs.got())
	}
	aud, _ := e.st.ListAudit(5)
	if len(aud) == 0 || aud[0].Action != "display.prepare" {
		t.Fatalf("audit %+v", aud)
	}
	var chk struct {
		helper.RFDeviceCheck
		I2C *helper.I2CDeviceCheck `json:"i2c"`
	}
	if c := e.do("admin", "GET", "/api/radio/device-check", nil, &chk); c != 200 || chk.LinkTarget != "ttyAMA0" ||
		chk.I2C == nil || chk.I2C.Address != "0x3d" || !chk.I2C.Found || chk.I2C.Device != "/dev/i2c-1" {
		t.Fatalf("%d %+v %+v", c, chk, chk.I2C)
	}
	e2 := newEnv(t, opts{})
	expectErr(t, e2, "admin", "POST", "/api/display/prepare", nil, 503, "system_unavailable")
}

// A Nextion screen's port is checked: the device must exist, and "modem"
// needs the MMDVM hat.
func TestDisplayNextionCheck(t *testing.T) {
	sd := &stubDisplay{st: &display.Status{Type: "nextion", Enabled: true, Found: true, Port: "/dev/null", Baud: 9600, Layout: "standard"}}
	e := newEnv(t, opts{display: sd})
	var out struct {
		display.Status
		Nextion *api.NextionCheck `json:"nextion"`
	}
	if c := e.do("admin", "GET", "/api/display", nil, &out); c != 200 || out.Nextion == nil || !out.Nextion.Exists || out.Nextion.Problem != "" {
		t.Fatalf("%d %+v", c, out.Nextion)
	}
	sd.st.Port = "/dev/nodespot-no-such-port"
	out.Nextion = nil
	if c := e.do("admin", "GET", "/api/display", nil, &out); c != 200 || out.Nextion == nil || out.Nextion.Exists || out.Nextion.Problem == "" {
		t.Fatalf("%d %+v", c, out.Nextion)
	}
	// The test rig has no MMDVM radio: the hat is not there, and it says why.
	sd.st.Port = "modem"
	out.Nextion = nil
	if c := e.do("admin", "GET", "/api/display", nil, &out); c != 200 || out.Nextion == nil || !out.Nextion.Modem || out.Nextion.HatPresent || out.Nextion.Problem == "" {
		t.Fatalf("%d %+v", c, out.Nextion)
	}
	// An OLED has no such check.
	sd.st = nil
	out.Nextion = nil
	if c := e.do("admin", "GET", "/api/display", nil, &out); c != 200 || out.Nextion != nil {
		t.Fatalf("%d %+v", c, out.Nextion)
	}
}
