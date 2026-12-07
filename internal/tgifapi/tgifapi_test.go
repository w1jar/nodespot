package tgifapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const testToken = "tgif-test-token-1234"

func newTest(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := New("test")
	c.BaseURL = srv.URL + "/v1/"
	return c
}

func TestGet(t *testing.T) {
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/v1/static-talkgroups/123456701" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer "+testToken || r.Header.Get("Accept") != "application/json" {
			t.Errorf("headers %v", r.Header)
		}
		if !strings.HasPrefix(r.Header.Get("User-Agent"), "nodespot/") {
			t.Errorf("user agent %q", r.Header.Get("User-Agent"))
		}
		_, _ = w.Write([]byte(`{"ok":true,"device":123456701,"enabled":true,"limit":5,"supports_ts1":false,"supports_ts2":true,
			"memberships":[{"slot":2,"talkgroup":91},{"slot":2,"talkgroup":31665}],"request_id":"r1"}`))
	})
	s, err := c.Get(context.Background(), testToken, 123456701)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Enabled || s.Limit != 5 || s.SupportsTS1 || !s.SupportsTS2 || len(s.Memberships) != 2 || s.Memberships[1].Talkgroup != 31665 {
		t.Errorf("%+v", s)
	}
	if !s.Supports(2) || s.Supports(1) || s.Supports(0) {
		t.Errorf("Supports")
	}
}

func TestAddRemove(t *testing.T) {
	var gotMethod string
	var gotBody map[string]int
	c := newTest(t, func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("content type %q", r.Header.Get("Content-Type"))
		}
		b, _ := io.ReadAll(r.Body)
		gotBody = nil
		_ = json.Unmarshal(b, &gotBody)
		_, _ = w.Write([]byte(`{"ok":true,"device":1,"changed":true,"runtime_seen":true,"memberships":[{"slot":2,"talkgroup":31665}]}`))
	})
	ch, err := c.Add(context.Background(), testToken, 1, 2, 31665)
	if err != nil || !ch.Changed || len(ch.Memberships) != 1 {
		t.Fatalf("%+v %v", ch, err)
	}
	if gotMethod != "POST" || gotBody["slot"] != 2 || gotBody["talkgroup"] != 31665 {
		t.Errorf("%s %v", gotMethod, gotBody)
	}
	if _, err := c.Remove(context.Background(), testToken, 1, 2, 31665); err != nil || gotMethod != "DELETE" || gotBody["talkgroup"] != 31665 {
		t.Errorf("%s %v %v", gotMethod, gotBody, err)
	}
}

func TestErrors(t *testing.T) {
	for _, tc := range []struct {
		status    int
		code      string
		retry     bool
		want      string
		retryHead string
	}{
		{401, "bad_token", false, "refused the API token", ""},
		{403, "forbidden", false, "does not let this token", ""},
		{409, "device_offline", false, "offline on TGIF", ""},
		{409, "static_disabled", false, "turned off", ""},
		{422, "limit_reached", false, "limit", ""},
		{422, "reserved_talkgroup", false, "reserved", ""},
		{429, "rate_limited", true, "too many requests", "30"},
		{503, "unavailable", true, "not available", ""},
	} {
		c := newTest(t, func(w http.ResponseWriter, r *http.Request) {
			if tc.retryHead != "" {
				w.Header().Set("Retry-After", tc.retryHead)
			}
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(`{"ok":false,"error":"` + tc.code + `","request_id":"x"}`))
		})
		_, err := c.Add(context.Background(), testToken, 1, 2, 91)
		var te *Error
		if !errors.As(err, &te) {
			t.Fatalf("%d: %v", tc.status, err)
		}
		if te.HTTPStatus != tc.status || te.Retryable != tc.retry || !strings.Contains(te.Message, tc.want) {
			t.Errorf("%d %s: %+v", tc.status, tc.code, te)
		}
		if tc.retryHead != "" && te.RetryAfter != 30*time.Second {
			t.Errorf("retry-after %v", te.RetryAfter)
		}
		if strings.Contains(te.Message, testToken) {
			t.Errorf("the token is in the error: %s", te.Message)
		}
	}
}

func TestNetworkAndGarbage(t *testing.T) {
	c := New("test")
	c.BaseURL = "http://127.0.0.1:1/v1/"
	c.Timeout = time.Second
	_, err := c.Get(context.Background(), testToken, 1)
	var te *Error
	if !errors.As(err, &te) || !te.Retryable || te.HTTPStatus != 0 || strings.Contains(te.Message, testToken) {
		t.Errorf("network: %v", err)
	}
	c2 := newTest(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("<html>")) })
	if _, err := c2.Get(context.Background(), testToken, 1); err == nil {
		t.Error("garbage accepted")
	}
}

func TestChecks(t *testing.T) {
	for _, g := range []int{0, -1, MaxGroup + 1, 9, 777, 4000, 9990, 31000} {
		if CheckGroup(g) == nil {
			t.Errorf("group %d accepted", g)
		}
	}
	for _, g := range []int{1, 91, 31665, MaxGroup} {
		if err := CheckGroup(g); err != nil {
			t.Errorf("group %d: %v", g, err)
		}
	}
	if CheckSlot(0) == nil || CheckSlot(3) == nil || CheckSlot(1) != nil || CheckSlot(2) != nil {
		t.Error("slot")
	}
	if CheckToken("") == nil || CheckToken("a b") == nil || CheckToken("abc\n") == nil || CheckToken("abc123") != nil {
		t.Error("token")
	}
}
