package homebrew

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
)

// scSink records the Selfcare reports and the logins in order.
type scSink struct {
	recSink
	omu    sync.Mutex
	events []network.SelfcareEvent
	order  []string
}

func (s *scSink) Selfcare(ev network.SelfcareEvent) {
	s.omu.Lock()
	s.events = append(s.events, ev)
	s.order = append(s.order, "selfcare:"+string(ev.Phase))
	s.omu.Unlock()
}

func (s *scSink) Login(l ctl.LoginState, d string) {
	s.recSink.Login(l, d)
	if l == ctl.LoginOK {
		s.omu.Lock()
		s.order = append(s.order, "login-ok")
		s.omu.Unlock()
	}
}

func (s *scSink) has(p network.SelfcarePhase) *network.SelfcareEvent {
	s.omu.Lock()
	defer s.omu.Unlock()
	for i := range s.events {
		if s.events[i].Phase == p && (p != network.SelfcareUpdating || !s.events[i].Until.IsZero()) {
			e := s.events[i]
			return &e
		}
	}
	return nil
}

func (s *scSink) seq() string {
	s.omu.Lock()
	defer s.omu.Unlock()
	return strings.Join(s.order, ",")
}

type lockedBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}
func (l *lockedBuf) String() string { l.mu.Lock(); defer l.mu.Unlock(); return l.b.String() }

func startSC(t *testing.T, m *fakeMaster, extra map[string]string) (*scSink, *lockedBuf, context.CancelFunc, chan struct{}) {
	t.Helper()
	n, err := New(ctl.NetConfig{Mode: ctl.ModeDMR, Enabled: true, Address: "127.0.0.1", Port: m.port(), Password: testPW,
		Options: fastOpts(extra)}, testID)
	if err != nil {
		t.Fatal(err)
	}
	logs := &lockedBuf{}
	n.SetLogger(slog.New(slog.NewTextHandler(logs, nil)))
	n.SetLabel("dmr:xyz")
	s := &scSink{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { n.Run(ctx, s); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return s, logs, cancel, done
}

// optsAndLogouts lists the RPTO strings and the RPTCL packets the master got, in order.
func (m *fakeMaster) optsAndLogouts() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for _, p := range m.pkts {
		switch {
		case hasTag(p, "RPTO"):
			out = append(out, "RPTO "+string(p[8:]))
		case hasTag(p, "RPTCL"):
			out = append(out, "RPTCL")
		}
	}
	return out
}

func TestSelfcareSequence(t *testing.T) {
	m := newMaster(t)
	s, logs, _, _ := startSC(t, m, map[string]string{
		"options": "TS2=23426;TIMER=30;", "selfcare_pass": "example1", "selfcare_hold_ms": "300"})
	waitFor(t, "normal login", func() bool { return s.nLogin(ctl.LoginOK) >= 1 })
	got := m.optsAndLogouts()
	want := []string{"RPTO PASS=example1", "RPTCL", "RPTO TS2=23426;TIMER=30;"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("master saw %q, want %q", got, want)
	}
	// The PASS-only login was held, and nothing was linked or reported logged in before it was over.
	ev := s.has(network.SelfcareUpdating)
	if ev == nil {
		t.Fatal("no updating report with an end time")
	}
	if d := time.Until(ev.Until); d > 300*time.Millisecond {
		t.Errorf("hold ends in %v", d)
	}
	if got, want := s.seq(), "selfcare:updating,selfcare:updating,selfcare:done,login-ok"; got != want {
		t.Errorf("order %q, want %q", got, want)
	}
	// The log has both option strings, with PASS hidden.
	out := logs.String()
	if !strings.Contains(out, "dmr:xyz: login options: PASS=<redacted>") || !strings.Contains(out, "dmr:xyz: login options: TS2=23426;TIMER=30;") {
		t.Errorf("log:\n%s", out)
	}
	if strings.Contains(out, "example1") {
		t.Errorf("the password is in the log:\n%s", out)
	}
	// Once: a lost session logs in again with the normal options only.
	m.reply(append([]byte("MSTNAK"), 0, 0, 0, 0))
	waitFor(t, "second normal login", func() bool { return len(m.all("RPTO")) >= 3 })
	for _, o := range m.all("RPTO")[2:] {
		if string(o[8:]) != "TS2=23426;TIMER=30;" {
			t.Errorf("relogin options %q", o[8:])
		}
	}
}

func TestSelfcareHoldIsLong(t *testing.T) {
	m := newMaster(t)
	_, _, _, _ = startSC(t, m, map[string]string{"selfcare_pass": "example1", "selfcare_hold_ms": "400"})
	start := time.Now()
	m.waitCount("RPTO", 1)
	waitFor(t, "second login", func() bool { return m.count("RPTL") >= 2 })
	if d := time.Since(start); d < 350*time.Millisecond {
		t.Errorf("the PASS-only login ended after %v", d)
	}
	if SelfcareHold < 53*time.Second {
		t.Errorf("SelfcareHold %v does not cover two 26 s rounds", SelfcareHold)
	}
}

func TestSelfcareRefusedStillLogsInNormally(t *testing.T) {
	m := newMaster(t)
	m.setNak("RPTO")
	s, _, _, _ := startSC(t, m, map[string]string{"options": "TS2=9;", "selfcare_pass": "example1", "selfcare_hold_ms": "300"})
	waitFor(t, "failed report", func() bool { return s.has(network.SelfcareFailed) != nil })
	if e := s.has(network.SelfcareFailed); e.Err != "master refused the options" {
		t.Errorf("error %q", e.Err)
	}
	m.setNak("")
	waitFor(t, "normal login", func() bool { return s.nLogin(ctl.LoginOK) >= 1 })
	var pass int
	for _, o := range m.all("RPTO") {
		if strings.HasPrefix(string(o[8:]), "PASS=") {
			pass++
		}
	}
	if pass != 1 {
		t.Errorf("%d PASS-only logins, want 1 (never retried)", pass)
	}
	if s.has(network.SelfcareDone) != nil {
		t.Error("done reported after a refusal")
	}
	if last := m.all("RPTO"); string(last[len(last)-1][8:]) != "TS2=9;" {
		t.Errorf("last options %q", last[len(last)-1][8:])
	}
}

func TestSelfcareLoginFailureStillLogsInNormally(t *testing.T) {
	m := newMaster(t)
	m.setNak("RPTK") // the password is refused: the PASS-only login fails, and so does the normal one, until fixed
	s, _, _, _ := startSC(t, m, map[string]string{"selfcare_pass": "example1", "selfcare_hold_ms": "300"})
	waitFor(t, "failed report", func() bool { return s.has(network.SelfcareFailed) != nil })
	if e := s.has(network.SelfcareFailed); e.Err != "master refused the password" {
		t.Errorf("error %q", e.Err)
	}
	m.setNak("")
	waitFor(t, "normal login", func() bool { return s.nLogin(ctl.LoginOK) >= 1 })
}

func TestSelfcareCancelled(t *testing.T) {
	m := newMaster(t)
	s, _, cancel, done := startSC(t, m, map[string]string{"options": "TS2=9;", "selfcare_pass": "example1", "selfcare_hold_ms": "60000"})
	waitFor(t, "hold", func() bool { return s.has(network.SelfcareUpdating) != nil })
	cancel()
	<-done
	got := m.optsAndLogouts()
	waitFor(t, "logout", func() bool { return m.count("RPTCL") >= 1 })
	if len(got) < 1 || got[0] != "RPTO PASS=example1" {
		t.Fatalf("master saw %q", got)
	}
	for _, o := range m.optsAndLogouts() {
		if o == "RPTO TS2=9;" {
			t.Error("a normal login followed the cancelled update")
		}
	}
	if s.has(network.SelfcareDone) != nil || s.has(network.SelfcareFailed) != nil {
		t.Errorf("a cancelled update was reported: %s", s.seq())
	}
	if s.nLogin(ctl.LoginOK) != 0 {
		t.Error("logged in")
	}
}

func TestNoSelfcareWithoutPassword(t *testing.T) {
	m := newMaster(t)
	s, logs, _, _ := startSC(t, m, map[string]string{"options": "TS2=9;"})
	waitFor(t, "login", func() bool { return s.nLogin(ctl.LoginOK) >= 1 })
	if got := m.optsAndLogouts(); len(got) != 1 || got[0] != "RPTO TS2=9;" {
		t.Errorf("master saw %q", got)
	}
	if s.seq() != "login-ok" {
		t.Errorf("order %q", s.seq())
	}
	if !strings.Contains(logs.String(), "dmr:xyz: login options: TS2=9;") {
		t.Errorf("log:\n%s", logs.String())
	}
}

func TestTGIFIgnoresSelfcare(t *testing.T) {
	m := newMaster(t)
	n, err := New(ctl.NetConfig{Mode: ctl.ModeTGIF, Enabled: true, Address: "127.0.0.1", Port: m.port(), Password: testPW,
		Options: fastOpts(map[string]string{"selfcare_pass": "example1"})}, testID)
	if err != nil {
		t.Fatal(err)
	}
	if n.selfcarePass != "" {
		t.Error("TGIF takes a Selfcare password")
	}
}

func TestRedactOptions(t *testing.T) {
	for in, want := range map[string]string{
		"":                       "",
		"TS2=23426;TIMER=30;":    "TS2=23426;TIMER=30;",
		"PASS=example1":          "PASS=<redacted>",
		"PASS=example1;":         "PASS=<redacted>;",
		"TS2=9;pass=ab;TIMER=3;": "TS2=9;pass=<redacted>;TIMER=3;",
		"TS2=9; Pass =x":         "TS2=9;Pass=<redacted>",
		"PASSWORD=keep;TS1=1":    "PASSWORD=keep;TS1=1",
	} {
		if got := RedactOptions(in); got != want {
			t.Errorf("RedactOptions(%q) = %q, want %q", in, got, want)
		}
	}
}
