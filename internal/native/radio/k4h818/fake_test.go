package k4h818

import (
	"bytes"
	"strings"
	"time"
)

// fakeClock moves only when something sleeps or a read times out.
type fakeClock struct{ t time.Time }

func (c *fakeClock) Now() time.Time        { return c.t }
func (c *fakeClock) Sleep(d time.Duration) { c.t = c.t.Add(d) }

// readTick is how long an idle fake read takes (the real port's VTIME).
const readTick = 100 * time.Millisecond

// windowLen is the firmware's wait for AT+K4H818CONNECT after K4H818READY
// (prog info p. 1).
const windowLen = 500 * time.Millisecond

// fakeModule plays the K4H818 firmware on the other end of a serial port, as
// P expects it to behave.
type fakeModule struct {
	clk *fakeClock

	// readyDelay is the boot time from a reset to K4H818READY.
	readyDelay time.Duration
	// silentResets is how many resets (from the first) boot without
	// sending K4H818READY at all.
	silentResets int
	// deafResets is how many resets ignore AT+K4H818CONNECT (the window
	// was missed).
	deafResets int
	// ackText replaces COMMOK when set.
	ackText string
	// readyText replaces the ready line (to inject NUL bytes).
	readyText string
	// echo, when set, returns the echo for a command ("" sends nothing).
	echo func(cmd string) (string, bool)
	// failFreq answers AT+01 with FAIL.
	failFreq bool
	// silentOn names a command the module does not answer at all.
	silentOn string
	// short93 replaces the AT+93 data line.
	data93 string
	// keepValues stops the module from storing written values (the
	// read-back then differs).
	keepValues bool

	regs Registers
	fw   string

	// writes counts the Write calls in a session, and pipelined the
	// commands that arrived while the module still had a reply to send,
	// that is, before the host had read the previous answer.
	writes    int
	pipelined int

	resets    int
	readyAt   time.Time
	readyDue  bool
	readySent time.Time
	inSession bool
	out       []byte
	in        []byte
	received  []string
}

func newFakeModule(clk *fakeClock) *fakeModule {
	return &fakeModule{clk: clk, readyDelay: 300 * time.Millisecond, fw: "1.5.13",
		regs: Registers{TxFreq: 435000, RxFreq: 435000, TxCTCSS: 10000, RxCTCSS: 10000, RFPower: 15,
			Volume1: 12, Volume2: 13, Squelch: 5, TxCSSType: 1, RxCSSType: 1, TxGain: 11}}
}

// Reset is the reset line: the session ends and the module boots.
func (m *fakeModule) Reset() error {
	m.clk.Sleep(ResetSettle + ResetPulse)
	m.resets++
	m.inSession = false
	m.out = nil
	m.readyDue = m.resets > m.silentResets
	m.readyAt = m.clk.Now().Add(m.readyDelay)
	return nil
}

// FlushInput drops what the host has not read.
func (m *fakeModule) FlushInput() error { m.out = nil; return nil }

func (m *fakeModule) Read(b []byte) (int, error) {
	if m.readyDue && !m.clk.Now().Before(m.readyAt) {
		m.readyDue = false
		m.readySent = m.clk.Now()
		r := m.readyText
		if r == "" {
			r = ReadyLine + "\r\n"
		}
		m.out = append(m.out, r...)
	}
	if len(m.out) == 0 {
		m.clk.Sleep(readTick)
		return 0, ErrReadTimeout
	}
	n := copy(b, m.out)
	m.out = m.out[n:]
	return n, nil
}

func (m *fakeModule) Write(b []byte) (int, error) {
	if m.inSession {
		m.writes++
		if len(m.out) > 0 {
			m.pipelined++
		}
		if bytes.Count(b, []byte("\n")) != 1 || b[len(b)-1] != '\n' {
			m.pipelined += 1000 // not one command in one write
		}
	}
	m.in = append(m.in, b...)
	for {
		i := bytes.IndexByte(m.in, '\n')
		if i < 0 {
			break
		}
		line := strings.TrimRight(string(m.in[:i]), "\r")
		m.in = m.in[i+1:]
		m.received = append(m.received, line)
		m.handle(line)
	}
	return len(b), nil
}

func (m *fakeModule) say(lines ...string) {
	for _, l := range lines {
		m.out = append(m.out, l+"\r\n"...)
	}
}

func (m *fakeModule) handle(line string) {
	if !m.inSession {
		if line == ConnectCommand && !m.readySent.IsZero() && m.clk.Now().Sub(m.readySent) <= windowLen && m.resets > m.deafResets {
			m.inSession = true
			if m.ackText != "" {
				m.say(m.ackText)
			} else {
				m.say(ConnectAck)
			}
		}
		return
	}
	if m.silentOn != "" && strings.HasPrefix(line, m.silentOn) {
		return
	}
	echo, ok := line, true
	if m.echo != nil {
		echo, ok = m.echo(line)
	}
	if ok {
		m.say(echo)
	}
	code, val, _ := strings.Cut(line, ",")
	switch code + "," {
	case CmdReadConfig:
		if m.data93 != "" {
			m.say(m.data93)
		} else {
			m.say(m.regs.String())
		}
		return
	case CmdFirmware:
		m.say(m.fw)
		return
	}
	n := 0
	for _, c := range val {
		n = n*10 + int(c-'0')
	}
	if code == CmdTxFreq {
		if m.failFreq {
			m.say("FAIL")
			return
		}
		m.say("OK")
	}
	if m.keepValues {
		return
	}
	set := map[string]*int{CmdTxFreq: &m.regs.TxFreq, CmdRxFreq: &m.regs.RxFreq, CmdTxCTCSS: &m.regs.TxCTCSS,
		CmdRxCTCSS: &m.regs.RxCTCSS, CmdVolume1: &m.regs.Volume1,
		CmdVolume2: &m.regs.Volume2, CmdSquelch: &m.regs.Squelch, CmdTxCSSType: &m.regs.TxCSSType,
		CmdRxCSSType: &m.regs.RxCSSType, CmdBypassRSSI: &m.regs.BypassRSSILPF, CmdTxDCSCode: &m.regs.TxDCSCode,
		CmdRxDCSCode: &m.regs.RxDCSCode, CmdTxDCSInvert: &m.regs.TxDCSInverted, CmdRxDCSInvert: &m.regs.RxDCSInverted,
		CmdBypassPreDe: &m.regs.BypassPreDe, CmdBypassVHPF: &m.regs.BypassVoiceHPF, CmdBypassVLPF: &m.regs.BypassVoiceLPF,
		CmdBypassCSSLPF: &m.regs.BypassCTCSSLPF, CmdBypassCSSHPF: &m.regs.BypassCTCSSHPF, CmdTxGain: &m.regs.TxGain}
	if p := set[code]; p != nil {
		*p = n
	}
}

// config is a Connect config on m.
func (m *fakeModule) config() Config {
	return Config{Port: m, Reset: m, Clock: m.clk}
}
