package api_test

import (
	"strings"
	"testing"
)

type qsoOut struct {
	ID         int64  `json:"id"`
	Call       string `json:"call"`
	TimeOn     string `json:"timeOn"`
	TimeOff    string `json:"timeOff"`
	ExportedAt string `json:"exportedAt"`
	ExistingID int64  `json:"existingId"`
}

func TestQSOFlow(t *testing.T) {
	t.Parallel()
	e := newEnv(t, opts{})
	expectErr(t, e, "", "GET", "/api/qso", nil, 401, "unauthorized")

	// Start an open QSO (no call yet), then name it and end it.
	var a qsoOut
	if c := e.do("admin", "POST", "/api/qso", map[string]any{"timeOn": "2026-12-09T14:03:21Z", "mode": "allstar", "link": "1999"}, &a); c != 201 || a.TimeOff != "" {
		t.Fatalf("start: %d %+v", c, a)
	}
	expectErr(t, e, "admin", "POST", "/api/qso/"+itoa(a.ID)+"/end", nil, 400, "bad_request") // no call
	if c := e.do("admin", "PUT", "/api/qso/"+itoa(a.ID), map[string]any{"timeOn": "2026-12-09T14:03:21Z", "mode": "allstar", "link": "1999", "call": "n0call"}, &a); c != 200 || a.Call != "N0CALL" {
		t.Fatalf("put: %d %+v", c, a)
	}
	var open struct {
		Items []qsoOut
		Total int
	}
	e.do("admin", "GET", "/api/qso?open=1", nil, &open)
	if open.Total != 1 {
		t.Fatalf("open: %+v", open)
	}
	if c := e.do("admin", "POST", "/api/qso/"+itoa(a.ID)+"/end", nil, &a); c != 200 || a.TimeOff == "" {
		t.Fatalf("end: %d %+v", c, a)
	}
	e.do("admin", "GET", "/api/qso?open=1", nil, &open)
	if open.Total != 0 {
		t.Fatal("still open")
	}

	// Duplicate: 409 with the existing id, unless forced.
	var dup qsoOut
	if c := e.do("admin", "POST", "/api/qso", map[string]any{"call": "N0CALL", "timeOn": "2026-12-09T14:03:21Z", "mode": "allstar"}, &dup); c != 409 || dup.ExistingID != a.ID {
		t.Fatalf("dup: %d %+v", c, dup)
	}
	if c := e.do("admin", "POST", "/api/qso", map[string]any{"call": "N0CALL", "timeOn": "2026-12-09T14:03:21Z", "mode": "allstar", "force": true}, nil); c != 201 {
		t.Fatalf("force: %d", c)
	}
	expectErr(t, e, "admin", "POST", "/api/qso", map[string]any{"call": "N0CALL", "timeOn": "2026-12-09T15:00:00Z", "mode": "morse"}, 400, "bad_request")

	// Export marks only with the header; mark=0 never.
	code, body, h := e.raw("GET", "/api/qso/export?format=adif&mark=0", nil, e.ck["admin"], nil)
	if code != 200 || !strings.Contains(string(body), "<CALL:6>N0CALL") || !strings.Contains(h.Get("Content-Disposition"), ".adi") || h.Get("X-QSO-Count") != "1" {
		t.Fatalf("export: %d %s %v", code, body, h)
	}
	if code, _, _ = e.raw("GET", "/api/qso/export?since=last", nil, e.ck["admin"], nil); code != 403 {
		t.Fatalf("marking without header: %d", code)
	}
	code, _, _ = e.raw("GET", "/api/qso/export?since=last&format=csv", nil, e.ck["admin"], map[string]string{"X-nodespot": "1"})
	if code != 200 {
		t.Fatal(code)
	}
	var left struct{ Total int }
	e.do("admin", "GET", "/api/qso?since=last&ended=1", nil, &left)
	if left.Total != 0 {
		t.Fatalf("pending after export: %d", left.Total)
	}

	var def map[string]any
	if c := e.do("admin", "GET", "/api/qso/defaults", nil, &def); c != 200 {
		t.Fatal(c)
	}
	if c := e.do("admin", "DELETE", "/api/qso/"+itoa(a.ID), nil, nil); c != 204 {
		t.Fatal(c)
	}
	expectErr(t, e, "admin", "GET", "/api/qso/"+itoa(a.ID), nil, 404, "not_found")
}
