package api_test

import (
	"strings"
	"testing"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/node"
)

// A made-up QSO One hotspot key.
const qsoFakeKey = "QB1-XXXX-XXXX"

// The QSO One hotspot key is write-only: no API answer and no audit entry holds it, the mode list only says that
// it is set, a save with no key keeps it, and an explicit clear removes it.
func TestBeaconKeyIsWriteOnly(t *testing.T) {
	t.Parallel()
	e := newEnv(t, opts{})
	put := mode.Settings{Values: map[string]string{"dmr_id": "3100001", "callsign": "K1ABC", "address": "beacon.example.net", "password": qsoFakeKey}}
	if c := e.do("admin", "PUT", "/api/modes/"+mode.Beacon, put, nil); c != 200 {
		t.Fatalf("save %d", c)
	}
	check := func(when string) {
		for _, p := range []string{"/api/modes", "/api/node", "/api/station", "/api/diagnostics", "/api/audit?limit=50"} {
			code, raw, _ := e.raw("GET", p, nil, e.ck["admin"], nil)
			if code == 404 {
				continue
			}
			if strings.Contains(string(raw), qsoFakeKey) || strings.Contains(string(raw), "XXXX-XXXX") {
				t.Errorf("%s: GET %s returns the hotspot key", when, p)
			}
		}
	}
	check("after set")
	var l []node.ModeInfo
	e.do("admin", "GET", "/api/modes", nil, &l)
	m := modeByName(l, mode.Beacon)
	if m == nil || !m.SecretsSet["password"] || m.Settings.Values["password"] != "" || m.Settings.Values["address"] != "beacon.example.net" {
		t.Fatalf("QSO One mode info: %+v", m)
	}
	// The audit says the key was part of the save, never what it was.
	aud, _ := e.st.ListAudit(50)
	found := false
	for _, a := range aud {
		if strings.Contains(a.Detail, qsoFakeKey) || strings.Contains(a.Detail, "XXXX") {
			t.Errorf("the audit holds the key: %+v", a)
		}
		if a.Action == "mode.save" && strings.Contains(a.Detail, "password") {
			found = true
		}
	}
	if !found {
		t.Errorf("no mode.save audit entry naming the changed key: %+v", aud)
	}
	// An empty key keeps the saved one.
	put.Values["password"] = ""
	if c := e.do("admin", "PUT", "/api/modes/"+mode.Beacon, put, nil); c != 200 {
		t.Fatalf("save without key %d", c)
	}
	e.do("admin", "GET", "/api/modes", nil, &l)
	if m = modeByName(l, mode.Beacon); m == nil || !m.SecretsSet["password"] {
		t.Fatalf("the key is gone after a save without it: %+v", m)
	}
	// An explicit clear removes it.
	var l2 []node.ModeInfo // a fresh value: decoding into l would keep its old map entries
	if c := e.do("admin", "PUT", "/api/modes/"+mode.Beacon, mode.Settings{Clear: []string{"password"}}, &l2); c != 200 {
		t.Fatalf("clear %d", c)
	}
	if m = modeByName(l2, mode.Beacon); m == nil || m.SecretsSet["password"] {
		t.Fatalf("the key is still set after a clear: %+v", m)
	}
	check("after clear")
}
