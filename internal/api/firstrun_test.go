package api_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

type fakeImageSetup struct {
	actions []string
	logins  int
}

func (f *fakeImageSetup) FirstRunAction(_ context.Context, a string) error {
	f.actions = append(f.actions, a)
	return nil
}

func (f *fakeImageSetup) SystemLogin(_ context.Context, u, p string) (bool, error) {
	f.logins++
	return u == "nodespot" && p == "raspberry1", nil
}

type setupAnswer struct {
	Needed, SystemLogin bool
	FirstRun            *struct {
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

func TestImageFirstRunAndSystemLogin(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	h := &fakeImageSetup{}
	e := newEnv(t, opts{noUsers: true, firstRunDir: dir, imageSetup: h})
	login := map[string]string{"username": "nodespot", "password": "raspberry1"}
	get := func() (a setupAnswer) {
		t.Helper()
		if c := e.do("", "GET", "/api/setup", nil, &a); c != 200 {
			t.Fatal(c)
		}
		return a
	}

	// not an image: as before, and no password check
	if a := get(); !a.Needed || a.SystemLogin || a.FirstRun != nil {
		t.Fatalf("%+v", a)
	}
	expectErr(t, e, "", "POST", "/api/setup/system-login", login, 404, "not_available")
	expectErr(t, e, "", "POST", "/api/setup/first-run", map[string]string{"action": "continue"}, 404, "not_available")

	// first run going on: progress is shown, setup is closed
	put(t, dir, "image.json", "{}")
	put(t, dir, "pending", "")
	if a := get(); a.FirstRun == nil || a.FirstRun.State != "running" || a.FirstRun.Step != "starting" {
		t.Fatalf("%+v", a)
	}
	put(t, dir, "state.json", `{"state":"running","step":"system","phase":"install","percent":0}`)
	if a := get(); a.FirstRun.Percent == nil || *a.FirstRun.Percent != 0 || a.FirstRun.Phase != "install" {
		t.Fatalf("%+v", a.FirstRun)
	}
	code, err := e.as.EnsureSetupCode()
	if err != nil {
		t.Fatal(err)
	}
	account := map[string]string{"code": code, "username": "nodespot", "password": "raspberry1"}
	expectErr(t, e, "", "POST", "/api/setup", account, 409, "first_run")
	expectErr(t, e, "", "POST", "/api/setup/system-login", login, 409, "first_run")
	expectErr(t, e, "", "POST", "/api/setup/first-run", map[string]string{"action": "continue"}, 409, "first_run")

	// it waits for an answer
	put(t, dir, "state.json", `{"state":"offline","step":"network"}`)
	expectErr(t, e, "", "POST", "/api/setup/first-run", map[string]string{"action": "reboot"}, 400, "bad_request")
	if c := e.do("", "POST", "/api/setup/first-run", map[string]string{"action": "continue"}, nil); c != 204 || len(h.actions) != 1 || h.actions[0] != "continue" {
		t.Fatal(c, h.actions)
	}
	if h.logins != 0 {
		t.Fatal("a password was checked during the first run")
	}

	// over: the Imager login gives the setup code
	if err := os.Remove(filepath.Join(dir, "pending")); err != nil {
		t.Fatal(err)
	}
	if a := get(); !a.SystemLogin || a.FirstRun != nil {
		t.Fatalf("%+v", a)
	}
	expectErr(t, e, "", "POST", "/api/setup/system-login", map[string]string{"username": "nodespot", "password": "x"}, 403, "bad_credentials")
	var got struct{ Code string }
	if c := e.do("", "POST", "/api/setup/system-login", login, &got); c != 200 || got.Code != code {
		t.Fatal(c, got)
	}
	if c := e.do("", "POST", "/api/setup", account, nil); c != 204 {
		t.Fatal(c)
	}

	// with an account the Linux password opens nothing any more
	n := h.logins
	expectErr(t, e, "", "POST", "/api/setup/system-login", login, 409, "setup_done")
	expectErr(t, e, "", "POST", "/api/setup/first-run", map[string]string{"action": "continue"}, 409, "setup_done")
	if a := get(); a.SystemLogin || h.logins != n {
		t.Fatalf("%+v, %d logins", a, h.logins-n)
	}
}

func TestSystemLoginRateLimit(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	put(t, dir, "image.json", "{}")
	h := &fakeImageSetup{}
	e := newEnv(t, opts{noUsers: true, firstRunDir: dir, imageSetup: h})
	e.as.Limiter.Max = 3
	bad := map[string]string{"username": "nodespot", "password": "wrong"}
	for range 3 {
		expectErr(t, e, "", "POST", "/api/setup/system-login", bad, 403, "bad_credentials")
	}
	expectErr(t, e, "", "POST", "/api/setup/system-login", bad, 429, "rate_limited")
	if h.logins != 3 {
		t.Fatal(h.logins)
	}
}
