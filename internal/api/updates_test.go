package api_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/w1jar/nodespot/internal/api"
	"github.com/w1jar/nodespot/internal/helper"
	"github.com/w1jar/nodespot/internal/updates"
)

type fakeHelper struct {
	st      helper.Status
	err     error
	applies int
	chans   []string
	devs    []string
	devErr  error
}

func (f *fakeHelper) UpdateDev(_ context.Context, commit string) (helper.Status, error) {
	if f.devErr != nil {
		return helper.Status{}, f.devErr
	}
	f.devs = append(f.devs, commit)
	st := f.st
	st.Job = helper.JobRunning
	return st, nil
}

func (f *fakeHelper) SetChannel(_ context.Context, ch string) (helper.Status, error) {
	if f.err != nil {
		return helper.Status{}, f.err
	}
	f.chans = append(f.chans, ch)
	f.st.Channel = ch
	return f.st, nil
}

func (f *fakeHelper) UpdateStatus(context.Context) (helper.Status, error) { return f.st, f.err }
func (f *fakeHelper) UpdateApply(context.Context) (helper.Status, error) {
	f.applies++
	if f.err != nil {
		return helper.Status{}, f.err
	}
	st := f.st
	st.Job = helper.JobRunning
	return st, nil
}

type updInfo struct {
	Available  bool    `json:"available"`
	Reason     *string `json:"reason"`
	Channel    string  `json:"channel"`
	Installed  string  `json:"installed"`
	Candidate  string  `json:"candidate"`
	Upgradable bool    `json:"upgradable"`
	Job        string  `json:"job"`
	Notes      *string `json:"notes"`
	Checked    *string `json:"checked"`
}

func TestUpdatesUnavailable(t *testing.T) {
	t.Parallel()
	// no manager at all
	e := newEnv(t, opts{})
	var in updInfo
	if c := e.do("admin", "GET", "/api/updates", nil, &in); c != 200 || in.Available || in.Reason == nil {
		t.Fatalf("%d %+v", c, in)
	}
	expectErr(t, e, "admin", "POST", "/api/updates/check", nil, 503, "updates_unavailable")
	expectErr(t, e, "admin", "POST", "/api/updates/apply", nil, 503, "updates_unavailable")

	// helper socket missing
	m := updates.New(helper.NewClient(t.TempDir()+"/none.sock"), "dev", nil)
	e = newEnv(t, opts{updates: m})
	in = updInfo{}
	if c := e.do("admin", "GET", "/api/updates", nil, &in); c != 200 || in.Available || in.Reason == nil || *in.Reason != "not installed from a package" {
		t.Fatalf("%d %+v %v", c, in, in.Reason)
	}
	expectErr(t, e, "admin", "POST", "/api/updates/apply", nil, 503, "updates_unavailable")
}

func TestUpdatesBusyAndHelperError(t *testing.T) {
	t.Parallel()
	fh := &fakeHelper{st: helper.Status{Installed: "0.2.0"}, err: helper.ErrBusy}
	e := newEnv(t, opts{updates: updates.New(fh, "0.2.0", func(context.Context, string, bool) (updates.Notes, error) {
		return updates.Notes{}, errors.New("boom")
	})})
	expectErr(t, e, "admin", "POST", "/api/updates/apply", nil, 409, "update_running")
	// a failing latest.json fetch is not a helper error
	expectErr(t, e, "admin", "POST", "/api/updates/check", nil, 502, "check_failed")
	fh.err = context.DeadlineExceeded
	expectErr(t, e, "admin", "POST", "/api/updates/apply", nil, 502, "helper_error")
}

func TestUpdatesChannel(t *testing.T) {
	t.Parallel()
	fh := &fakeHelper{st: helper.Status{Installed: "1.0.0", Channel: "stable", Job: "idle"}}
	var asked []string
	e := newEnv(t, opts{updates: updates.New(fh, "1.0.0", func(_ context.Context, ch string, _ bool) (updates.Notes, error) {
		asked = append(asked, ch)
		if ch == "beta" {
			return updates.Notes{Version: "2.0.0~beta.1"}, nil
		}
		return updates.Notes{Version: "1.0.1"}, nil
	})})
	var in updInfo
	if c := e.do("admin", "GET", "/api/updates", nil, &in); c != 200 || in.Channel != "stable" {
		t.Fatalf("%d %+v", c, in)
	}
	for _, bad := range []any{map[string]string{"channel": "Beta"}, map[string]string{"channel": ""}, map[string]string{"channel": "alpha"}, map[string]string{}} {
		expectErr(t, e, "admin", "PUT", "/api/updates/channel", bad, 400, "bad_request")
	}
	if len(fh.chans) != 0 {
		t.Fatalf("helper reached for invalid channel: %v", fh.chans)
	}
	in = updInfo{}
	if c := e.do("admin", "PUT", "/api/updates/channel", map[string]string{"channel": "beta"}, &in); c != 200 || in.Channel != "beta" || in.Candidate != "2.0.0~beta.1" || !in.Upgradable {
		t.Fatalf("%d %+v", c, in)
	}
	if len(fh.chans) != 1 || fh.chans[0] != "beta" || len(asked) != 1 || asked[0] != "beta" {
		t.Fatalf("%v %v", fh.chans, asked)
	}
	fh.err = helper.ErrBusy
	expectErr(t, e, "admin", "PUT", "/api/updates/channel", map[string]string{"channel": "stable"}, 409, "update_running")
	// no manager
	e = newEnv(t, opts{})
	expectErr(t, e, "admin", "PUT", "/api/updates/channel", map[string]string{"channel": "beta"}, 503, "updates_unavailable")
}

func TestUpdatesDevBuilds(t *testing.T) {
	t.Parallel()
	const full = "a6c6ce2f00112233445566778899aabbccddeeff"
	fh := &fakeHelper{st: helper.Status{Installed: "1.0.8", Job: "idle"}}
	m := updates.New(fh, "1.0.8", nil)
	var fetched []string
	m.DevFetch = func(_ context.Context, prefix string) (updates.DevBuild, error) {
		fetched = append(fetched, prefix)
		switch {
		case prefix == "bad0000":
			return updates.DevBuild{}, errors.New("offline")
		case prefix == "dead000":
			return updates.DevBuild{}, helper.ErrDevAmbiguous
		case strings.HasPrefix(full, prefix):
			v := "1.0.9~dev.37.ga6c6ce2"
			if prefix == "a6c6ce3" {
				v = "1.0.7~dev.1.ga6c6ce3"
			}
			return updates.DevBuild{Commit: full, Branch: "try/x", Subject: "Subject", Date: "2026-12-01T18:04:05Z", Version: v, Archs: []string{"arm64"}}, nil
		}
		return updates.DevBuild{}, helper.ErrDevNotFound
	}
	e := newEnv(t, opts{updates: m})
	for _, c := range []string{"", "a6c6ce", "xyz1234", "a6c6ce2;ls", strings.Repeat("a", 41)} {
		expectErr(t, e, "admin", "GET", "/api/updates/dev?commit="+c, nil, 400, "bad_request")
		expectErr(t, e, "admin", "POST", "/api/updates/dev", map[string]string{"commit": c}, 400, "bad_request")
	}
	if len(fetched) != 0 || len(fh.devs) != 0 {
		t.Fatal("invalid commit reached the lookup or the helper")
	}

	var got struct {
		Build     updates.DevBuild `json:"build"`
		Installed string           `json:"installed"`
		Newer     bool             `json:"newer"`
	}
	// uppercase is accepted and lowercased
	if c := e.do("admin", "GET", "/api/updates/dev?commit=A6C6CE2", nil, &got); c != 200 || got.Build.Commit != full || got.Build.Branch != "try/x" ||
		got.Installed != "1.0.8" || !got.Newer || fetched[0] != "a6c6ce2" {
		t.Fatalf("%d %+v %v", c, got, fetched)
	}
	if c := e.do("admin", "GET", "/api/updates/dev?commit=a6c6ce3", nil, &got); c != 404 {
		// a6c6ce3 is not a prefix of full: not found
		t.Fatalf("%d", c)
	}
	expectErr(t, e, "admin", "GET", "/api/updates/dev?commit=1234567", nil, 404, "dev_not_found")
	expectErr(t, e, "admin", "GET", "/api/updates/dev?commit=dead000", nil, 409, "dev_ambiguous")
	expectErr(t, e, "admin", "GET", "/api/updates/dev?commit=bad0000", nil, 502, "check_failed")

	var in updInfo
	if c := e.do("admin", "POST", "/api/updates/dev", map[string]string{"commit": "A6C6CE2"}, &in); c != 202 || in.Job != "running" || len(fh.devs) != 1 || fh.devs[0] != "a6c6ce2" {
		t.Fatalf("%d %+v %v", c, in, fh.devs)
	}
	fh.devErr = helper.ErrBusy
	expectErr(t, e, "admin", "POST", "/api/updates/dev", map[string]string{"commit": "a6c6ce2"}, 409, "update_running")
	fh.devErr = helper.ErrDevNotNewer
	expectErr(t, e, "admin", "POST", "/api/updates/dev", map[string]string{"commit": "a6c6ce2"}, 409, "dev_not_newer")
	fh.devErr = helper.ErrDevNotFound
	expectErr(t, e, "admin", "POST", "/api/updates/dev", map[string]string{"commit": "a6c6ce2"}, 404, "dev_not_found")
	fh.devErr = helper.ErrDevAmbiguous
	expectErr(t, e, "admin", "POST", "/api/updates/dev", map[string]string{"commit": "a6c6ce2"}, 409, "dev_ambiguous")
	fh.devErr = errors.New("the dev build index signature is not valid")
	expectErr(t, e, "admin", "POST", "/api/updates/dev", map[string]string{"commit": "a6c6ce2"}, 502, "helper_error")

	// without a manager
	e2 := newEnv(t, opts{})
	expectErr(t, e2, "admin", "GET", "/api/updates/dev?commit=a6c6ce2", nil, 503, "updates_unavailable")
	expectErr(t, e2, "admin", "POST", "/api/updates/dev", map[string]string{"commit": "a6c6ce2"}, 503, "updates_unavailable")
}

func TestUpdatesLater(t *testing.T) {
	t.Parallel()
	var ver atomic.Value
	ver.Store("0.3.0")
	fh := &fakeHelper{st: helper.Status{Installed: "0.2.0", Job: "idle"}}
	e := newEnv(t, opts{updates: updates.New(fh, "0.2.0", func(context.Context, string, bool) (updates.Notes, error) {
		return updates.Notes{Version: ver.Load().(string)}, nil
	})})
	later := func(v string) map[string]string { return map[string]string{"version": v} }
	for _, bad := range []any{map[string]string{}, later(""), later(strings.Repeat("1", 101))} {
		expectErr(t, e, "admin", "POST", "/api/updates/later", bad, 400, "bad_request")
	}
	// nothing pending before a check
	expectErr(t, e, "admin", "POST", "/api/updates/later", later("0.3.0"), 409, "not_pending")
	if c := e.do("admin", "POST", "/api/updates/check", nil, nil); c != 200 {
		t.Fatalf("%d", c)
	}
	expectErr(t, e, "admin", "POST", "/api/updates/later", later("0.2.9"), 409, "not_pending")
	var b api.UpdatesBadge
	if c := e.do("admin", "POST", "/api/updates/later", later("0.3.0"), &b); c != 200 || !b.Later || !b.Nodespot || b.NodespotVersion != "0.3.0" {
		t.Fatalf("%d %+v", c, b)
	}
	// a newer version shows again
	ver.Store("0.4.0")
	if c := e.do("admin", "POST", "/api/updates/check", nil, nil); c != 200 {
		t.Fatalf("%d", c)
	}
	s := e.stream("admin")
	ev := s.wait(func(ev sseEvent) bool { return ev.name == "updates" })
	if !strings.Contains(ev.data, `"nodespotVersion":"0.4.0"`) || !strings.Contains(ev.data, `"later":false`) {
		t.Fatal(ev.data)
	}
	// no manager
	e = newEnv(t, opts{})
	expectErr(t, e, "admin", "POST", "/api/updates/later", later("0.3.0"), 503, "updates_unavailable")
}

func TestSSEOpenChecksForUpdates(t *testing.T) {
	t.Parallel()
	var hits atomic.Int32
	fh := &fakeHelper{st: helper.Status{Installed: "0.2.0", Job: "idle"}}
	e := newEnv(t, opts{updates: updates.New(fh, "0.2.0", func(context.Context, string, bool) (updates.Notes, error) {
		hits.Add(1)
		return updates.Notes{Version: "0.3.0"}, nil
	})})
	pending := func(ev sseEvent) bool { return ev.name == "updates" && strings.Contains(ev.data, `"nodespot":true`) }
	e.stream("admin").wait(pending)
	// a second page gets the cached answer without another fetch
	e.stream("admin").wait(pending)
	if n := hits.Load(); n != 1 {
		t.Fatalf("fetches: %d", n)
	}
}
