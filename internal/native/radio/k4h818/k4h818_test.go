package k4h818

import (
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func newModule() (*fakeModule, *fakeClock) {
	clk := &fakeClock{t: time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)}
	return newFakeModule(clk), clk
}

func TestConnectHandshake(t *testing.T) {
	m, _ := newModule()
	s, err := Connect(m.config())
	if err != nil {
		t.Fatal(err)
	}
	if m.resets != 1 || !m.inSession {
		t.Fatalf("resets %d, in session %v", m.resets, m.inSession)
	}
	if got := m.received; len(got) != 1 || got[0] != ConnectCommand {
		t.Fatalf("sent %q", got)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if m.resets != 2 || m.inSession {
		t.Fatalf("Close did not reset: resets %d, in session %v", m.resets, m.inSession)
	}
	if err := s.Close(); err != nil || m.resets != 2 {
		t.Fatalf("second Close: %v, resets %d", err, m.resets)
	}
}

// The CONNECT line ends in a bare LF (P L302); commands end in CR LF.
func TestLineEndings(t *testing.T) {
	m, _ := newModule()
	var raw []string
	port := &recordPort{fakeModule: m, raw: &raw}
	cfg := m.config()
	cfg.Port = port
	s, err := Connect(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Exec("AT+16,5"); err != nil {
		t.Fatal(err)
	}
	if raw[0] != ConnectCommand+"\n" || raw[1] != "AT+16,5\r\n" {
		t.Fatalf("wrote %q", raw)
	}
}

type recordPort struct {
	*fakeModule
	raw *[]string
}

func (p *recordPort) Write(b []byte) (int, error) {
	*p.raw = append(*p.raw, string(b))
	return p.fakeModule.Write(b)
}

// On the DTR path the port open was the reset: the first attempt only
// listens.
func TestConnectResetOnOpen(t *testing.T) {
	m, _ := newModule()
	m.readyDue, m.readyAt = true, m.clk.Now().Add(200*time.Millisecond) // the open's reset
	m.deafResets = -1                                                   // that boot listens too
	cfg := m.config()
	cfg.ResetOnOpen = true
	if _, err := Connect(cfg); err != nil {
		t.Fatal(err)
	}
	if m.resets != 0 {
		t.Fatalf("pulsed the reset %d times; the open was the reset", m.resets)
	}
}

func TestConnectStripsNUL(t *testing.T) {
	m, _ := newModule()
	m.readyText = "K\x004H818READY\r\n" // seen on real hardware (P L286-L293)
	if _, err := Connect(m.config()); err != nil {
		t.Fatal(err)
	}
}

func TestConnectIgnoresNoise(t *testing.T) {
	m, _ := newModule()
	m.readyText = "\xff\xfe garbage\r\n\r\n" + ReadyLine + "\r\n"
	if _, err := Connect(m.config()); err != nil {
		t.Fatal(err)
	}
}

// A reset whose K4H818READY never comes (or comes before the host listens)
// is retried with a fresh reset.
func TestConnectMissedReadyRetries(t *testing.T) {
	m, _ := newModule()
	m.silentResets = 1
	var logs []string
	cfg := m.config()
	cfg.Log = func(f string, a ...any) { logs = append(logs, f) }
	if _, err := Connect(cfg); err != nil {
		t.Fatal(err)
	}
	if m.resets != 2 {
		t.Fatalf("resets %d, want 2", m.resets)
	}
	if len(logs) == 0 {
		t.Fatal("the failed attempt was not logged")
	}
}

// The module ignored the CONNECT (window missed): no COMMOK, retried.
func TestConnectMissedWindowRetries(t *testing.T) {
	m, _ := newModule()
	m.deafResets = 2
	if _, err := Connect(m.config()); err != nil {
		t.Fatal(err)
	}
	if m.resets != 3 {
		t.Fatalf("resets %d, want 3", m.resets)
	}
}

func TestConnectGivesUp(t *testing.T) {
	m, clk := newModule()
	m.silentResets = 100
	start := clk.Now()
	_, err := Connect(m.config())
	var ce *ConnectError
	if !errors.As(err, &ce) || ce.Attempts != ConnectAttempts || !errors.Is(err, ErrNoReady) {
		t.Fatalf("err %v", err)
	}
	// One reset per attempt, then one more so the module runs as a radio.
	if m.resets != ConnectAttempts+1 {
		t.Fatalf("resets %d", m.resets)
	}
	if el := clk.Now().Sub(start); el < ConnectAttempts*ReadyTimeout {
		t.Fatalf("gave up after %v, before %d listen timeouts", el, ConnectAttempts)
	}
	if !strings.Contains(Explain(err), "serial port") {
		t.Fatalf("explain %q", Explain(err))
	}
}

func TestConnectWrongAck(t *testing.T) {
	m, _ := newModule()
	m.ackText = "ERROR"
	_, err := Connect(m.config())
	if !errors.Is(err, ErrNoConnectAck) || !strings.Contains(err.Error(), `"ERROR"`) {
		t.Fatalf("err %v", err)
	}
}

func connected(t *testing.T, m *fakeModule) *Session {
	t.Helper()
	s, err := Connect(m.config())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestExecEchoMismatch(t *testing.T) {
	m, _ := newModule()
	m.echo = func(cmd string) (string, bool) {
		if cmd == "AT+16,5" {
			return "AT+16,4", true
		}
		return cmd, true
	}
	s := connected(t, m)
	err := s.Exec("AT+16,5")
	var ee *EchoError
	if !errors.As(err, &ee) || ee.Command != "AT+16,5" || ee.Got != "AT+16,4" {
		t.Fatalf("err %v", err)
	}
	if !strings.Contains(err.Error(), "did not confirm AT+16,5") {
		t.Fatalf("text %q", err)
	}
}

func TestExecTimeout(t *testing.T) {
	m, clk := newModule()
	m.silentOn = "AT+16"
	s := connected(t, m)
	start := clk.Now()
	err := s.Exec("AT+16,5")
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("err %v", err)
	}
	if el := clk.Now().Sub(start); el < CommandGap+ReplyTimeout || el > CommandGap+ReplyTimeout+readTick {
		t.Fatalf("waited %v", el)
	}
}

func TestExecFrequency(t *testing.T) {
	m, _ := newModule()
	s := connected(t, m)
	if err := s.ExecFrequency("AT+01,146520"); err != nil {
		t.Fatal(err)
	}
	m.failFreq = true
	if err := s.ExecFrequency("AT+01,146520"); !errors.Is(err, ErrFrequencyRejected) {
		t.Fatalf("err %v", err)
	}
}

func TestClosedSession(t *testing.T) {
	m, _ := newModule()
	s := connected(t, m)
	s.Close()
	if err := s.Exec("AT+16,5"); !errors.Is(err, ErrClosed) {
		t.Fatalf("err %v", err)
	}
}

// Examples shaped as P's readConfig parses them (P L453-L483).
func TestParseRegisters(t *testing.T) {
	r, err := ParseRegisters("146520,146520,10000,10000,8,12,13,5,1,1,0,0,0,0,0,0,0,0,0,0,11")
	if err != nil {
		t.Fatal(err)
	}
	want := Registers{TxFreq: 146520, RxFreq: 146520, TxCTCSS: 10000, RxCTCSS: 10000, RFPower: 8, Volume1: 12, Volume2: 13,
		Squelch: 5, TxCSSType: 1, RxCSSType: 1, TxGain: 11}
	if r != want {
		t.Fatalf("got %+v", r)
	}
	// DCS both ways, inverted on receive, STE on transmit, two filters bypassed.
	r, err = ParseRegisters("446100,441100,0,0,9,15,15,3,4,2,1,6557239,5508971,0,1,1,0,0,0,1,7\r\n")
	if err != nil {
		t.Fatal(err)
	}
	if r.TxCSSType != CSSDCSSTE || r.TxDCSCode != 0x640E37 || r.RxDCSCode != 0x540F6B || r.RxDCSInverted != 1 ||
		r.BypassRSSILPF != 1 || r.BypassPreDe != 1 || r.BypassCTCSSHPF != 1 || r.TxGain != 7 {
		t.Fatalf("got %+v", r)
	}
	d := Decode(r)
	if d.TxTone != "D023N" || !d.TxSTE || d.RxTone != "D025I" || d.RxSTE || d.Filters.Emphasis || !d.Filters.VoiceHighPass {
		t.Fatalf("decoded %+v", d)
	}
	// Extra fields are ignored, as P does.
	if _, err := ParseRegisters(want.String() + ",99,98"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "146520,146520,10000", "146520,146520,10000,10000,8,12,13,5,1,1,0,0,0,0,0,0,0,0,0,0,x"} {
		if _, err := ParseRegisters(bad); !errors.Is(err, ErrShortReply) {
			t.Errorf("%q: err %v", bad, err)
		}
	}
}

func TestReadRegistersAndFirmware(t *testing.T) {
	m, _ := newModule()
	s := connected(t, m)
	r, err := s.ReadRegisters()
	if err != nil || r != m.regs {
		t.Fatalf("%+v %v", r, err)
	}
	fw, err := s.Firmware()
	if err != nil || fw != "1.5.19" {
		t.Fatalf("%q %v", fw, err)
	}
	// P does not check the echo of a read (P L451).
	m.echo = func(cmd string) (string, bool) { return "garbled", true }
	if fw, err := s.Firmware(); err != nil || fw != "1.5.19" {
		t.Fatalf("%q %v", fw, err)
	}
	m.echo = nil
	m.data93 = "435000,435000,10000"
	if _, err := s.ReadRegisters(); !errors.Is(err, ErrShortReply) {
		t.Fatalf("err %v", err)
	}
}

func TestCommandsOrder(t *testing.T) {
	r := Registers{TxFreq: 146520, RxFreq: 146520, TxCTCSS: 10000, RxCTCSS: 10000, Volume1: 12, Volume2: 13,
		Squelch: 5, TxCSSType: 1, RxCSSType: 3, TxGain: 11, RFPower: 9}
	want := []string{"AT+01,146520", "AT+05,146520", "AT+09,10000", "AT+11,10000", "AT+14,12", "AT+15,13", "AT+45,11",
		"AT+16,5", "AT+20,1", "AT+21,3", "AT+22,0", "AT+40,0", "AT+41,0", "AT+42,0", "AT+43,0", "AT+44,0"}
	if got := r.Commands(false); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
	got := r.Commands(true)
	if got[7] != "AT+13,9" {
		t.Fatalf("AT+13 not after AT+45: %q", got)
	}
	r = Registers{TxFreq: 446100, RxFreq: 446100, TxCSSType: 2, RxCSSType: 4, TxDCSCode: 6557239, RxDCSCode: 6557239, RxDCSInverted: 1}
	want = []string{"AT+01,446100", "AT+05,446100", "AT+14,0", "AT+15,0", "AT+45,0", "AT+16,0", "AT+20,2", "AT+21,4", "AT+22,0",
		"AT+24,6557239", "AT+28,6557239", "AT+32,0", "AT+33,1", "AT+40,0", "AT+41,0", "AT+42,0", "AT+43,0", "AT+44,0"}
	if got := r.Commands(false); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
}

func TestSettings(t *testing.T) {
	s := DefaultSettings()
	s.RxKHz, s.TxKHz = KHz(146.52), KHz(146.52)
	s.RxTone, s.TxTone = "100.0", "D023I"
	s.TxSTE = true
	r, err := s.Registers()
	if err != nil {
		t.Fatal(err)
	}
	if r.RxFreq != 146520 || r.RxCSSType != CSSCTCSS || r.RxCTCSS != 10000 || r.TxCSSType != CSSDCSSTE ||
		r.TxDCSCode != 0x640E37 || r.TxDCSInverted != 1 || r.Volume1 != 12 || r.Volume2 != 13 || r.TxGain != 11 || r.Squelch != 5 {
		t.Fatalf("%+v", r)
	}
	if got := Decode(r); got.RxTone != "100.0" || got.TxTone != "D023I" || !got.TxSTE || got.Filters != AllFilters() {
		t.Fatalf("decode %+v", got)
	}
	ok := func(mut func(*Settings)) error {
		c := s
		mut(&c)
		return c.Validate()
	}
	for _, khz := range []int{144000, 148000, 222000, 225000, 420000, 450000} {
		if err := ok(func(c *Settings) { c.RxKHz, c.TxKHz = khz, khz }); err != nil {
			t.Errorf("%d: %v", khz, err)
		}
	}
	bad := map[string]func(*Settings){
		"148.001 MHz": func(c *Settings) { c.TxKHz = 148001 },
		"143.999 MHz": func(c *Settings) { c.RxKHz = 143999 },
		"squelch 16":  func(c *Settings) { c.Squelch = 16 },
		"squelch -1":  func(c *Settings) { c.Squelch = -1 },
		"tone 100.1":  func(c *Settings) { c.RxTone = "100.1" },
		"DCS 024":     func(c *Settings) { c.RxTone = "D024N" },
		"STE no tone": func(c *Settings) { c.RxTone, c.RxSTE = "", true },
		"volume1 16":  func(c *Settings) { c.Volume1 = 16 },
		"tx gain 16":  func(c *Settings) { c.TxGain = 16 },
		"rf drive 16": func(c *Settings) { v := 16; c.RFDrive = &v },
	}
	for name, mut := range bad {
		if err := ok(mut); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if err := ok(func(c *Settings) { c.Squelch = 15 }); err != nil {
		t.Errorf("squelch 15 (P allows 0-15): %v", err)
	}
}

func TestVolumeTable(t *testing.T) {
	v1, v2, ok := VolumeLevel(30)
	if !ok || v1 != 12 || v2 != 13 {
		t.Fatalf("30: %d %d", v1, v2)
	}
	for i := 0; i <= MaxVolume; i++ {
		a, b, _ := VolumeLevel(i)
		if VolumeIndex(a, b) != i {
			t.Fatalf("%d is not unique", i)
		}
	}
	if VolumeIndex(0, 0) != -1 {
		t.Fatal("0,0 found")
	}
	if _, _, ok := VolumeLevel(40); ok {
		t.Fatal("40 accepted")
	}
	if len(CTCSSTones()) != 38 || len(DCSCodes()) != 83 || len(dcsNormal) != 83 {
		t.Fatal("table sizes")
	}
}

func TestKHzRounds(t *testing.T) {
	for mhz, want := range map[float64]int{146.52: 146520, 446.1: 446100, 223.4: 223400, 146.5199: 146520} {
		if got := KHz(mhz); got != want {
			t.Errorf("%v: %d", mhz, got)
		}
	}
}

func testSettings() Settings {
	s := DefaultSettings()
	s.RxKHz, s.TxKHz = 146520, 146520
	s.RxTone, s.TxTone = "100.0", "100.0"
	return s
}

func TestApplyProgramsAndSaves(t *testing.T) {
	m, clk := newModule()
	path := filepath.Join(t.TempDir(), "k4h818.json")
	s := testSettings()
	res, err := Apply(m.config(), &s, path, clk.Now)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Programmed || res.Firmware != "1.5.19" || len(res.Mismatch) != 0 || res.ReadBack.RxFreq != 146520 {
		t.Fatalf("%+v", res)
	}
	if m.inSession || m.resets != 2 {
		t.Fatalf("not reset at the end: resets %d", m.resets)
	}
	// Reads first (93, 98), then the programming sequence, then 93 again.
	rx := m.received
	if rx[1] != CmdReadConfig || rx[2] != CmdFirmware || rx[3] != "AT+01,146520" || rx[len(rx)-1] != CmdReadConfig {
		t.Fatalf("sent %q", rx)
	}
	st, err := LoadState(path)
	if err != nil || st.Programmed == nil || !st.Programmed.Settings.Equal(s) || st.Last == nil || st.Last.Firmware != "1.5.19" {
		t.Fatalf("%+v %v", st, err)
	}
	// A read-only session keeps the record of what was programmed.
	if _, err := Apply(m.config(), nil, path, clk.Now); err != nil {
		t.Fatal(err)
	}
	if st, _ := LoadState(path); st.Programmed == nil {
		t.Fatal("a read cleared the programmed settings")
	}
	// A failed programming session resets the module and forgets them.
	m.failFreq = true
	if _, err := Apply(m.config(), &s, path, clk.Now); !errors.Is(err, ErrFrequencyRejected) {
		t.Fatalf("err %v", err)
	}
	if m.inSession {
		t.Fatal("left in setup mode after a failure")
	}
	if st, _ := LoadState(path); st.Programmed != nil {
		t.Fatal("a failed session kept the programmed settings")
	}
}

func TestApplyEchoMismatchStopsAndResets(t *testing.T) {
	m, clk := newModule()
	m.echo = func(cmd string) (string, bool) {
		if strings.HasPrefix(cmd, CmdSquelch) {
			return "", false
		}
		return cmd, true
	}
	s := testSettings()
	_, err := Apply(m.config(), &s, "", clk.Now)
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("err %v", err)
	}
	for _, c := range m.received {
		if strings.HasPrefix(c, CmdTxCSSType) {
			t.Fatal("kept sending after a failed command")
		}
	}
	if m.inSession {
		t.Fatal("not reset")
	}
}

func TestApplyReportsMismatch(t *testing.T) {
	m, clk := newModule()
	m.keepValues = true
	s := testSettings()
	s.Squelch = 7
	res, err := Apply(m.config(), &s, "", clk.Now)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Mismatch) == 0 || !strings.Contains(strings.Join(res.Mismatch, ";"), "squelch: sent 7, read back 5") {
		t.Fatalf("%q", res.Mismatch)
	}
}

func TestApplyRejectsBadSettingsBeforeTouchingTheModule(t *testing.T) {
	m, clk := newModule()
	s := testSettings()
	s.RxKHz = 100000
	if _, err := Apply(m.config(), &s, "", clk.Now); err == nil {
		t.Fatal("accepted")
	}
	if m.resets != 0 {
		t.Fatal("touched the module")
	}
}

func TestSettingsEqual(t *testing.T) {
	a, b := testSettings(), testSettings()
	x, y := 9, 9
	a.RFDrive, b.RFDrive = &x, &y
	if !a.Equal(b) {
		t.Fatal("equal drive differs")
	}
	b.RFDrive = nil
	if a.Equal(b) {
		t.Fatal("nil drive equal")
	}
}

func TestResolveReset(t *testing.T) {
	for _, c := range []struct{ method, path, want string }{
		{"", "/dev/ttyUSB0", ResetDTR},
		{ResetAuto, "/dev/ttyAMA0", ResetGPIO19},
		{ResetAuto, "/dev/ttyS0", ResetGPIO19},
		{ResetAuto, "/dev/serial0", ResetGPIO19},
		{ResetDTR, "/dev/ttyAMA0", ResetDTR},
		{ResetGPIO19, "/dev/ttyUSB0", ResetGPIO19},
	} {
		if got := ResolveReset(c.method, c.path); got != c.want {
			t.Errorf("%q %q: %q", c.method, c.path, got)
		}
	}
	if CheckResetMethod("rts") == nil || CheckResetMethod("") != nil {
		t.Error("CheckResetMethod")
	}
}
