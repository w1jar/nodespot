package api_test

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/w1jar/nodespot/internal/api"
	"github.com/w1jar/nodespot/internal/auth"
)

type fakeImageSetup struct {
	actions []string
}

// fakeLinux knows the user nodespot with the password pw.
type fakeLinux struct {
	pw     string
	logins int
}

func (f *fakeImageSetup) FirstRunAction(_ context.Context, a string) error {
	f.actions = append(f.actions, a)
	return nil
}

func (f *fakeLinux) SystemLogin(_ context.Context, u, p string) (bool, error) {
	f.logins++
	return u == "nodespot" && p == f.pw, nil
}

func (f *fakeLinux) SystemLoginAny(context.Context) (bool, error) { return f.pw != "", nil }

func (f *fakeLinux) SystemPassword(_ context.Context, u, cur, p string) (bool, error) {
	if u != "nodespot" || cur != f.pw {
		return false, nil
	}
	f.pw = p
	return true, nil
}

type setupAnswer struct {
	Needed, LinuxLogin, Nobody bool
	FirstRun                   *struct {
		State, Step, Phase string
		Percent            *int
	}
}

func put(t *testing.T, dir, name, s string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestImageFirstRun(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	h, l := &fakeImageSetup{}, &fakeLinux{pw: "raspberry1"}
	e := newEnv(t, opts{noUsers: true, firstRunDir: dir, imageSetup: h, linux: l})
	login := map[string]string{"username": "nodespot", "password": "raspberry1"}
	get := func() (a setupAnswer) {
		t.Helper()
		if c := e.do("", "GET", "/api/setup", nil, &a); c != 200 {
			t.Fatal(c)
		}
		return a
	}

	// not an image: no first run
	if a := get(); !a.Needed || !a.LinuxLogin || a.FirstRun != nil {
		t.Fatalf("%+v", a)
	}
	expectErr(t, e, "", "POST", "/api/setup/first-run", map[string]string{"action": "continue"}, 404, "not_available")

	// first run going on: progress is shown, sign-in is closed
	put(t, dir, "image.json", "{}")
	put(t, dir, "pending", "")
	if a := get(); a.FirstRun == nil || a.FirstRun.State != "running" || a.FirstRun.Step != "starting" {
		t.Fatalf("%+v", a)
	}
	put(t, dir, "state.json", `{"state":"running","step":"system","phase":"install","percent":0}`)
	if a := get(); a.FirstRun.Percent == nil || *a.FirstRun.Percent != 0 || a.FirstRun.Phase != "install" {
		t.Fatalf("%+v", a.FirstRun)
	}
	expectErr(t, e, "", "POST", "/api/login", login, 409, "first_run")
	expectErr(t, e, "", "POST", "/api/setup/first-run", map[string]string{"action": "continue"}, 409, "first_run")

	// it waits for an answer
	put(t, dir, "state.json", `{"state":"offline","step":"network"}`)
	expectErr(t, e, "", "POST", "/api/setup/first-run", map[string]string{"action": "reboot"}, 400, "bad_request")
	if c := e.do("", "POST", "/api/setup/first-run", map[string]string{"action": "continue"}, nil); c != 204 || len(h.actions) != 1 || h.actions[0] != "continue" {
		t.Fatal(c, h.actions)
	}
	if l.logins != 0 {
		t.Fatal("a password was checked during the first run")
	}

	// over: the user set in Raspberry Pi Imager signs in
	if err := os.Remove(filepath.Join(dir, "pending")); err != nil {
		t.Fatal(err)
	}
	if a := get(); !a.Needed || !a.LinuxLogin || a.FirstRun != nil {
		t.Fatalf("%+v", a)
	}
	expectErr(t, e, "", "POST", "/api/login", map[string]string{"username": "nodespot", "password": "x"}, 401, "bad_credentials")
	if c := e.do("", "POST", "/api/login", login, nil); c != 200 {
		t.Fatal(c)
	}
	expectErr(t, e, "", "POST", "/api/setup/first-run", map[string]string{"action": "continue"}, 409, "setup_done")
	if a := get(); a.Needed || !a.LinuxLogin {
		t.Fatalf("%+v", a)
	}
}

func TestSetupNobodyCanLogin(t *testing.T) {
	t.Parallel()
	for pw, want := range map[string]bool{"": true, "raspberry1": false} {
		e := newEnv(t, opts{noUsers: true, linux: &fakeLinux{pw: pw}})
		var a setupAnswer
		if c := e.do("", "GET", "/api/setup", nil, &a); c != 200 || a.Nobody != want {
			t.Fatalf("%q: %d %+v", pw, c, a)
		}
	}
}

func TestLinuxUserSession(t *testing.T) {
	t.Parallel()
	l := &fakeLinux{pw: "raspberry1"}
	e := newEnv(t, opts{noUsers: true, linux: l})
	st, raw, hdr := e.raw("POST", "/api/login", map[string]string{"username": "Nodespot", "password": "raspberry1"}, "", nil)
	if st != 200 || !strings.Contains(string(raw), `"linux":true`) {
		t.Fatalf("%d %s", st, raw)
	}
	for _, c := range (&http.Response{Header: hdr}).Cookies() {
		if c.Name == auth.CookieNameHTTP {
			e.ck["op"] = c.Value
		}
	}
	change := func(cur, pw string) map[string]string { return map[string]string{"current": cur, "new": pw} }
	expectErr(t, e, "op", "POST", "/api/password", change("nope", "raspberry2"), 403, "bad_credentials")
	expectErr(t, e, "op", "POST", "/api/password", change("raspberry1", "short"), 400, "bad_request")
	if c := e.do("op", "POST", "/api/password", change("raspberry1", "raspberry2"), nil); c != 204 || l.pw != "raspberry2" {
		t.Fatal(c, l.pw)
	}
	var u api.UserJSON
	if c := e.do("op", "GET", "/api/session", nil, &u); c != 200 || !u.Linux || u.Username != "nodespot" {
		t.Fatal(c, u)
	}
	// the gone setup routes
	for _, p := range []string{"/api/setup", "/api/setup/system-login"} {
		if c := e.do("", "POST", p, map[string]string{"code": "x"}, nil); c != 404 && c != 405 {
			t.Fatal(p, c)
		}
	}
	e.as.Limiter.Max = 3
	bad := map[string]string{"username": "nodespot", "password": "wrong"}
	for range 3 {
		expectErr(t, e, "", "POST", "/api/login", bad, 401, "bad_credentials")
	}
	n := l.logins
	expectErr(t, e, "", "POST", "/api/login", bad, 429, "rate_limited")
	if l.logins != n {
		t.Fatal("checked after the limit")
	}
}
