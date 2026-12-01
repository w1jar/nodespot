package helper

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	devCommitA = "a6c6ce2f00112233445566778899aabbccddeeff"
	devCommitB = "a6c6ce2999999999999999999999999999999999"
	devVerA    = "1.0.9~dev.37.ga6c6ce2"
)

type devFix struct {
	o     *Ops
	f     *fakeRunner
	r     map[string]resp
	deb   []byte
	gets  []string
	index string
	dir   string
}

func newDevFix(t *testing.T) *devFix {
	t.Helper()
	d := &devFix{deb: []byte("not really a deb"), dir: filepath.Join(t.TempDir(), "cache")}
	sum := sha256.Sum256(d.deb)
	d.index = fmt.Sprintf(`{"builds":[
	{"commit":%q,"version":%q,"debs":{"arm64":{"url":"https://example.org/dl/a.deb","size":%d,"sha256":%q}}},
	{"commit":%q,"version":"1.0.9~dev.38.g%s","debs":{"arm64":{"url":"https://example.org/dl/b.deb","size":%d,"sha256":%q}}}
	]}`, devCommitA, devVerA, len(d.deb), hex.EncodeToString(sum[:]), devCommitB, devCommitB[:7], len(d.deb), hex.EncodeToString(sum[:]))
	conf := filepath.Join(t.TempDir(), "nodespot.conf")
	if err := os.WriteFile(conf, []byte("[updates]\nurl = https://example.org/apt/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	d.r = upgradableRules()
	d.r["dpkg-query -W -f=${Version} nodespot"] = resp{out: "1.0.8"}
	d.r["dpkg --print-architecture"] = resp{out: "arm64\n"}
	d.r["gpgv --keyring /k.gpg"] = resp{}
	d.r["dpkg --compare-versions"] = resp{}
	d.r["dpkg-deb -f"] = resp{out: "Package: nodespot\nVersion: " + devVerA + "\n"}
	d.r["systemd-run"] = resp{}
	d.f = &fakeRunner{rules: d.r}
	d.o = &Ops{Run: d.f, NodespotConf: conf, DevKeyring: "/k.gpg", DevCacheDir: d.dir}
	d.o.DevGet = func(_ context.Context, url string, max int64) ([]byte, error) {
		d.gets = append(d.gets, url)
		switch {
		case strings.Contains(url, "/dev/index.json.sig"):
			return []byte("sig"), nil
		case strings.Contains(url, "/dev/index.json"):
			return []byte(d.index), nil
		case strings.HasSuffix(url, "/a.deb"):
			return d.deb, nil
		}
		return nil, errors.New("unexpected url " + url)
	}
	return d
}

func TestUpdateDevInstalls(t *testing.T) {
	d := newDevFix(t)
	st, err := d.o.UpdateDev(context.Background(), "a6c6ce2f")
	if err != nil || st.Job != JobRunning {
		t.Fatalf("%+v %v", st, err)
	}
	if len(d.gets) != 3 || !strings.HasPrefix(d.gets[0], "https://example.org/apt/dev/index.json?t=") || !strings.HasPrefix(d.gets[1], "https://example.org/apt/dev/index.json.sig?t=") || d.gets[2] != "https://example.org/dl/a.deb" {
		t.Fatalf("gets: %v", d.gets)
	}
	deb := filepath.Join(d.dir, "nodespot-dev.deb")
	if b, err := os.ReadFile(deb); err != nil || string(b) != string(d.deb) {
		t.Fatalf("deb not stored: %v", err)
	}
	if fi, _ := os.Stat(d.dir); fi.Mode().Perm() != 0o700 {
		t.Fatalf("cache dir mode %v", fi.Mode())
	}
	want := "systemd-run --no-block --unit=nodespot-upgrade --collect --property=Type=oneshot --setenv=DEBIAN_FRONTEND=noninteractive --setenv=APT_LISTCHANGES_FRONTEND=none /bin/sh -c " +
		devInstallScript + " sh " + deb
	if d.f.called(want) != 1 || d.f.called("gpgv --keyring /k.gpg "+filepath.Join(d.dir, "index.json.sig")) != 1 {
		t.Fatalf("calls: %v", d.f.calls)
	}
	if d.f.called("dpkg --compare-versions "+devVerA+" gt 1.0.8") != 1 {
		t.Fatalf("calls: %v", d.f.calls)
	}
	argv := devInstallArgv("/x y/z.deb")
	if argv[len(argv)-1] != "/x y/z.deb" || strings.Contains(devInstallScript, "/x") || argv[len(argv)-3] != devInstallScript {
		t.Fatalf("argv: %q", argv)
	}
}

func TestUpdateDevRefusals(t *testing.T) {
	ctx := context.Background()
	t.Run("bad commit", func(t *testing.T) {
		d := newDevFix(t)
		for _, c := range []string{"", "a6c6ce", "A6C6CE2", "a6c6ce2;rm", strings.Repeat("a", 41)} {
			if _, err := d.o.UpdateDev(ctx, c); err == nil {
				t.Errorf("%q accepted", c)
			}
		}
		if len(d.gets) != 0 {
			t.Fatal("fetched for a bad commit")
		}
	})
	t.Run("signature", func(t *testing.T) {
		d := newDevFix(t)
		d.r["gpgv"] = resp{code: 2, out: "BAD signature"}
		d.r["gpgv --keyring /k.gpg"] = resp{code: 2}
		_, err := d.o.UpdateDev(ctx, "a6c6ce2f")
		if err == nil || err.Error() != "the dev build index signature is not valid" {
			t.Fatalf("%v", err)
		}
		if d.f.called("systemd-run") != 0 || len(d.gets) != 2 {
			t.Fatalf("%v %v", d.f.calls, d.gets)
		}
	})
	t.Run("not found", func(t *testing.T) {
		d := newDevFix(t)
		_, err := d.o.UpdateDev(ctx, "1234567")
		if !errors.Is(err, ErrDevNotFound) || err.Error() != "dev build 1234567 isn't published (it may have been removed)" {
			t.Fatalf("%v", err)
		}
	})
	t.Run("ambiguous", func(t *testing.T) {
		d := newDevFix(t)
		_, err := d.o.UpdateDev(ctx, "a6c6ce2")
		if !errors.Is(err, ErrDevAmbiguous) || err.Error() != "a6c6ce2 matches more than one dev build; type more characters" {
			t.Fatalf("%v", err)
		}
	})
	t.Run("architecture", func(t *testing.T) {
		d := newDevFix(t)
		d.r["dpkg --print-architecture"] = resp{out: "armhf\n"}
		_, err := d.o.UpdateDev(ctx, "a6c6ce2f")
		if err == nil || err.Error() != "no dev build for this architecture (armhf)" {
			t.Fatalf("%v", err)
		}
	})
	t.Run("bad version", func(t *testing.T) {
		d := newDevFix(t)
		d.index = strings.Replace(d.index, devVerA, "1.0.9", 1)
		if _, err := d.o.UpdateDev(ctx, "a6c6ce2f"); err == nil || d.f.called("systemd-run") != 0 {
			t.Fatalf("%v", err)
		}
	})
	t.Run("not newer", func(t *testing.T) {
		d := newDevFix(t)
		d.r["dpkg --compare-versions"] = resp{code: 1}
		_, err := d.o.UpdateDev(ctx, "a6c6ce2f")
		if !errors.Is(err, ErrDevNotNewer) || err.Error() != "dev build "+devVerA+" is not newer than the installed version 1.0.8" {
			t.Fatalf("%v", err)
		}
		if len(d.gets) != 2 {
			t.Fatalf("deb downloaded: %v", d.gets)
		}
	})
	t.Run("checksum", func(t *testing.T) {
		d := newDevFix(t)
		d.deb = []byte("tampered deb!!!!") // same length, other content
		if _, err := d.o.UpdateDev(ctx, "a6c6ce2f"); err == nil || d.f.called("systemd-run") != 0 {
			t.Fatalf("%v", err)
		}
		if _, err := os.Stat(filepath.Join(d.dir, "nodespot-dev.deb")); err == nil {
			t.Fatal("bad deb kept")
		}
	})
	t.Run("package mismatch", func(t *testing.T) {
		d := newDevFix(t)
		d.r["dpkg-deb -f"] = resp{out: "Package: nodespot\nVersion: 9.9.9\n"}
		if _, err := d.o.UpdateDev(ctx, "a6c6ce2f"); err == nil || d.f.called("systemd-run") != 0 {
			t.Fatalf("%v", err)
		}
		if _, err := os.Stat(filepath.Join(d.dir, "nodespot-dev.deb")); err == nil {
			t.Fatal("bad deb kept")
		}
	})
	t.Run("busy", func(t *testing.T) {
		d := newDevFix(t)
		d.r["systemctl show nodespot-upgrade"] = resp{out: "ActiveState=active\nResult=success\n"}
		if _, err := d.o.UpdateDev(ctx, "a6c6ce2f"); !errors.Is(err, ErrBusy) {
			t.Fatalf("%v", err)
		}
		if len(d.gets) != 0 {
			t.Fatal("fetched while busy")
		}
	})
	t.Run("old deb removed", func(t *testing.T) {
		d := newDevFix(t)
		os.MkdirAll(d.dir, 0o700)
		old := filepath.Join(d.dir, "old.deb")
		os.WriteFile(old, []byte("x"), 0o600)
		d.r["dpkg --compare-versions"] = resp{code: 1}
		d.o.UpdateDev(ctx, "a6c6ce2f")
		if _, err := os.Stat(old); err == nil {
			t.Fatal("old deb kept")
		}
	})
}

func TestUpdateDevRequestField(t *testing.T) {
	d := newDevFix(t)
	ctx := context.Background()
	if _, err := d.o.HandleRequest(ctx, Request{Op: OpUpdateApply, Dev: &DevRequest{Commit: "a6c6ce2"}}); err == nil {
		t.Fatal("dev field accepted by update-apply")
	}
	if _, err := d.o.HandleRequest(ctx, Request{Op: OpHostStatus, Dev: &DevRequest{Commit: "a6c6ce2"}}); err == nil {
		t.Fatal("dev field accepted by host-status")
	}
	if _, err := d.o.HandleRequest(ctx, Request{Op: OpUpdateDev}); err == nil {
		t.Fatal("update-dev without dev field")
	}
	if !knownOp(OpUpdateDev) {
		t.Fatal("update-dev unknown")
	}
	if _, err := d.o.HandleRequest(ctx, Request{Op: OpUpdateDev, Dev: &DevRequest{Commit: "a6c6ce2f"}}); err != nil {
		t.Fatal(err)
	}
}

func TestClassifyDevError(t *testing.T) {
	for msg, want := range map[string]error{
		"dev build abc1234 isn't published (it may have been removed)":                 ErrDevNotFound,
		"abc1234 matches more than one dev build; type more characters":                ErrDevAmbiguous,
		"dev build 1.0.9~dev.1.gabc1234 is not newer than the installed version 1.0.9": ErrDevNotNewer,
	} {
		if err := classifyDevError(errors.New(msg)); !errors.Is(err, want) || err.Error() != msg {
			t.Errorf("%q: %v", msg, err)
		}
	}
	if err := classifyDevError(errors.New("boom")); errors.Is(err, ErrDevNotFound) {
		t.Fatal("misclassified")
	}
}
