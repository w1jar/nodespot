package api_test

import (
	"testing"

	"github.com/w1jar/nodespot/internal/api"
	"github.com/w1jar/nodespot/internal/helper"
)

// The helper client and the demo both serve the SA818 serial port routes.
var (
	_ api.SA818SerialHost = (*helper.Client)(nil)
	_ api.SA818SerialHost = (*helper.DemoSystem)(nil)
)

func TestSA818SerialRoutes(t *testing.T) {
	fs := newFakeSys()
	e := newEnv(t, opts{sysHost: fs})
	var c helper.SA818SerialCheck
	if code := e.do("admin", "GET", "/api/radio/sa818/serial", nil, &c); code != 200 || c.Probed {
		t.Fatalf("check: %d %+v", code, c)
	}
	if code := e.do("admin", "GET", "/api/radio/sa818/serial?probe=1", nil, &c); code != 200 || !c.Answered {
		t.Fatalf("probe: %d %+v", code, c)
	}
	var p helper.SA818SerialPrepareResult
	if code := e.do("admin", "POST", "/api/radio/sa818/serial/prepare", nil, &p); code != 200 || !p.RebootNeeded {
		t.Fatalf("prepare: %d %+v", code, p)
	}
	if fs.got() != "sa818-check=false;sa818-check=true;sa818-prepare" {
		t.Fatalf("calls %q", fs.got())
	}
	aud, _ := e.st.ListAudit(5)
	if len(aud) == 0 || aud[0].Action != "radio.sa818.serial.prepare" {
		t.Fatalf("audit %+v", aud)
	}
	for _, role := range []string{"op", "viewer"} {
		if code := e.do(role, "POST", "/api/radio/sa818/serial/prepare", nil, nil); code != 403 {
			t.Errorf("%s prepare: %d", role, code)
		}
		if code := e.do(role, "GET", "/api/radio/sa818/serial", nil, nil); code != 403 {
			t.Errorf("%s check: %d", role, code)
		}
	}
}

func TestSA818SerialUnavailable(t *testing.T) {
	e := newEnv(t, opts{})
	expectErr(t, e, "admin", "GET", "/api/radio/sa818/serial", nil, 503, "system_unavailable")
	expectErr(t, e, "admin", "POST", "/api/radio/sa818/serial/prepare", nil, 503, "system_unavailable")
}

// With an MMDVM hat configured, the SA818 probe never reaches the helper: the
// hat is on the same serial port.
func TestSA818ProbeSkippedForMMDVM(t *testing.T) {
	fs := newFakeSys()
	e := newEnv(t, opts{sysHost: fs})
	var st map[string]any
	e.do("admin", "GET", "/api/station", nil, &st)
	st["radio"].(map[string]any)["preset"] = "mmdvm"
	if c := e.do("admin", "PUT", "/api/station", st, nil); c != 200 {
		t.Fatal(c)
	}
	var c helper.SA818SerialCheck
	if code := e.do("admin", "GET", "/api/radio/sa818/serial?probe=1", nil, &c); code != 200 || c.Probed {
		t.Fatalf("probe: %d %+v", code, c)
	}
	if fs.got() != "sa818-check=false" {
		t.Fatalf("calls %q", fs.got())
	}
}
