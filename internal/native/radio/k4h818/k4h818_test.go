package k4h818

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strconv"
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
	if el := clk.Now().Sub(start); el < ReplyTimeout || el > ReplyTimeout+readTick {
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
	if r != want || r.RFPower != 8 {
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
	if err != nil || fw != "1.5.13" {
		t.Fatalf("%q %v", fw, err)
	}
	// P does not check the echo of a read (P L451).
	m.echo = func(cmd string) (string, bool) { return "garbled", true }
	if fw, err := s.Firmware(); err != nil || fw != "1.5.13" {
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
	// The RF drive is never sent, whatever the register holds.
	if got := r.Commands(); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
	for _, c := range r.Commands() {
		if strings.HasPrefix(c, "AT+13") || strings.HasPrefix(c, "AT+96") {
			t.Fatalf("sent %q", c)
		}
	}
	r = Registers{TxFreq: 446100, RxFreq: 446100, TxCSSType: 2, RxCSSType: 4, TxDCSCode: 6557239, RxDCSCode: 6557239, RxDCSInverted: 1}
	want = []string{"AT+01,446100", "AT+05,446100", "AT+14,0", "AT+15,0", "AT+45,0", "AT+16,0", "AT+20,2", "AT+21,4", "AT+22,0",
		"AT+24,6557239", "AT+28,6557239", "AT+32,0", "AT+33,1", "AT+40,0", "AT+41,0", "AT+42,0", "AT+43,0", "AT+44,0"}
	if got := r.Commands(); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
}

func TestSettings(t *testing.T) {
	s := DefaultSettings()
	s.RxKHz, s.TxKHz = 146520, 146520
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
		"148.001 MHz":                      func(c *Settings) { c.TxKHz = 148001 },
		"143.999 MHz":                      func(c *Settings) { c.RxKHz = 143999 },
		"squelch 16":                       func(c *Settings) { c.Squelch = 16 },
		"squelch -1":                       func(c *Settings) { c.Squelch = -1 },
		"tone 100.1":                       func(c *Settings) { c.RxTone = "100.1" },
		"DCS 024":                          func(c *Settings) { c.RxTone = "D024N" },
		"STE no tone":                      func(c *Settings) { c.RxTone, c.RxSTE = "", true },
		"volume1 16":                       func(c *Settings) { c.Volume1 = 16 },
		"tx gain 16":                       func(c *Settings) { c.TxGain = 16 },
		"rx tone 69.3 (not supported yet)": func(c *Settings) { c.RxTone = "69.3" },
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

// Only whole kHz: AT+01 and AT+05 take integer kHz and the firmware would
// store anything, so a fraction is refused instead of rounded.
func TestKHzWholeOnly(t *testing.T) {
	for mhz, want := range map[float64]int{146.52: 146520, 446.1: 446100, 223.4: 223400, 147.015: 147015, 144: 144000} {
		if got, err := KHz(mhz); err != nil || got != want {
			t.Errorf("%v: %d, %v", mhz, got, err)
		}
	}
	for _, mhz := range []float64{146.5125, 146.5199, 446.1004, 146.52 + 1e-5} {
		_, err := KHz(mhz)
		if err == nil || !strings.Contains(err.Error(), "whole number of kHz") {
			t.Errorf("%v: %v", mhz, err)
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
	if !res.Programmed || res.Firmware != "1.5.13" || len(res.Mismatch) != 0 || res.ReadBack.RxFreq != 146520 {
		t.Fatalf("%+v", res)
	}
	if m.inSession || m.resets != 2 {
		t.Fatalf("not reset at the end: resets %d", m.resets)
	}
	// Reads first (98, 93), then the programming sequence, then 93 again.
	rx := m.received
	if rx[1] != CmdFirmware || rx[2] != CmdReadConfig || rx[3] != "AT+01,146520" || rx[len(rx)-1] != CmdReadConfig {
		t.Fatalf("sent %q", rx)
	}
	st, err := LoadState(path)
	if err != nil || st.Programmed == nil || !st.Programmed.Settings.Equal(s) || st.Last == nil || st.Last.Firmware != "1.5.13" {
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
	s := testSettings()
	if _, err := Apply(m.config(), &s, "", clk.Now); err != nil {
		t.Fatal(err)
	}
	// Only the squelch differs: a warning, not an error.
	m.keepValues = true
	s.Squelch = 7
	res, err := Apply(m.config(), &s, "", clk.Now)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Mismatch) == 0 || !strings.Contains(strings.Join(res.Mismatch, ";"), "squelch: sent 7, read back 5") {
		t.Fatalf("%q", res.Mismatch)
	}
}

func TestApplyFrequencyReadBackMismatchIsAnError(t *testing.T) {
	m, clk := newModule()
	path := filepath.Join(t.TempDir(), "k4h818.json")
	s := testSettings()
	if _, err := Apply(m.config(), &s, path, clk.Now); err != nil {
		t.Fatal(err)
	}
	// The module echoes every command but keeps its old values.
	m.keepValues = true
	s.RxKHz, s.TxKHz = 147000, 147600
	res, err := Apply(m.config(), &s, path, clk.Now)
	if !errors.Is(err, ErrFrequencyReadBack) || res.Programmed {
		t.Fatalf("err %v, programmed %v", err, res.Programmed)
	}
	if !strings.Contains(Explain(err), "Do not transmit") {
		t.Fatalf("explain %q", Explain(err))
	}
	if m.inSession {
		t.Fatal("not reset")
	}
	if st, _ := LoadState(path); st.Programmed != nil {
		t.Fatal("kept the programmed settings after a frequency mismatch")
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
	if !a.Equal(b) {
		t.Fatal("equal settings differ")
	}
	b.Squelch++
	if a.Equal(b) {
		t.Fatal("different squelch equal")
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

// Item 3: frequencies outside the three bands are refused before anything is
// sent, and the error names the bands.
func TestFrequencyBandsRefusedBeforeSending(t *testing.T) {
	for name, mut := range map[string]func(*Settings){
		"tx 150 MHz":   func(c *Settings) { c.TxKHz = 150000 },
		"tx 147.999+1": func(c *Settings) { c.TxKHz = 148001 },
		"rx 221.999":   func(c *Settings) { c.RxKHz = 221999 },
		"rx 450.001":   func(c *Settings) { c.RxKHz = 450001 },
		"rx 0":         func(c *Settings) { c.RxKHz = 0 },
	} {
		m, clk := newModule()
		s := testSettings()
		mut(&s)
		_, err := Apply(m.config(), &s, "", clk.Now)
		if err == nil || !strings.Contains(err.Error(), "144-148, 222-225 or 420-450 MHz") {
			t.Errorf("%s: err %v", name, err)
		}
		if m.resets != 0 || len(m.received) != 0 {
			t.Errorf("%s: touched the module: %d resets, sent %q", name, m.resets, m.received)
		}
	}
	// A frequency that is not whole kHz cannot be expressed in Settings
	// (kHz are integers); KHz refuses it earlier (TestKHzWholeOnly).
	if r := (Registers{TxFreq: 146520, RxFreq: 146520}); r.Validate() != nil {
		t.Fatal(r.Validate())
	}
}

// Item 2: receive CTCSS only from the table; anything else is "not supported
// yet" and nothing is sent. Transmit CTCSS is as built.
func TestReceiveToneOnlyFromTable(t *testing.T) {
	m, clk := newModule()
	for _, tone := range []string{"69.3", "159.8", "254.1", "100.1", "1"} {
		s := testSettings()
		s.RxTone = tone
		_, err := Apply(m.config(), &s, "", clk.Now)
		if err == nil || !strings.Contains(err.Error(), "not supported yet") {
			t.Errorf("rx %s: %v", tone, err)
		}
	}
	if m.resets != 0 || len(m.received) != 0 {
		t.Fatalf("sent %q after %d resets", m.received, m.resets)
	}
	// Every table tone is accepted on both sides.
	for _, hz := range CTCSSTones() {
		s := testSettings()
		s.RxTone, s.TxTone = strconv.FormatFloat(hz, 'f', 1, 64), strconv.FormatFloat(hz, 'f', 1, 64)
		if err := s.Validate(); err != nil {
			t.Errorf("%v: %v", hz, err)
		}
	}
	// The defence in Program: a register with a tone outside the table is
	// not sent either.
	r := Registers{TxFreq: 146520, RxFreq: 146520, RxCSSType: CSSCTCSS, RxCTCSS: 6930}
	s := connected(t, m)
	n := len(m.received)
	if err := s.Program(r); err == nil || !strings.Contains(err.Error(), "not supported yet") {
		t.Fatalf("err %v", err)
	}
	if len(m.received) != n {
		t.Fatalf("sent %q", m.received[n:])
	}
}

// Item 8: every value is checked before the first command goes out.
func TestRegistersValidate(t *testing.T) {
	ok := Registers{TxFreq: 146520, RxFreq: 146520, Squelch: 15, Volume1: 15, Volume2: 15, TxGain: 15, TxCSSType: CSSDCSSTE, RxCSSType: CSSCTCSSSTE,
		RxCTCSS: 10000, TxDCSCode: 0x640E37, TxDCSInverted: 1}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, mut := range map[string]func(*Registers){
		"squelch 16":    func(r *Registers) { r.Squelch = 16 },
		"squelch -1":    func(r *Registers) { r.Squelch = -1 },
		"volume1 16":    func(r *Registers) { r.Volume1 = 16 },
		"volume2 300":   func(r *Registers) { r.Volume2 = 300 },
		"tx gain 16":    func(r *Registers) { r.TxGain = 16 },
		"type 5":        func(r *Registers) { r.TxCSSType = 5 },
		"type -1":       func(r *Registers) { r.RxCSSType = -1 },
		"flag 2":        func(r *Registers) { r.BypassPreDe = 2 },
		"flag -1":       func(r *Registers) { r.BypassCTCSSHPF = -1 },
		"rssi flag 256": func(r *Registers) { r.BypassRSSILPF = 256 },
		"polarity 2":    func(r *Registers) { r.RxDCSInverted = 2 },
		"dcs too big":   func(r *Registers) { r.TxDCSCode = 0x1000000 },
		"tx 0":          func(r *Registers) { r.TxFreq = 0 },
		"rx 151 MHz":    func(r *Registers) { r.RxFreq = 151000 },
	} {
		r := ok
		mut(&r)
		if err := r.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// Program refuses before sending the first command.
	m, _ := newModule()
	s := connected(t, m)
	n := len(m.received)
	bad := ok
	bad.Squelch = 16
	if err := s.Program(bad); err == nil || len(m.received) != n {
		t.Fatalf("err %v, sent %q", err, m.received[n:])
	}
	// Settings only ever produce 0 and 1 for flags.
	set := testSettings()
	set.Filters = Filters{}
	r, err := set.Registers()
	if err != nil || r.BypassPreDe != 1 || r.BypassRSSILPF != 1 {
		t.Fatalf("%+v %v", r, err)
	}
}

// Items 5 and 8: one command per write, never sent before the previous
// answer was read, and no pause between commands.
func TestOneCommandAtATime(t *testing.T) {
	m, clk := newModule()
	s := testSettings()
	s.RxTone, s.TxTone, s.TxSTE = "D023N", "D023I", true
	start := clk.Now()
	if _, err := Apply(m.config(), &s, "", clk.Now); err != nil {
		t.Fatal(err)
	}
	if m.pipelined != 0 {
		t.Fatalf("pipelined %d commands (or wrote several in one write)", m.pipelined)
	}
	// One write per command: AT+98, AT+93, the programming sequence, AT+93.
	regs, _ := s.Registers()
	want := 3 + len(regs.Commands())
	if m.writes != want {
		t.Fatalf("%d writes, want %d", m.writes, want)
	}
	// Only the two resets and the read ticks take time: with no per-command
	// gap, the whole session is far shorter than 50 ms per command would be.
	resets := 2 * (ResetSettle + ResetPulse)
	if el := clk.Now().Sub(start); el > resets+m.readyDelay+time.Duration(want)*readTick {
		t.Fatalf("session took %v", el)
	}
}

func TestTimingConstants(t *testing.T) {
	if ReadyTimeout < 3*time.Second {
		t.Fatalf("ReadyTimeout %v is shorter than the vendor's 3 s", ReadyTimeout)
	}
	if ResetSettle != 500*time.Millisecond || ResetPulse != 100*time.Millisecond {
		t.Fatalf("reset timing %v %v", ResetSettle, ResetPulse)
	}
}

// Exactly one reset per attempt: on the USB path the open is the first one,
// so the pulses are one fewer than the attempts.
func TestOneResetPerAttempt(t *testing.T) {
	m, _ := newModule()
	// The open's reset never says READY (readyDue stays false).
	cfg := m.config()
	cfg.ResetOnOpen = true
	if _, err := Connect(cfg); err != nil {
		t.Fatal(err)
	}
	// Attempt 1 listened to the open's reset and heard nothing; attempt 2
	// pulsed once.
	if m.resets != 1 {
		t.Fatalf("resets %d, want 1", m.resets)
	}
	m2, _ := newModule()
	m2.silentResets = 2
	if _, err := Connect(m2.config()); err != nil {
		t.Fatal(err)
	}
	if m2.resets != 3 {
		t.Fatalf("resets %d, want one per attempt (3)", m2.resets)
	}
}

func TestParseFirmware(t *testing.T) {
	for in, want := range map[string]string{
		"1.5.13": "1.5.13", "  1.5.11\r": "1.5.11", "V1.5.13": "1.5.13", "K4H818 firmware version 1.5.9 (build 7)": "1.5.9",
		"1.5.13.2": "1.5.13", "fw 2.0.0": "2.0.0",
	} {
		v, ok := ParseFirmware(in)
		if !ok || v.String() != want {
			t.Errorf("%q: %v %v", in, v, ok)
		}
	}
	for _, in := range []string{"", "garbled", "1.5", "V1"} {
		if _, ok := ParseFirmware(in); ok {
			t.Errorf("%q parsed", in)
		}
	}
	for in, tooOld := range map[string]bool{"1.5.10": true, "1.5.9": true, "1.4.20": true, "0.9.99": true, "1.5.11": false, "1.5.12": false, "1.5.13": false, "1.6.0": false, "2.0.0": false} {
		w, err := CheckFirmware(in)
		if (err != nil) != tooOld || w != "" || (tooOld && !errors.Is(err, ErrFirmwareTooOld)) {
			t.Errorf("%q: %q %v", in, w, err)
		}
	}
	_, err := CheckFirmware("1.5.10")
	if !strings.Contains(err.Error(), "update the firmware (ask Kits4Hams)") || !strings.Contains(err.Error(), "1.5.11") {
		t.Fatalf("text %q", err)
	}
	if w, err := CheckFirmware("hello"); err != nil || !strings.Contains(w, "could not read the firmware version") {
		t.Fatalf("%q %v", w, err)
	}
}

// Item 6: an old firmware stops the session before anything is written, and
// the module is reset back into service.
func TestOldFirmwareStopsBeforeProgramming(t *testing.T) {
	m, clk := newModule()
	m.fw = "1.5.10"
	s := testSettings()
	path := filepath.Join(t.TempDir(), "k4h818.json")
	_, err := Apply(m.config(), &s, path, clk.Now)
	if !errors.Is(err, ErrFirmwareTooOld) || !strings.Contains(Explain(err), "update the firmware (ask Kits4Hams)") {
		t.Fatalf("err %v", err)
	}
	for _, c := range m.received {
		if strings.HasPrefix(c, "AT+01") || strings.HasPrefix(c, "AT+05") {
			t.Fatalf("programmed an old firmware: %q", m.received)
		}
	}
	if m.inSession {
		t.Fatal("left in setup mode")
	}
	// A read-only session refuses it too.
	if _, err := Apply(m.config(), nil, "", clk.Now); !errors.Is(err, ErrFirmwareTooOld) {
		t.Fatalf("read: %v", err)
	}
}

// An AT+98 reply with no version in it is a warning, and the session goes on.
func TestUnreadableFirmwareWarns(t *testing.T) {
	m, clk := newModule()
	m.fw = "hello"
	s := testSettings()
	res, err := Apply(m.config(), &s, "", clk.Now)
	if err != nil || !res.Programmed {
		t.Fatalf("%+v %v", res, err)
	}
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "could not read the firmware version") {
		t.Fatalf("warnings %q", res.Warnings)
	}
	// A reply with text around the number is read.
	m.fw = "K4H818 V1.5.13 2026"
	if res, err = Apply(m.config(), &s, "", clk.Now); err != nil || len(res.Warnings) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
}

// The session never sends AT+13 or AT+96, and the RF drive is not in the
// JSON of a result.
func TestNeverSendsRFDriveOrErase(t *testing.T) {
	m, clk := newModule()
	s := testSettings()
	res, err := Apply(m.config(), &s, "", clk.Now)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range m.received {
		if strings.HasPrefix(c, "AT+13") || strings.HasPrefix(c, "AT+96") {
			t.Fatalf("sent %q", c)
		}
	}
	if m.regs.RFPower != 15 {
		t.Fatalf("the module's RF drive changed to %d", m.regs.RFPower)
	}
	b, _ := json.Marshal(res)
	if strings.Contains(strings.ToLower(string(b)), "rfpower") || strings.Contains(strings.ToLower(string(b)), "rfdrive") {
		t.Fatalf("RF drive in the result: %s", b)
	}
}

// Exactly one reset per attempt: never a port open (USB) and a GPIO pulse
// together.
func TestCheckResetForPort(t *testing.T) {
	for _, c := range []struct {
		method, path string
		bad          bool
	}{
		{ResetDTR, "/dev/ttyUSB0", false}, {ResetGPIO19, "/dev/ttyAMA0", false}, {ResetGPIO19, "/dev/serial0", false},
		{ResetGPIO19, "/dev/ttyUSB0", true}, {ResetGPIO19, "/dev/ttyACM0", true}, {ResetDTR, "/dev/ttyAMA0", true}, {ResetDTR, "/dev/ttyS0", true},
	} {
		if err := CheckResetForPort(c.method, c.path); (err != nil) != c.bad {
			t.Errorf("%s %s: %v", c.method, c.path, err)
		}
	}
}
