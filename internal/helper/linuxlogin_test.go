package helper

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func linuxRunner() *fakeRunner {
	list := func(rule string) string {
		return "Matching Defaults entries for u on pi:\n    env_reset, secure_path=/usr/bin\n\nUser u may run the following commands on pi:\n    " + rule + "\n"
	}
	return &fakeRunner{rules: map[string]resp{
		"id -u -- nodespot": {out: "1000\n"}, "id -nG -- nodespot": {out: "nodespot adm sudo gpio\n"},
		"id -u -- guest": {out: "1001\n"}, "id -nG -- guest": {out: "guest users\n"},
		"sudo -n -l -U guest": {out: "User guest is not allowed to run sudo on pi.\n"},
		"id -u -- direct":     {out: "1002\n"}, "id -nG -- direct": {out: "direct\n"},
		"sudo -n -l -U direct": {out: list("(ALL : ALL) NOPASSWD: ALL")},
		"id -u -- limited":     {out: "1003\n"}, "id -nG -- limited": {out: "limited\n"},
		"sudo -n -l -U limited": {out: list("(ALL) NOPASSWD: /usr/bin/apt")},
		"id -u -- other":        {out: "1004\n"}, "id -nG -- other": {out: "other\n"},
		"sudo -n -l -U other": {out: list("(www-data) ALL")},
		"id -u -- root":       {out: "0\n"}, "id -nG -- root": {out: "root sudo\n"},
		"id -u -- daemon": {out: "1\n"}, "id -nG -- daemon": {out: "sudo\n"},
		"id -u -- nobody2": {out: "id: 'nobody2': no such user\n", code: 1},
	}}
}

func TestSystemLogin(t *testing.T) {
	const pw = "right password"
	set := ""
	o := &Ops{Run: linuxRunner(), Linux: LinuxLogin{FailDelay: time.Nanosecond,
		Check: func(_ context.Context, u, p string) (bool, error) { return p == pw, nil },
		Set:   func(_ context.Context, u, p string) (bool, error) { set = u + ":" + p; return true, nil }}}
	for _, c := range []struct {
		user, pw string
		ok       bool
	}{
		{"nodespot", pw, true},
		{"direct", pw, true}, // named in sudoers.d
		{"nodespot", "wrong", false},
		{"nodespot", "", false},
		{"nodespot", pw + "\nx", false},
		{"guest", pw, false},
		{"limited", pw, false},
		{"other", pw, false},
		{"root", pw, false},
		{"daemon", pw, false},
		{"nobody2", pw, false},
		{"-u", pw, false},
		{"a b", pw, false},
	} {
		ok, err := o.SystemLogin(t.Context(), c.user, c.pw)
		if err != nil || ok != c.ok {
			t.Errorf("%q/%q: %v %v", c.user, c.pw, ok, err)
		}
		set = ""
		ok, err = o.SystemPassword(t.Context(), c.user, c.pw, "new:password")
		if err != nil || ok != c.ok || (set != "") != c.ok {
			t.Errorf("change %q/%q: %v %v %q", c.user, c.pw, ok, err, set)
		}
	}
	set = ""
	for _, p := range []string{"", "x\nroot:x", "x\rroot:x", "x\x00"} {
		if ok, err := o.SystemPassword(t.Context(), "nodespot", pw, p); ok || err != nil || set != "" {
			t.Errorf("new password %q: %v %v %q", p, ok, err, set)
		}
	}
}

func TestLoginUsers(t *testing.T) {
	f := filepath.Join(t.TempDir(), "shadow")
	if err := os.WriteFile(f, []byte("root:$y$x:1::::::\ndaemon:*:1::::::\nnodespot:$y$x:1::::::\nguest:$y$x:1::::::\ndirect:!$y$x:1::::::\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := LoginUsers(t.Context(), linuxRunner(), f)
	if err != nil || !slices.Equal(got, []string{"nodespot"}) {
		t.Fatal(got, err)
	}
	if _, err := LoginUsers(t.Context(), linuxRunner(), f+"x"); err == nil {
		t.Fatal("no shadow file, no error")
	}
}

func TestSudoAll(t *testing.T) {
	for line, want := range map[string]bool{
		"(ALL : ALL) ALL": true, "(ALL) NOPASSWD: ALL": true, "(root) ALL": true, "(ALL : ALL) NOPASSWD: SETENV: ALL": true,
		"(ALL, !root) ALL": false, "(ALL) /usr/bin/apt": false, "(www-data) ALL": false, "(rootless) ALL": false,
	} {
		if got := sudoAllRe.MatchString("User op may run the following commands on node:\n    " + line + "\n"); got != want {
			t.Errorf("%q: %v", line, got)
		}
	}
}
