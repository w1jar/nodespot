package dv

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

type scBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *scBuf) Write(p []byte) (int, error) { l.mu.Lock(); defer l.mu.Unlock(); return l.b.Write(p) }
func (l *scBuf) String() string              { l.mu.Lock(); defer l.mu.Unlock(); return l.b.String() }

type scRig struct {
	m      *Mode
	net    *fakeNet
	cfg    *ctl.NetConfig
	logs   *scBuf
	mu     sync.Mutex
	result []string
}

func newSCRig(t *testing.T, pending bool, pass string) *scRig {
	t.Helper()
	r := &scRig{net: &fakeNet{codec: network.CodecAMBE, login: true, ran: make(chan struct{})}, logs: &scBuf{}, cfg: &ctl.NetConfig{}}
	vals := map[string]string{}
	for k, v := range base[mode.DMR] {
		vals[k] = v
	}
	vals[KeyOptionsFormat] = OptionsFreeDMR
	vals[KeyStatics] = "2:91"
	vals[KeyOptions] = ""
	if pass != "" {
		vals[KeySelfcarePass] = pass
	}
	env := mode.Env{Callsign: "N0CALL", Log: slog.New(slog.NewTextHandler(r.logs, nil)),
		SelfcarePending: func() bool { return pending },
		SelfcareResult: func(ok bool, e string) {
			r.mu.Lock()
			r.result = append(r.result, map[bool]string{true: "ok", false: "err"}[ok]+":"+e)
			r.mu.Unlock()
		}}
	m, err := New(mode.DMR, env, mode.Settings{Values: vals}, Options{
		NewNetwork: func(c ctl.NetConfig, _ ctl.Identity) (network.Network, error) { *r.cfg = c; return r.net, nil },
		AMBE:       fakeAMBE{}, SelfcareHold: 1500 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	r.m = m
	return r
}

func (r *scRig) results() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.result...)
}

func TestStartConfigCarriesPassOnlyWhenPending(t *testing.T) {
	for _, tc := range []struct {
		name    string
		pending bool
		pass    string
		want    bool
	}{
		{"pending", true, "example1", true},
		{"not pending", false, "example1", false},
		{"no password", true, "", false},
	} {
		r := newSCRig(t, tc.pending, tc.pass)
		if err := r.m.Start(context.Background()); err != nil {
			t.Fatal(err)
		}
		<-r.net.ran
		got := r.cfg.Options["selfcare_pass"]
		if (got != "") != tc.want || tc.want && got != "example1" {
			t.Errorf("%s: selfcare_pass %q", tc.name, got)
		}
		if tc.want && r.cfg.Options["selfcare_hold_ms"] != "1500" {
			t.Errorf("%s: hold %q", tc.name, r.cfg.Options["selfcare_hold_ms"])
		}
		if strings.Contains(strings.ToUpper(r.cfg.Options["options"]), "PASS") {
			t.Errorf("%s: PASS in the login options %q", tc.name, r.cfg.Options["options"])
		}
		_ = r.m.Stop()
	}
}

func TestSelfcareStatusAndResult(t *testing.T) {
	r := newSCRig(t, true, "example1")
	if err := r.m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.m.Stop() })
	<-r.net.ran
	r.net.mu.Lock()
	sink := r.net.sink
	r.net.mu.Unlock()
	ss := sink.(network.SelfcareSink)

	until := time.Now().Add(time.Minute)
	ss.Selfcare(network.SelfcareEvent{Phase: network.SelfcareUpdating})
	ss.Selfcare(network.SelfcareEvent{Phase: network.SelfcareUpdating, Until: until})
	waitFor(t, "updating status", func() bool {
		sc := r.m.Status().Selfcare
		return sc != nil && sc.Phase == mode.SelfcareUpdating && sc.Until.Equal(until)
	})
	if d := r.m.Status().Detail; !strings.Contains(d, "Selfcare") {
		t.Errorf("detail %q", d)
	}
	ss.Selfcare(network.SelfcareEvent{Phase: network.SelfcareDone})
	waitFor(t, "done status", func() bool { sc := r.m.Status().Selfcare; return sc != nil && sc.Phase == mode.SelfcareDone })
	if got := r.results(); len(got) != 1 || got[0] != "ok:" {
		t.Errorf("results %v", got)
	}
	var text string
	for len(text) == 0 {
		select {
		case ev := <-r.m.Events():
			if ev.Kind == mode.EventSelfcare && ev.Text != "" {
				text = ev.Text
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no done event")
		}
	}
	if !strings.HasSuffix(text, "Selfcare password updated") {
		t.Errorf("event text %q", text)
	}
	out := r.logs.String()
	for _, w := range []string{"selfcare: logging in with PASS only", "selfcare password updated"} {
		if !strings.Contains(out, w) {
			t.Errorf("log lacks %q:\n%s", w, out)
		}
	}
	if strings.Contains(out, "example1") {
		t.Errorf("the password is in the log:\n%s", out)
	}

	ss.Selfcare(network.SelfcareEvent{Phase: network.SelfcareFailed, Err: "master refused the options"})
	waitFor(t, "failed status", func() bool {
		sc := r.m.Status().Selfcare
		return sc != nil && sc.Phase == mode.SelfcareFailed && strings.Contains(sc.Error, "master refused the options")
	})
	if got := r.results(); len(got) != 2 || !strings.HasPrefix(got[1], "err:") {
		t.Errorf("results %v", got)
	}
}

func TestSelfcareStatusClearedOnStop(t *testing.T) {
	r := newSCRig(t, true, "example1")
	_ = r.m.Start(context.Background())
	<-r.net.ran
	r.net.mu.Lock()
	sink := r.net.sink
	r.net.mu.Unlock()
	sink.(network.SelfcareSink).Selfcare(network.SelfcareEvent{Phase: network.SelfcareUpdating, Until: time.Now().Add(time.Minute)})
	waitFor(t, "updating", func() bool { return r.m.Status().Selfcare != nil })
	_ = r.m.Stop()
	if r.m.Status().Selfcare != nil {
		t.Error("status kept after Stop")
	}
	if len(r.results()) != 0 {
		t.Errorf("a stopped update was reported: %v", r.results())
	}
}

func TestSelfcareLoginID(t *testing.T) {
	vals := map[string]string{KeyDMRID: "1234567", KeyAddress: "192.0.2.4", KeyOptionsFormat: OptionsFreeDMR}
	got, err := LoginID(mode.DMR, mode.Env{Callsign: "N0CALL"}, mode.Settings{Values: vals})
	if err != nil || got != 1234567 {
		t.Fatalf("no ESSID: %d, %v", got, err)
	}
	got, err = LoginID(mode.DMR, mode.Env{Callsign: "N0CALL", ESSID: "07"}, mode.Settings{Values: vals})
	if err != nil || got != 123456707 {
		t.Fatalf("ESSID 7: %d, %v", got, err)
	}
}
