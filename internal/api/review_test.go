package api_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/native/node/nodetest"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// reviewEnv is an API with a hat whose recorder is on and two recorded calls.
func reviewEnv(t *testing.T) *env {
	t.Helper()
	cfg := mmdvmNodeConfig()
	on := true
	cfg.Station.Radio.MMDVM = &node.MMDVMConfig{RXFreqHz: 441000000, RecordCalls: &on}
	r := &hatRF{}
	e := newEnv(t, opts{nodeCfg: cfg, modem: &nodetest.DemoModem{}, rf: r, ambe: loudAMBE{}, state: t.TempDir()})
	for call := uint64(1); call <= 2; call++ {
		for i := range 150 {
			r.sendNet(rf.NetTapEvent{Slot: 2, Call: call, SrcID: 1230000 + uint32(call), TG: 4242424, RadioID: 999, Frame: [7]byte{byte(i >> 8), byte(i)}})
			if i%40 == 39 {
				time.Sleep(60 * time.Millisecond)
			}
		}
		r.sendNet(rf.NetTapEvent{Slot: 2, Call: call, SrcID: 1230000 + uint32(call), End: true})
	}
	var l struct{ Calls []struct{ ID string } }
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		l.Calls = nil
		e.do("admin", "GET", "/api/radio/hat/review", nil, &l)
		if len(l.Calls) == 2 {
			return e
		}
	}
	t.Fatalf("recordings: %+v", l)
	return nil
}

func TestReviewRoutes(t *testing.T) {
	e := reviewEnv(t)
	// The calls name their callers (IDs 1230001 and 1230002) and the talkgroup; the station key stays in the header.
	hasCallers := func(what string, b []byte, csv bool) {
		t.Helper()
		b = bytes.Join(bytes.Fields(b), nil) // the export is indented
		want := []string{`"caller":"1230001"`, `"caller":"1230002"`, `"callerId":1230001`, `"tg":4242424`}
		if csv {
			want = []string{",1230001,1230001,4242424,", ",1230002,1230002,4242424,"}
		}
		for _, w := range want {
			if !strings.Contains(string(b), w) {
				t.Errorf("%s lacks %s: %.200s", what, w, b)
			}
		}
		if strings.Contains(string(b), "stationKey") {
			t.Errorf("%s shows the station key", what)
		}
	}
	code, b, _ := e.raw("GET", "/api/radio/hat/review", nil, e.ck["admin"], nil)
	if code != 200 {
		t.Fatalf("list %d %s", code, b)
	}
	hasCallers("list", b, false)
	var l node.ReviewList
	if err := json.Unmarshal(b, &l); err != nil || len(l.Calls) != 2 || !l.Recorder.On || l.Defaults.TargetDb != -38 {
		t.Fatalf("list %+v %v", l, err)
	}
	id := l.Calls[0].ID

	p := node.DefaultLevelParams()
	p.TargetDb = -30
	code, b, _ = e.raw("POST", "/api/radio/hat/review/replay", map[string]any{"params": p}, e.ck["admin"], nil)
	if code != 200 {
		t.Fatalf("replay %d %s", code, b)
	}
	hasCallers("replay", b, false)
	var rl node.ReviewList
	_ = json.Unmarshal(b, &rl)
	if rl.Params.TargetDb != -30 || len(rl.Calls) != 2 || rl.Calls[0].Replay == nil {
		t.Errorf("replay %+v", rl.Params)
	}

	code, b, h := e.raw("POST", "/api/radio/hat/review/"+id+"/wav", map[string]any{}, e.ck["admin"], nil)
	if code != 200 || h.Get("Content-Type") != "audio/wav" || len(b) < 44 || string(b[:4]) != "RIFF" {
		t.Errorf("wav %d %q %d bytes", code, h.Get("Content-Type"), len(b))
	}

	var rated struct{ ID, CallID, Verdict, Note string }
	if c := e.do("admin", "POST", "/api/radio/hat/review/"+id+"/rate", map[string]any{"verdict": "quiet", "note": "a bit low", "params": p}, &rated); c != 200 || rated.Verdict != "quiet" || rated.CallID != id {
		t.Errorf("rate %d %+v", c, rated)
	}
	expectErr(t, e, "admin", "POST", "/api/radio/hat/review/"+id+"/rate", map[string]any{"verdict": "great"}, 400, "bad_request")

	for _, f := range []struct{ format, ctype string }{{"json", "application/json"}, {"csv", "text/csv"}} {
		code, b, h = e.raw("POST", "/api/radio/hat/review/export?format="+f.format, map[string]any{"params": p}, e.ck["admin"], nil)
		if code != 200 || !strings.HasPrefix(h.Get("Content-Type"), f.ctype) || !strings.Contains(h.Get("Content-Disposition"), "attachment") {
			t.Errorf("%s export %d %q %q", f.format, code, h.Get("Content-Type"), h.Get("Content-Disposition"))
		}
		hasCallers(f.format+" export", b, f.format == "csv")
		if strings.Contains(string(b), "ambe") && f.format == "json" {
			t.Errorf("export has audio data")
		}
	}

	// Ids that are not recordings never reach the node.
	for _, bad := range []string{"..%2F..%2Fetc%2Fpasswd", "x", "20200101T000000-ZZZZ"} {
		for _, path := range []string{"/wav", "/play", "/rate"} {
			if c, _, _ := e.raw("POST", "/api/radio/hat/review/"+bad+path, map[string]any{"verdict": "good"}, e.ck["admin"], nil); c != 400 && c != 404 {
				t.Errorf("%s%s: %d", bad, path, c)
			}
		}
		if c, _, _ := e.raw("DELETE", "/api/radio/hat/review/"+bad, nil, e.ck["admin"], nil); c != 400 && c != 404 {
			t.Errorf("delete %s: %d", bad, c)
		}
	}
	// The hat of this test cannot play on a radio.
	if c, _, _ := e.raw("POST", "/api/radio/hat/review/"+id+"/play", map[string]any{}, e.ck["admin"], nil); c < 400 {
		t.Errorf("play %d", c)
	}

	if c := e.do("admin", "DELETE", "/api/radio/hat/review/"+id, nil, nil); c != 200 && c != 204 {
		t.Errorf("delete %d", c)
	}
	if c := e.do("admin", "DELETE", "/api/radio/hat/review", nil, nil); c != 200 && c != 204 {
		t.Errorf("delete all %d", c)
	}
	var after node.ReviewList
	e.do("admin", "GET", "/api/radio/hat/review", nil, &after)
	if len(after.Calls) != 0 {
		t.Errorf("%d calls after delete all", len(after.Calls))
	}
}

func TestReviewNeedsLoginAndHat(t *testing.T) {
	e := reviewEnv(t)
	for _, c := range []struct{ method, path string }{{"GET", "/api/radio/hat/review"}, {"DELETE", "/api/radio/hat/review"}, {"POST", "/api/radio/hat/review/replay"}} {
		if code, _, _ := e.raw(c.method, c.path, nil, "", nil); code != 401 {
			t.Errorf("%s %s without a session: %d", c.method, c.path, code)
		}
	}
	// A node with no hat has nothing to review.
	n := newEnv(t, opts{})
	if code, _, _ := n.raw("GET", "/api/radio/hat/review", nil, n.ck["admin"], nil); code < 400 {
		t.Errorf("no hat: %d", code)
	}
}
