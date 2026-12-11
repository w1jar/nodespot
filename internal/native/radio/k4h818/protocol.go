package k4h818

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

// Timing and retries. The vendor values are cited; the rest are nodespot's
// choices, recorded in docs/K4H818.md.
const (
	// ReadyTimeout is how long the host listens for K4H818READY after a
	// reset (P L135 CONNECT_LISTEN_TIMEOUT, 3.0 s). The firmware prints it
	// 500 ms after the reset plus the bootloader time, so this must not be
	// shorter than 3 s (docs/K4H818.md section 8, question 3).
	ReadyTimeout = 3 * time.Second
	// ConnectAckTimeout is how long the host waits for COMMOK after
	// AT+K4H818CONNECT (P L305, 1.0 s).
	ConnectAckTimeout = 1 * time.Second
	// ReplyTimeout is how long one reply line may take (P L892, the pyserial
	// timeout=1 that bounds every readline).
	ReplyTimeout = 1 * time.Second
	// ResetSettle is how long the reset line is held high before the
	// falling edge (P L164, L222: 0.5 s "let the 0.1uF capacitor settle").
	ResetSettle = 500 * time.Millisecond
	// ResetPulse is how long the reset line is held low (P L166, L224: 0.1 s).
	ResetPulse = 100 * time.Millisecond
	// ConnectAttempts is how many resets [Connect] tries before giving up.
	// P tries once (P L937); nodespot retries because the 500 ms window is
	// easy to miss (the author hit it, P L242-L262).
	ConnectAttempts = 3
	// ResetGPIO is the BCM GPIO of the module's reset on the PiHat (P L133).
	ResetGPIO = 19
)

// Protocol strings.
const (
	// ReadyLine is what the firmware prints once after a reset (P L301).
	ReadyLine = "K4H818READY"
	// ConnectCommand asks for a configuration session (P L937). It is sent
	// with a bare LF (P L302), unlike the commands, which end in CR LF
	// (P L38 CRLF, L345).
	ConnectCommand = "AT+K4H818CONNECT"
	// ConnectAck is the module's answer to ConnectCommand (P L310).
	ConnectAck = "COMMOK"
)

// Errors. Each reads as a sentence an operator can act on; [Explain] adds
// what to try.
var (
	// ErrNoReady means no K4H818READY arrived after a reset.
	ErrNoReady = errors.New("the K4H818 did not announce itself after a reset (no K4H818READY)")
	// ErrNoConnectAck means the module did not accept the setup session.
	ErrNoConnectAck = errors.New("the K4H818 did not accept the setup session (no COMMOK)")
	// ErrTimeout means a command got no reply in time.
	ErrTimeout = errors.New("the K4H818 did not answer in time")
	// ErrFrequencyRejected means AT+01 was answered FAIL: the transmit
	// frequency is outside 144-148, 222-225 and 420-450 MHz (P L351-L354,
	// L543-L547; the vendor, section 8, question 9). nodespot checks the
	// bands before sending, so this is the module disagreeing with us.
	ErrFrequencyRejected = errors.New("the K4H818 refused the transmit frequency: it must be in 144-148, 222-225 or 420-450 MHz")
	// ErrFrequencyReadBack means the module read back a different transmit
	// or receive frequency from the one just sent.
	ErrFrequencyReadBack = errors.New("the K4H818 did not take the frequency")
	// ErrShortReply means AT+93 returned fewer than 21 fields (P L456-L461).
	ErrShortReply = errors.New("the K4H818's settings reply was incomplete")
	// ErrFirmwareTooOld means AT+98 reported a version below MinFirmware.
	ErrFirmwareTooOld = errors.New("the K4H818 firmware is too old")
	// ErrClosed means the session was already closed.
	ErrClosed = errors.New("the K4H818 setup session is closed")
)

// EchoError is a command whose echo did not match (P L540, L550, ...: every
// command is checked with response != command).
type EchoError struct {
	Command string
	Got     string
}

func (e *EchoError) Error() string {
	if e.Got == "" {
		return fmt.Sprintf("the K4H818 did not confirm %s (empty reply)", e.Command)
	}
	return fmt.Sprintf("the K4H818 did not confirm %s (it answered %q)", e.Command, e.Got)
}

// ConnectError is a failed [Connect], after every attempt.
type ConnectError struct {
	Attempts int
	Err      error // the last attempt's error
}

func (e *ConnectError) Error() string {
	return fmt.Sprintf("%v, after %d tries", e.Err, e.Attempts)
}

func (e *ConnectError) Unwrap() error { return e.Err }

// Resetter pulses the module's reset line.
type Resetter interface {
	Reset() error
}

// ResetFunc adapts a function to [Resetter].
type ResetFunc func() error

// Reset calls f.
func (f ResetFunc) Reset() error { return f() }

// InputFlusher is implemented by a port that can discard what it received
// (pyserial reset_input_buffer, P L273).
type InputFlusher interface {
	FlushInput() error
}

// Clock is the time source; tests use a fake one.
type Clock interface {
	Now() time.Time
	Sleep(d time.Duration)
}

type realClock struct{}

func (realClock) Now() time.Time        { return time.Now() }
func (realClock) Sleep(d time.Duration) { time.Sleep(d) }

// RealClock is the system clock.
var RealClock Clock = realClock{}

// ErrReadTimeout is what a port's Read returns when nothing arrived within
// its own short read timeout. A Read returning (0, nil) means the same.
var ErrReadTimeout = errors.New("k4h818: read timeout")

// Config is what [Connect] needs.
type Config struct {
	// Port is the serial port, 9600 8N1. Its Read must return within a short
	// time (100 ms) when nothing arrives, with (0, nil) or ErrReadTimeout.
	Port io.ReadWriter
	// Reset pulses the module's reset (DTR or GPIO 19). Required.
	Reset Resetter
	// ResetOnOpen says the port was opened just now and the open itself
	// reset the module (the USB adapter's DTR, P L242-L266): the first
	// attempt then only listens, without another pulse.
	ResetOnOpen bool
	// Clock defaults to the system clock.
	Clock Clock
	// Attempts defaults to ConnectAttempts.
	Attempts int
	// Log, when set, gets a line per protocol step.
	Log func(format string, args ...any)
}

// Session is an open configuration session. Close it: that resets the
// module back into normal operation.
type Session struct {
	cfg    Config
	buf    []byte
	closed bool
}

// Connect resets the module and opens a configuration session (P L228-L320
// connectAndListen). A missed window is retried with a fresh reset, up to
// cfg.Attempts times. When every attempt fails it resets the module once
// more, so a module that took the session without the host seeing COMMOK is
// not left in setup mode, and returns a [ConnectError].
func Connect(cfg Config) (*Session, error) {
	if cfg.Port == nil || cfg.Reset == nil {
		return nil, errors.New("k4h818: Connect needs a port and a reset")
	}
	if cfg.Clock == nil {
		cfg.Clock = RealClock
	}
	if cfg.Attempts <= 0 {
		cfg.Attempts = ConnectAttempts
	}
	s := &Session{cfg: cfg}
	var last error
	for i := 0; i < cfg.Attempts; i++ {
		if i > 0 || !cfg.ResetOnOpen {
			// P L271: the GPIO path resets explicitly; on the DTR path only
			// the first attempt relies on the open (P L264-L266).
			if err := cfg.Reset.Reset(); err != nil {
				return nil, fmt.Errorf("resetting the K4H818: %w", err)
			}
		}
		s.flush()
		last = s.handshake()
		if last == nil {
			return s, nil
		}
		s.logf("attempt %d of %d: %v", i+1, cfg.Attempts, last)
	}
	// Leave the module running as a radio (P L704-L714 resets on every exit
	// path of a session; here the session may or may not have started).
	_ = cfg.Reset.Reset()
	s.closed = true
	return nil, &ConnectError{Attempts: cfg.Attempts, Err: last}
}

// handshake listens for K4H818READY and answers it (P L273-L320).
func (s *Session) handshake() error {
	deadline := s.cfg.Clock.Now().Add(ReadyTimeout)
	for {
		line, err := s.readLine(deadline)
		if err != nil {
			if errors.Is(err, ErrTimeout) {
				return ErrNoReady
			}
			return err
		}
		// P L298-L301 compares the stripped line exactly.
		if strings.TrimSpace(line) != ReadyLine {
			continue
		}
		s.logf("got %s", ReadyLine)
		if _, err := io.WriteString(s.cfg.Port, ConnectCommand+"\n"); err != nil {
			return fmt.Errorf("writing to the K4H818: %w", err)
		}
		ackDeadline := s.cfg.Clock.Now().Add(ConnectAckTimeout)
		for {
			ack, err := s.readLine(ackDeadline)
			if err != nil {
				if errors.Is(err, ErrTimeout) {
					return ErrNoConnectAck
				}
				return err
			}
			ack = strings.TrimSpace(ack)
			if ack == "" {
				// P L306-L313 would give up on a blank line; nodespot skips it
				// (docs/K4H818.md, questions).
				continue
			}
			if ack == ConnectAck {
				s.logf("got %s", ConnectAck)
				return nil
			}
			return fmt.Errorf("%w (it answered %q)", ErrNoConnectAck, ack)
		}
	}
}

// Exec sends one command in a single write and waits for its echo, compared
// after stripping CR LF (P L344-L349 writeSerial). The next command is not
// sent before the echo has arrived: nothing is pipelined, and there is no
// pause between commands (the vendor: the firmware does not need one, and
// its session read timeout is only 20 ms, docs/K4H818.md section 8,
// questions 4 and 7).
func (s *Session) Exec(cmd string) error {
	got, err := s.roundTrip(cmd)
	if err != nil {
		return err
	}
	if got != cmd {
		return &EchoError{Command: cmd, Got: got}
	}
	return nil
}

// ExecFrequency sends AT+01 (or another command with an OK/FAIL line) and
// checks the echo, then waits for the OK or FAIL line before returning
// (P L355-L363 writeSerialFreq, L536-L547).
func (s *Session) ExecFrequency(cmd string) error {
	if err := s.Exec(cmd); err != nil {
		return err
	}
	ack, err := s.readLine(s.cfg.Clock.Now().Add(ReplyTimeout))
	if err != nil {
		return fmt.Errorf("%s: no OK or FAIL line: %w", cmd, err)
	}
	switch ack = strings.TrimRight(ack, "\r\n"); ack {
	case "OK":
		return nil
	case "FAIL":
		return ErrFrequencyRejected
	}
	return fmt.Errorf("%s: the K4H818 answered %q instead of OK or FAIL", cmd, ack)
}

// Query sends a read command and returns its data line: the module echoes
// the command, then sends one line of data (P L442-L446 readFwVersion, L450-
// L454 readConfig). Like P, the echo line is read and not checked; a
// mismatched echo is only logged.
func (s *Session) Query(cmd string) (string, error) {
	echo, err := s.roundTrip(cmd)
	if err != nil {
		return "", err
	}
	if echo != cmd {
		s.logf("%s: echo was %q", cmd, echo)
	}
	data, err := s.readLine(s.cfg.Clock.Now().Add(ReplyTimeout))
	if err != nil {
		return "", fmt.Errorf("%s: %w", cmd, err)
	}
	return strings.TrimRight(data, "\r\n"), nil
}

// Firmware reads the firmware version (AT+98, P L442-L446), such as "1.5.13".
func (s *Session) Firmware() (string, error) {
	v, err := s.Query(CmdFirmware)
	return strings.TrimSpace(v), err
}

// ReadRegisters reads the whole configuration (AT+93, P L450-L484).
func (s *Session) ReadRegisters() (Registers, error) {
	line, err := s.Query(CmdReadConfig)
	if err != nil {
		return Registers{}, err
	}
	return ParseRegisters(line)
}

// Close ends the session with a reset (P L704-L714: programRadio resets on
// every exit path, success or not). It is safe to call twice.
func (s *Session) Close() error {
	if s.closed {
		return nil
	}
	s.closed = true
	return s.cfg.Reset.Reset()
}

func (s *Session) roundTrip(cmd string) (string, error) {
	if s.closed {
		return "", ErrClosed
	}
	if _, err := io.WriteString(s.cfg.Port, cmd+"\r\n"); err != nil {
		return "", fmt.Errorf("writing %s to the K4H818: %w", cmd, err)
	}
	line, err := s.readLine(s.cfg.Clock.Now().Add(ReplyTimeout))
	if err != nil {
		return "", fmt.Errorf("%s: %w", cmd, err)
	}
	return strings.TrimRight(line, "\r\n"), nil
}

// readLine returns the next line (without its LF), with NUL bytes removed
// (P L286-L293, seen on real hardware), or ErrTimeout at the deadline.
func (s *Session) readLine(deadline time.Time) (string, error) {
	var chunk [64]byte
	for {
		if i := bytes.IndexByte(s.buf, '\n'); i >= 0 {
			line := string(s.buf[:i])
			s.buf = s.buf[i+1:]
			return line, nil
		}
		if !s.cfg.Clock.Now().Before(deadline) {
			return "", ErrTimeout
		}
		n, err := s.cfg.Port.Read(chunk[:])
		if n > 0 {
			s.buf = append(s.buf, bytes.ReplaceAll(chunk[:n], []byte{0}, nil)...)
		}
		if err != nil && !errors.Is(err, ErrReadTimeout) {
			return "", fmt.Errorf("reading from the K4H818: %w", err)
		}
	}
}

func (s *Session) flush() {
	s.buf = s.buf[:0]
	if f, ok := s.cfg.Port.(InputFlusher); ok {
		_ = f.FlushInput()
	}
}

func (s *Session) logf(format string, args ...any) {
	if s.cfg.Log != nil {
		s.cfg.Log(format, args...)
	}
}

// Explain turns an error from this package into a sentence with what to
// try, for the settings page.
func Explain(err error) string {
	if err == nil {
		return ""
	}
	var echo *EchoError
	switch {
	case errors.Is(err, ErrNoReady):
		return err.Error() + ". Check the radio board is plugged in and the serial port and reset method match the board (USB: DTR; PiHat: GPIO 19)."
	case errors.Is(err, ErrNoConnectAck):
		return err.Error() + ". The module may be busy or the reset came too late; try again."
	case errors.Is(err, ErrFrequencyRejected):
		return err.Error() + "."
	case errors.Is(err, ErrFrequencyReadBack):
		return err.Error() + ". Do not transmit until it is programmed again: press Program radio, and check the firmware version."
	case errors.As(err, &echo), errors.Is(err, ErrTimeout), errors.Is(err, ErrShortReply):
		return err.Error() + ". The serial link may be noisy or the firmware may differ; try again, and check the firmware version."
	}
	return err.Error()
}
