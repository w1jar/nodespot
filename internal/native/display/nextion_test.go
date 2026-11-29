package display

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"
)

type fakeNx struct {
	written  [][]byte
	incoming []byte
	closed   bool
	err      error
}

func (f *fakeNx) Write(p []byte) error {
	if f.err != nil {
		return f.err
	}
	f.written = append(f.written, append([]byte(nil), p...))
	return nil
}
func (f *fakeNx) Poll(p []byte) int {
	n := copy(p, f.incoming)
	f.incoming = f.incoming[n:]
	return n
}
func (f *fakeNx) Close() error { f.closed = true; return nil }

// text returns everything written as readable instructions.
func (f *fakeNx) text() []string {
	var out []string
	for _, w := range f.written {
		for _, c := range bytes.Split(w, nxEnd) {
			if len(c) > 0 {
				out = append(out, string(c))
			}
		}
	}
	return out
}
func (f *fakeNx) has(s string) bool {
	for _, c := range f.text() {
		if c == s {
			return true
		}
	}
	return false
}

type fakeModem struct {
	ready bool
	out   [][]byte
	in    []byte
	err   error
}

func (m *fakeModem) SerialReady() bool { return m.ready }
func (m *fakeModem) SerialWrite(p []byte) error {
	if m.err != nil {
		return m.err
	}
	m.out = append(m.out, append([]byte(nil), p...))
	return nil
}
func (m *fakeModem) SerialRead(p []byte) int { n := copy(p, m.in); m.in = m.in[n:]; return n }

func nxCfg() Config {
	return Config{Enabled: true, Type: TypeNextion, Nextion: NextionConfig{
		Port: "/dev/ttyUSB0", Baud: 9600, Layout: LayoutStandard, Brightness: 80, IdleBrightness: 20, Clock: true}}
}

func nxStepper(src Source, fx *fakeNx) (*NextionRunner, *time.Time) {
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	r := NewNextionRunner(src, nil)
	r.Open = func(NextionConfig, ModemSerial) (nxPort, error) { return fx, nil }
	r.Now = func() time.Time { return now }
	return r, &now
}

func TestNxText(t *testing.T) {
	if got := nxText("A\"B\\C\x01D\xff", 20); got != "ABCD" {
		t.Errorf("got %q", got)
	}
	if got := nxText("abcdefgh", 3); got != "abc" {
		t.Errorf("got %q", got)
	}
}

func TestNxIdleAndCall(t *testing.T) {
	c := nxCfg().Nextion
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	p := nxIdle(c, Snapshot{Callsign: "N0CALL", Mode: "BrandMeister", TG: 91, IP: "192.0.2.7", Status: "Listening"}, now)
	cmds, page, _ := nxBuild(c, p, 20, "", nil)
	want := []string{"page MMDVM", "dim=20", `t2.txt="2026-01-02 12:00"`, `t1.txt="Listening"`, `t0.txt="N0CALL"`, `t20.txt="?"`,
		`t3.txt="192.0.2.7"`, `t21.txt="?"`, `t22.txt="?"`, "cpuload.val=0", `t30.txt="?"`, `t32.txt="?"`, `t31.txt="BrandMeister TG 91"`}
	if strings.Join(cmds, "|") != strings.Join(want, "|") || page != "MMDVM" {
		t.Errorf("idle:\n got %q\nwant %q", cmds, want)
	}
	// No brightness (-1): no dim instruction.
	cmds, _, _ = nxBuild(c, p, -1, "", nil)
	if contains(cmds, "dim=20") || contains(cmds, "dim=-1") {
		t.Errorf("dim sent: %q", cmds)
	}
	// A DMR call on slot 2, from the network, with the alias boxes (L2).
	c.Layout = LayoutL2
	p = nxCall(c, Call{Callsign: "N1CALL", Name: "Alex", TG: 91, Slot: 2, TX: true})
	cmds, _, _ = nxBuild(c, p, 80, "MMDVM", map[string]string{})
	for _, w := range []string{"page DMR", "dim=80", `t2.txt="2 N N1CALL"`, `t3.txt="TG91"`, `t9.txt="Alex"`, "t9.pco=1024", "t9.font=4", `t0.txt="1 Listening"`} {
		if !contains(cmds, w) {
			t.Errorf("call lacks %q in %q", w, cmds)
		}
	}
	// The standard layout has no alias box; a call from the radio is "R".
	c.Layout = LayoutStandard
	p = nxCall(c, Call{Callsign: "N1CALL", Name: "Alex", TG: 9, Slot: 1})
	cmds, _, _ = nxBuild(c, p, 80, "", nil)
	if contains(cmds, `t8.txt="Alex"`) || !contains(cmds, `t0.txt="1 R N1CALL"`) || !contains(cmds, `t2.txt="2 Listening"`) {
		t.Errorf("slot 1: %q", cmds)
	}
	// Each mode has its page; one without a page of its own uses YSF.
	for mode, page := range map[string]string{"D-Star": "DStar", "YSF": "YSF", "P25": "P25", "NXDN": "NXDN", "EchoLink": "YSF"} {
		if p = nxCall(c, Call{Callsign: "N1CALL", Mode: mode}); p.Page != page {
			t.Errorf("%s: page %s, want %s", mode, p.Page, page)
		}
	}
	// A long alias gets a smaller font in L2.
	c.Layout = LayoutL2
	p = nxCall(c, Call{Callsign: "N1CALL", Name: strings.Repeat("x", 18), Slot: 1, TG: 1})
	if cmds, _, _ = nxBuild(c, p, 80, "", nil); !contains(cmds, "t8.font=2") {
		t.Errorf("font: %q", cmds)
	}
}

func TestNxL3Actions(t *testing.T) {
	c := nxCfg().Nextion
	c.Layout = LayoutL3
	p := nxIdle(c, Snapshot{Callsign: "N0CALL"}, time.Now())
	cmds, _, _ := nxBuild(c, p, 20, "", nil)
	if !contains(cmds, "MMDVM.status.val=1") || !contains(cmds, "click S0,1") || !contains(cmds, `t4.txt="N0CALL"`) {
		t.Errorf("%q", cmds)
	}
	// A DMR call on slot 1, then back to idle: the call end (64) goes first.
	call := nxCall(c, Call{Callsign: "N1CALL", Name: "Alex", Place: "Springfield, IL", Slot: 1, TG: 91})
	cmds, page, sent := nxBuild(c, call, 80, "MMDVM", map[string]string{})
	for _, w := range []string{"MMDVM.status.val=3", "MMDVM.status.val=62", "t13.txt=\"N1CALL\"", "t19.txt=\"Alex\"", "t15.txt=\"Springfield, IL\"", "MMDVM.status.val=78"} {
		if !contains(cmds, w) {
			t.Errorf("L3 call lacks %q in %q", w, cmds)
		}
	}
	cmds, _, _ = nxBuild(c, p, 20, page, sent)
	if len(cmds) < 3 || cmds[0] != "MMDVM.status.val=64" || cmds[1] != "click S0,1" || cmds[2] != "page MMDVM" {
		t.Errorf("call end: %q", cmds)
	}
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func TestNxPackNeverSplits(t *testing.T) {
	var cmds []string
	for i := 0; i < 20; i++ {
		cmds = append(cmds, `t0.txt="`+strings.Repeat("x", 20)+`"`)
	}
	var back []string
	for _, b := range nxPack(cmds) {
		if len(b) > maxBatch {
			t.Errorf("batch of %d bytes", len(b))
		}
		if !bytes.HasSuffix(b, nxEnd) {
			t.Error("a batch must end on an instruction end")
		}
		for _, c := range bytes.Split(b, nxEnd) {
			if len(c) > 0 {
				back = append(back, string(c))
			}
		}
	}
	if strings.Join(back, "") != strings.Join(cmds, "") {
		t.Error("instructions were changed")
	}
}

func TestNxReader(t *testing.T) {
	var r nxReader
	r.feed([]byte{0x65, 0x00, 0x01, 0x01, 0xFF, 0xFF})
	r.feed([]byte{0xFF, 0x1A, 0xFF, 0xFF, 0xFF})
	if r.Messages != 2 {
		t.Errorf("messages %d", r.Messages)
	}
	r.feed(bytes.Repeat([]byte{1}, 1000))
	if len(r.buf) > nxReplyMax {
		t.Errorf("buffer %d", len(r.buf))
	}
}

func TestNextionRunner(t *testing.T) {
	src := newSource(nxCfg())
	fx := &fakeNx{incoming: []byte{0x65, 0, 1, 1, 0xFF, 0xFF, 0xFF}}
	r, now := nxStepper(src, fx)
	src.set(func(s *fakeSource) { s.snap = Snapshot{Callsign: "N0CALL", Status: "Listening", IP: "192.0.2.7"} })
	r.step(*now)
	st := r.Status()
	if !st.Found || st.Type != TypeNextion || st.Port != "/dev/ttyUSB0" || st.Baud != 9600 {
		t.Fatalf("status %+v", st)
	}
	if !fx.has("bkcmd=0") || !fx.has("page MMDVM") || !fx.has(`t0.txt="N0CALL"`) {
		t.Errorf("sent %q", fx.text())
	}
	if r.reader.Messages != 1 || len(fx.incoming) != 0 {
		t.Error("the button message was not read")
	}
	// Nothing changed: nothing is sent.
	n := len(fx.written)
	r.step(*now)
	if len(fx.written) != n {
		t.Errorf("resent %q", fx.text()[n:])
	}
	// The clock moves one minute: only the clock is sent.
	*now = now.Add(time.Minute)
	r.step(*now)
	if len(fx.written) != n+1 || !strings.Contains(string(fx.written[n]), `t2.txt="2026-01-02 12:01"`) {
		t.Errorf("clock update %q", fx.text()[n:])
	}
	// A call, then back to idle.
	src.set(func(s *fakeSource) { s.snap.Call = &Call{Callsign: "N1CALL", TG: 91, Slot: 1} })
	r.step(*now)
	if !fx.has("page DMR") || !fx.has("dim=80") || !fx.has(`t0.txt="1 R N1CALL"`) {
		t.Errorf("call %q", fx.text())
	}
	fx.written = nil
	src.set(func(s *fakeSource) { s.snap.Call = nil })
	r.step(*now)
	if !fx.has("page MMDVM") || !fx.has("dim=20") {
		t.Errorf("idle again %q", fx.text())
	}
	// Test message.
	if err := r.Test(); err != nil {
		t.Fatal(err)
	}
	r.step(*now)
	if !r.Status().Testing || !fx.has(`t1.txt="Display test"`) {
		t.Errorf("test %q", fx.text())
	}
	// Switched off: the port is released.
	src.set(func(s *fakeSource) { s.cfg.Enabled = false })
	r.step(*now)
	if !fx.closed || r.Status().Enabled {
		t.Error("port not released")
	}
	if err := r.Test(); !errors.Is(err, ErrDisabled) {
		t.Errorf("test when off: %v", err)
	}
}

func TestNextionRunnerOpenFailureAndRetry(t *testing.T) {
	src := newSource(nxCfg())
	r, now := nxStepper(src, nil)
	opens := 0
	r.Open = func(NextionConfig, ModemSerial) (nxPort, error) {
		opens++
		return nil, errors.New("open /dev/ttyUSB0: no such file")
	}
	r.step(*now)
	if st := r.Status(); st.Found || !strings.Contains(st.Error, "no such file") || !st.Enabled {
		t.Errorf("status %+v", st)
	}
	*now = now.Add(10 * time.Second)
	r.step(*now)
	if opens != 1 {
		t.Error("retried too early")
	}
	*now = now.Add(21 * time.Second)
	r.step(*now)
	if opens != 2 {
		t.Errorf("opens %d", opens)
	}
}

func TestNextionRunnerWriteError(t *testing.T) {
	src := newSource(nxCfg())
	fx := &fakeNx{}
	r, now := nxStepper(src, fx)
	r.step(*now)
	fx.err = errors.New("write: input/output error")
	*now = now.Add(time.Minute)
	r.step(*now)
	if st := r.Status(); st.Found || st.Error == "" || !fx.closed {
		t.Errorf("status %+v", st)
	}
}

func TestNextionRunnerModem(t *testing.T) {
	cfg := nxCfg()
	cfg.Nextion.Port = PortModem
	src := newSource(cfg)
	m := &fakeModem{ready: false}
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	r := NewNextionRunner(src, func() ModemSerial { return m })
	r.Now = func() time.Time { return now }
	r.step(now)
	if st := r.Status(); st.Found || !strings.Contains(st.Error, "modem") {
		t.Fatalf("no hat: %+v", st)
	}
	m.ready = true
	now = now.Add(time.Minute)
	r.step(now)
	if !r.Status().Found || len(m.out) == 0 {
		t.Fatalf("status %+v out %d", r.Status(), len(m.out))
	}
	// The queue is full: nothing is lost, it goes again later, with no error.
	m.out = nil
	m.err = errors.New("full")
	src.set(func(s *fakeSource) { s.snap.Callsign = "N0CALL" })
	now = now.Add(time.Second)
	r.step(now)
	if !r.Status().Found {
		t.Errorf("a full queue is not an error: %+v", r.Status())
	}
	m.err = nil
	now = now.Add(time.Second)
	r.step(now)
	if len(m.out) == 0 || !bytes.Contains(bytes.Join(m.out, nil), []byte(`t0.txt="N0CALL"`)) {
		t.Errorf("not resent: %q", m.out)
	}
	// The modem reopens: the screen is drawn again from the start.
	m.ready = false
	now = now.Add(time.Second)
	r.step(now)
	if r.Status().Found {
		t.Error("closed modem must show as not found")
	}
	m.ready = true
	m.out = nil
	now = now.Add(time.Minute)
	r.step(now)
	if !bytes.Contains(bytes.Join(m.out, nil), []byte("page MMDVM")) {
		t.Errorf("not redrawn: %q", m.out)
	}
	// No MMDVM radio at all.
	r2 := NewNextionRunner(src, nil)
	r2.Now = func() time.Time { return now }
	r2.step(now)
	if st := r2.Status(); st.Found || st.Error == "" {
		t.Errorf("%+v", st)
	}
}

func TestManagerPicksTheKind(t *testing.T) {
	src := newSource(nxCfg())
	m := NewManager(src, nil)
	if m.Status().Type != "" && m.Status().Type != TypeNextion {
		t.Errorf("%+v", m.Status())
	}
	if err := m.Test(); err != nil {
		t.Errorf("nextion test: %v", err)
	}
	src.set(func(s *fakeSource) { s.cfg.Type = "" })
	if err := m.Test(); err != nil {
		t.Errorf("oled test: %v", err)
	}
	src.set(func(s *fakeSource) { s.cfg.Enabled = false })
	if err := m.Test(); !errors.Is(err, ErrDisabled) {
		t.Errorf("off: %v", err)
	}
}
