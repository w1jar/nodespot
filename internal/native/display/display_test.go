package display

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeBus struct {
	mu     sync.Mutex
	writes [][]byte
	err    error
	closed bool
}

func (b *fakeBus) Write(p []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.err != nil {
		return b.err
	}
	b.writes = append(b.writes, append([]byte(nil), p...))
	return nil
}
func (b *fakeBus) Close() error { b.mu.Lock(); b.closed = true; b.mu.Unlock(); return nil }
func (b *fakeBus) take() [][]byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	w := b.writes
	b.writes = nil
	return w
}
func (b *fakeBus) isClosed() bool { b.mu.Lock(); defer b.mu.Unlock(); return b.closed }

func TestFontParses(t *testing.T) {
	if g := glyph('A'); g[0] != 0b01110 || g[3] != 0b11111 {
		t.Errorf("A rows: %v", g)
	}
	if glyph(' ') != &glyphs[0] || *glyph(' ') != [glyphH]uint8{} {
		t.Error("space not blank")
	}
	if glyph('\n') != glyph('?') || glyph('é') != glyph('?') {
		t.Error("unknown characters should show as ?")
	}
	// g, j, p, q, y have a tail on row 7.
	for _, r := range "gjpqy" {
		if glyph(r)[7] == 0 {
			t.Errorf("%c has no descender", r)
		}
	}
	// Every printable glyph has some pixel except the space.
	for r := rune(33); r <= 126; r++ {
		if *glyph(r) == [glyphH]uint8{} {
			t.Errorf("%c is empty", r)
		}
	}
}

func TestFrame(t *testing.T) {
	var f Frame
	f.Set(3, 10, true)
	if f[1*Width+3] != 1<<2 || !f.Get(3, 10) {
		t.Error("page-major layout wrong")
	}
	f.Set(-1, 0, true)
	f.Set(Width, 0, true)
	f.Set(0, Height, true)
	f.Set(3, 10, false)
	if f != (Frame{}) {
		t.Error("out of range or clear failed")
	}
	f.Rect(0, 0, Width, Height, true)
	if !f.Get(0, 0) || !f.Get(127, 63) || f.Get(1, 1) {
		t.Error("rect")
	}
	f.Clear()
	end := f.Text(0, 0, "Hi", 2, true)
	if end != 24 || TextWidth("Hi", 2) != 22 || !f.Get(0, 0) && !f.Get(1, 0) {
		t.Errorf("text end %d", end)
	}
	f.Clear()
	f.Text(120, 0, "WWWW", 1, true) // clipped, must not panic
	if Fit("abcdef", 4) != "abc." || Fit("abc", 4) != "abc" || Fit("ab", 1) != "a" {
		t.Error("Fit")
	}
}

func newTestPanel(t *testing.T, ctrl string) (*Panel, *fakeBus) {
	t.Helper()
	b := &fakeBus{}
	p, err := NewPanel(b, Options{Controller: ctrl, Contrast: 0x7f})
	if err != nil {
		t.Fatal(err)
	}
	return p, b
}

func TestPanelInitAndChunks(t *testing.T) {
	p, b := newTestPanel(t, SSD1306)
	if err := p.Init(); err != nil {
		t.Fatal(err)
	}
	w := b.take()
	if w[0][0] != 0x00 || w[0][1] != 0xae {
		t.Errorf("init starts %x", w[0])
	}
	if !bytes.Contains(w[0], []byte{0x8d, 0x14}) {
		t.Error("ssd1306 needs the charge pump")
	}
	if !bytes.Contains(w[0], []byte{0x81, 0x7f}) {
		t.Error("contrast missing")
	}
	var datas, pages int
	for _, x := range w {
		if len(x) > maxChunk {
			t.Errorf("write of %d bytes", len(x))
		}
		if x[0] == ctrlData {
			datas += len(x) - 1
		}
		if x[0] == 0x00 && len(x) == 4 && x[1]&0xf0 == 0xb0 {
			pages++
		}
	}
	if datas != Pages*Width || pages != Pages {
		t.Errorf("sent %d data bytes in %d pages", datas, pages)
	}
	if last := w[len(w)-1]; !bytes.Equal(last, []byte{0x00, 0xaf}) {
		t.Errorf("last write %x, want display on", last)
	}
}

func TestSH1106(t *testing.T) {
	p, b := newTestPanel(t, SH1106)
	if err := p.Init(); err != nil {
		t.Fatal(err)
	}
	w := b.take()
	if bytes.Contains(w[0], []byte{0x8d}) || bytes.Contains(w[0], []byte{0x20, 0x02}) {
		t.Error("sh1106 init must not have the charge pump or addressing mode")
	}
	// First page address: B0, low nibble 2, high nibble 0.
	if !bytes.Equal(w[1], []byte{0x00, 0xb0, 0x02, 0x10}) {
		t.Errorf("page 0 address %x", w[1])
	}
	p2, b2 := newTestPanel(t, SSD1306)
	_ = p2.Init()
	if w := b2.take(); !bytes.Equal(w[1], []byte{0x00, 0xb0, 0x00, 0x10}) {
		t.Errorf("ssd1306 page 0 address %x", w[1])
	}
}

func TestShowWritesOnlyChanges(t *testing.T) {
	p, b := newTestPanel(t, SSD1306)
	_ = p.Init()
	b.take()
	var f Frame
	if err := p.Show(&f); err != nil || len(b.take()) != 0 {
		t.Fatal("an unchanged frame must send nothing")
	}
	f.Set(5, 17, true) // page 2
	_ = p.Show(&f)
	w := b.take()
	if len(w) < 2 || !bytes.Equal(w[0], []byte{0x00, 0xb2, 0x00, 0x10}) {
		t.Fatalf("writes %x", w)
	}
	pages := 0
	for _, x := range w {
		if x[0] == 0x00 {
			pages++
		}
	}
	if pages != 1 {
		t.Errorf("%d pages sent, want 1", pages)
	}
}

func TestPanelCommands(t *testing.T) {
	p, b := newTestPanel(t, SSD1306)
	_ = p.Init()
	b.take()
	_ = p.SetContrast(0x10)
	_ = p.SetInvert(true)
	_ = p.SetPower(false)
	_ = p.SetRotate(true)
	w := b.take()
	want := [][]byte{{0, 0x81, 0x10}, {0, 0xa7}, {0, 0xae}, {0, 0xa0, 0xc0}}
	for i := range want {
		if !bytes.Equal(w[i], want[i]) {
			t.Errorf("command %d: %x want %x", i, w[i], want[i])
		}
	}
	if err := p.Off(); err != nil || !b.isClosed() {
		t.Error("Off should close")
	}
	if err := p.Off(); err != nil {
		t.Error("second Off")
	}
	if err := p.Show(&Frame{}); !errors.Is(err, ErrClosed) {
		t.Errorf("after Off: %v", err)
	}
	if _, err := NewPanel(b, Options{Controller: "x"}); err == nil {
		t.Error("unknown controller accepted")
	}
}

func TestPanelError(t *testing.T) {
	p, b := newTestPanel(t, SSD1306)
	b.err = errors.New("nack")
	if err := p.Init(); err == nil {
		t.Error("want error")
	}
}

func TestScreens(t *testing.T) {
	var f Frame
	now := time.Date(2026, 1, 2, 13, 4, 0, 0, time.UTC)
	Idle(&f, Snapshot{Callsign: "N0CALL", Mode: "BrandMeister", TG: 91, IP: "192.0.2.10", Status: "Listening"}, now)
	if f == (Frame{}) {
		t.Error("idle empty")
	}
	g := f
	Idle(&f, Snapshot{Callsign: "N0CALL", Mode: "BrandMeister", TG: 91, IP: "192.0.2.10", Status: "No network"}, now)
	if f == g {
		t.Error("status should change the picture")
	}
	CallScreen(&f, Call{Callsign: "N1CALL", Name: "Test", TG: 91, Slot: 2, Since: now.Add(-5 * time.Second)}, now)
	CallScreen(&g, Call{Callsign: "N1CALL", Name: "Test", TG: 91, Slot: 2, TX: true, Since: now.Add(-6 * time.Second)}, now)
	if f == g {
		t.Error("call screens equal")
	}
	// The place is drawn on its own line, between the name and the mode.
	// A D-Star call is transmitted by an analog radio only: without one the
	// screen does not say TX.
	CallScreen(&f, Call{Callsign: "N1CALL", Kind: NxDStar, TX: true, Since: now}, now)
	CallScreen(&g, Call{Callsign: "N1CALL", Kind: NxM17, TX: true, Since: now}, now)
	if f == g {
		t.Error("a D-Star call shows as TX")
	}
	CallScreen(&f, Call{Callsign: "N1CALL", Kind: NxDStar, TX: true, Analog: true, Since: now}, now)
	if f != g {
		t.Error("a D-Star call on an analog radio does not show as TX")
	}
	CallScreen(&f, Call{Callsign: "N1CALL", Name: "Pat", Mode: "BrandMeister", Since: now}, now)
	CallScreen(&g, Call{Callsign: "N1CALL", Name: "Pat", Place: "Springfield, IL", Mode: "BrandMeister", Since: now}, now)
	if f == g {
		t.Error("the place should change the picture")
	}
	CallScreen(&g, Call{Callsign: "N1CALL", Name: strings.Repeat("W", 40), Place: strings.Repeat("W", 40), Mode: strings.Repeat("W", 40)}, now)
	TestPattern(&f, SSD1306, 0x3c)
	if !f.Get(0, 0) || !f.Get(127, 63) {
		t.Error("pattern border")
	}
	// Long values must not panic.
	Idle(&f, Snapshot{Callsign: "VERYLONGCALLSIGN", Mode: string(bytes.Repeat([]byte("x"), 99))}, now)
	if elapsed(time.Time{}, now) != 0 || elapsed(now.Add(time.Hour), now) != 0 {
		t.Error("elapsed")
	}
}

// fakeSource is a Source for the runner tests.
type fakeSource struct {
	mu   sync.Mutex
	snap Snapshot
	cfg  Config
	ch   chan struct{}
}

func newSource(cfg Config) *fakeSource { return &fakeSource{cfg: cfg, ch: make(chan struct{}, 1)} }
func (s *fakeSource) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snap
}
func (s *fakeSource) Config() Config { s.mu.Lock(); defer s.mu.Unlock(); return s.cfg }
func (s *fakeSource) Events() (<-chan struct{}, func()) {
	return s.ch, func() {}
}
func (s *fakeSource) set(f func(*fakeSource)) { s.mu.Lock(); f(s); s.mu.Unlock() }

func baseCfg() Config {
	return Config{Enabled: true, Controller: SSD1306, Bus: 1, Address: 0x3c, Contrast: ContrastMedium}
}

// stepper builds a Runner whose clock the test moves.
func stepper(src Source, open OpenFunc) (*Runner, *time.Time) {
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	r := NewRunner(src)
	r.Open = open
	r.Now = func() time.Time { return now }
	return r, &now
}

func TestRunnerDisabledAndMissing(t *testing.T) {
	cfg := baseCfg()
	cfg.Enabled = false
	src := newSource(cfg)
	opens := 0
	r, now := stepper(src, func(int, uint8) (Bus, error) { opens++; return nil, errors.New("no such file") })
	r.step(*now)
	if opens != 0 || r.Status().Enabled {
		t.Error("disabled display must not open the bus")
	}
	src.set(func(s *fakeSource) { s.cfg.Enabled = true })
	r.step(*now)
	st := r.Status()
	if opens != 1 || st.Found || st.Error == "" || !st.Enabled || st.Address != "0x3c" {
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
		t.Errorf("opens %d, want a retry after 30 s", opens)
	}
}

func TestRunnerRetryRecovers(t *testing.T) {
	src := newSource(baseCfg())
	bus := &fakeBus{}
	fail := true
	r, now := stepper(src, func(int, uint8) (Bus, error) {
		if fail {
			return nil, errors.New("nack")
		}
		return bus, nil
	})
	r.step(*now)
	fail = false
	if err := r.Test(); err != nil { // ends the retry wait
		t.Fatal(err)
	}
	r.step(*now)
	st := r.Status()
	if !st.Found || st.Error != "" || !st.Testing {
		t.Errorf("status %+v", st)
	}
	*now = now.Add(11 * time.Second)
	if r.Status().Testing {
		t.Error("test pattern should end")
	}
}

func TestRunnerWriteErrorDoesNotCrash(t *testing.T) {
	src := newSource(baseCfg())
	bus := &fakeBus{}
	r, now := stepper(src, func(int, uint8) (Bus, error) { return bus, nil })
	r.step(*now)
	if !r.Status().Found {
		t.Fatal("not found")
	}
	bus.err = errors.New("nack")
	*now = now.Add(time.Second)
	src.set(func(s *fakeSource) { s.snap.Callsign = "N0CALL" })
	r.step(*now)
	if st := r.Status(); st.Found || st.Error == "" {
		t.Errorf("status %+v", st)
	}
	if !bus.isClosed() {
		t.Error("failed bus should be closed")
	}
}

func TestRunnerLiveSettingsAndIdle(t *testing.T) {
	cfg := baseCfg()
	cfg.IdleAfter = time.Minute
	src := newSource(cfg)
	bus := &fakeBus{}
	opens := 0
	r, now := stepper(src, func(int, uint8) (Bus, error) { opens++; return bus, nil })
	r.step(*now)
	bus.take()

	// Live: rotate and invert are commands, not a reopen.
	src.set(func(s *fakeSource) { s.cfg.Rotate180, s.cfg.Invert = true, true })
	*now = now.Add(time.Second)
	r.step(*now)
	w := bus.take()
	var got []byte
	for _, x := range w {
		if x[0] == 0 {
			got = append(got, x[1:]...)
		}
	}
	if opens != 1 || !bytes.Contains(got, []byte{0xa0, 0xc0}) || !bytes.Contains(got, []byte{0xa7}) {
		t.Errorf("opens %d, commands %x", opens, got)
	}

	// Idle: dim after a minute, wake on a call.
	*now = now.Add(2 * time.Minute)
	r.step(*now)
	if !bytes.Contains(flatten(bus.take()), []byte{0x81, ContrastDim}) {
		t.Error("should dim")
	}
	src.set(func(s *fakeSource) { s.snap.Call = &Call{Callsign: "N1CALL", Since: *now} })
	*now = now.Add(time.Second)
	r.step(*now)
	if !bytes.Contains(flatten(bus.take()), []byte{0x81, ContrastMedium}) {
		t.Error("a call should wake the display")
	}

	// Blank mode.
	src.set(func(s *fakeSource) { s.snap.Call = nil; s.cfg.IdleBlank = true })
	*now = now.Add(time.Second)
	r.step(*now) // the settings change wakes it
	bus.take()
	*now = now.Add(2 * time.Minute)
	r.step(*now)
	if !bytes.Contains(flatten(bus.take()), []byte{0xae}) {
		t.Error("should blank")
	}
	*now = now.Add(time.Second)
	bus.take()
	r.step(*now)
	if len(bus.take()) != 0 {
		t.Error("a blank display needs no writes")
	}

	// Changing the address reopens.
	src.set(func(s *fakeSource) { s.cfg.Address = 0x3d })
	r.step(*now)
	if opens != 2 || r.Status().Address != "0x3d" {
		t.Errorf("opens %d status %+v", opens, r.Status())
	}
}

func flatten(w [][]byte) []byte {
	var out []byte
	for _, x := range w {
		out = append(out, x...)
	}
	return out
}

func TestRunnerTestDisabled(t *testing.T) {
	cfg := baseCfg()
	cfg.Enabled = false
	r := NewRunner(newSource(cfg))
	if err := r.Test(); !errors.Is(err, ErrDisabled) {
		t.Errorf("err %v", err)
	}
}

func TestRunnerRunStopsClean(t *testing.T) {
	src := newSource(baseCfg())
	bus := &fakeBus{}
	r := NewRunner(src)
	r.Open = func(int, uint8) (Bus, error) { return bus, nil }
	r.Tick = 5 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.Run(ctx); close(done) }()
	deadline := time.Now().Add(2 * time.Second)
	for !r.Status().Found && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !r.Status().Found {
		t.Fatal("never found")
	}
	_ = r.Test()
	src.ch <- struct{}{}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not stop")
	}
	w := bus.take()
	if !bytes.Equal(w[len(w)-1], []byte{0x00, 0xae}) || !bus.isClosed() {
		t.Errorf("stop must send display off, last %x", w[len(w)-1])
	}
}

func TestRunnerPanicRecovered(t *testing.T) {
	src := newSource(baseCfg())
	r, _ := stepper(src, func(int, uint8) (Bus, error) { panic("boom") })
	r.safeStep()
	if st := r.Status(); st.Found || st.Error == "" {
		t.Errorf("status %+v", st)
	}
}
