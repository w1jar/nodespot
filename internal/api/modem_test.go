package api_test

import (
	"strings"
	"testing"

	"github.com/w1jar/nodespot/internal/helper"
	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/native/node/nodetest"
)

func mmdvmNodeConfig() *node.Config {
	c := testNodeConfig()
	c.Station.Radio = node.RadioConfig{Preset: "mmdvm"}
	return c
}

func TestModemStatusAndReset(t *testing.T) {
	t.Parallel()
	m := &nodetest.DemoModem{}
	e := newEnv(t, opts{modem: m, nodeCfg: mmdvmNodeConfig()})
	var mi node.ModemInfo
	if c := e.do("admin", "GET", "/api/radio/modem", nil, &mi); c != 200 {
		t.Fatalf("status %d", c)
	}
	if !mi.Configured || !mi.Running || !mi.Connected || mi.Board != "MMDVM_HS" || mi.Firmware != "1.6.1" ||
		mi.Protocol != 1 || mi.BuildDate != "2023-11-15" || !mi.DuplexCapable || mi.State != "idle" || !mi.DetectOnly {
		t.Errorf("modem %+v", mi)
	}
	code, raw, _ := e.raw("GET", "/api/radio/modem", nil, e.ck["admin"], nil)
	if code != 200 || strings.Contains(strings.ToLower(string(raw)), "udid") {
		t.Errorf("GET /api/radio/modem %d names a unique ID: %s", code, raw)
	}
	if c := e.do("admin", "POST", "/api/radio/modem/reset", nil, &mi); c != 200 || m.Reopens() != 1 {
		t.Fatalf("reset %d, %d reopens", c, m.Reopens())
	}
	aud, _ := e.st.ListAudit(5)
	if len(aud) == 0 || aud[0].Action != "radio.modem.reset" {
		t.Fatalf("audit %+v", aud)
	}
}

// Without the mmdvm preset there is no modem to reset.
func TestModemNone(t *testing.T) {
	t.Parallel()
	e := newEnv(t, opts{})
	var mi node.ModemInfo
	if c := e.do("admin", "GET", "/api/radio/modem", nil, &mi); c != 200 || mi.Configured || mi.Running {
		t.Fatalf("%d %+v", c, mi)
	}
	expectErr(t, e, "admin", "POST", "/api/radio/modem/reset", nil, 409, "node_refused")
	e.stopNode()
	expectErr(t, e, "admin", "GET", "/api/radio/modem", nil, 503, "node_unavailable")
}

func TestRFPrepareRoutes(t *testing.T) {
	t.Parallel()
	fs := newFakeSys()
	e := newEnv(t, opts{sysHost: fs})
	var res helper.RFPrepareResult
	if c := e.do("admin", "POST", "/api/radio/prepare", nil, &res); c != 200 || !res.RebootNeeded || len(res.Changes) != 1 {
		t.Fatalf("%d %+v", c, res)
	}
	if fs.got() != "rf-prepare" {
		t.Fatalf("calls %q", fs.got())
	}
	aud, _ := e.st.ListAudit(5)
	if len(aud) == 0 || aud[0].Action != "radio.prepare" {
		t.Fatalf("audit %+v", aud)
	}
	var chk helper.RFDeviceCheck
	if c := e.do("admin", "GET", "/api/radio/device-check", nil, &chk); c != 200 || chk.LinkTarget != "ttyAMA0" {
		t.Fatalf("%d %+v", c, chk)
	}
	if fs.got() != "rf-prepare" {
		t.Fatalf("a refused call reached the helper: %q", fs.got())
	}

	e2 := newEnv(t, opts{})
	expectErr(t, e2, "admin", "POST", "/api/radio/prepare", nil, 503, "system_unavailable")
	expectErr(t, e2, "admin", "GET", "/api/radio/device-check", nil, 503, "system_unavailable")
}

// The hat's CW ID switch is part of the station's radio settings: off when
// unset, and it round trips through PUT and GET /api/station.
func TestStationHatCWID(t *testing.T) {
	t.Parallel()
	cfg := mmdvmNodeConfig()
	cfg.Station.Radio.MMDVM = &node.MMDVMConfig{RXFreqHz: 438800000, TXFreqHz: 431200000}
	e := newEnv(t, opts{nodeCfg: cfg, modem: &nodetest.DemoModem{}})
	var stn node.Station
	if c := e.do("admin", "GET", "/api/station", nil, &stn); c != 200 || stn.Radio.MMDVM == nil || stn.Radio.MMDVM.CWID {
		t.Fatalf("before: %d %+v", c, stn.Radio.MMDVM)
	}
	stn.Radio.MMDVM.CWID = true
	lv := 35
	stn.Radio.MMDVM.CWIDLevel = &lv
	if c := e.do("admin", "PUT", "/api/station", stn, nil); c != 200 {
		t.Fatalf("PUT station: %d", c)
	}
	var got node.Station
	if c := e.do("admin", "GET", "/api/station", nil, &got); c != 200 || got.Radio.MMDVM == nil || !got.Radio.MMDVM.CWID || got.Radio.MMDVM.CWIDLevel == nil || *got.Radio.MMDVM.CWIDLevel != 35 {
		t.Fatalf("after: %d %+v", c, got.Radio.MMDVM)
	}
	code, raw, _ := e.raw("GET", "/api/station", nil, e.ck["admin"], nil)
	if code != 200 || !strings.Contains(string(raw), `"cwId":true`) || !strings.Contains(string(raw), `"cwIdLevel":35`) {
		t.Errorf("raw %d %s", code, raw)
	}
}
