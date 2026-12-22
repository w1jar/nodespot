// Package fake is a software MMDVM modem for tests. It answers the host
// protocol of package mmdvm over an in-memory link (or any
// io.ReadWriteCloser, such as a pty master): GET_VERSION and GET_STATUS in
// protocol 1 or 2, ACK or NAK with the firmware's reasons, DMR transmit
// with a per-slot FIFO, received-burst injection, optional loopback of
// transmitted bursts, and a mode where it stops answering.
package fake

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm"
)

// Options configure a fake modem.
type Options struct {
	// Protocol is 1 or 2 (default 1, as MMDVM_HS hats speak).
	Protocol int
	// Description is the version text (default [DefaultDescription]).
	Description string
	// Modes is the protocol 1 enabled-modes byte reported before
	// SET_CONFIG (default 0xBF, as the hat in testdata reports).
	Modes byte
	// SimplexOnly refuses a duplex SET_CONFIG (NAK 6), like a
	// single-transceiver hat.
	SimplexOnly bool
	// Space is the transmit FIFO of each slot, in bursts (default 10).
	Space int
	// AutoDrain empties the FIFOs before each GET_STATUS reply, as if the
	// bursts had gone on the air. Without it tests call Drain.
	AutoDrain bool
	// AnyFrequency turns off the SET_FREQ checks below. By default the
	// fake NAKs (reason 4) like an MMDVM_HS dual ADF7021 duplex board:
	// rx or tx must be in a band, pocsag must be in a band, none of the
	// three may be in a banned range, and rx and tx must be UHF.
	AnyFrequency bool
	// DualBand makes the fake a dual-band board, which accepts rx or tx
	// below 420 MHz (the duplex board default does not).
	DualBand bool
	// Loopback sends every accepted transmit burst back as a received one.
	Loopback bool
}

// DefaultDescription is a real MMDVM_HS dual-hat GET_VERSION text, with the
// firmware author credits replaced.
const DefaultDescription = "MMDVM_HS-v1.6.1 20231115_WPSD 14.7456MHz dual ADF7021 FW by AUTHORS. GitID #7e16099"

// UDID1 is the placeholder unique ID the fake sends after the protocol 1
// description: 24 hex digits, all zero.
const UDID1 = "000000000000000000000000"

// ErrNotConnected is returned when no host link is open.
var ErrNotConnected = errors.New("fake: no host connected")

// Modem is a fake MMDVM modem.
type Modem struct {
	o Options

	mu       sync.Mutex
	changed  chan struct{}
	port     io.ReadWriteCloser
	opens    int
	silent   bool
	loopback bool
	rssi     bool // received hat frames carry RSSI (SetRSSI)
	noSync   bool // received YSF/NXDN/P25 frames lead with 0 (SetNoSync)
	cmds     []mmdvm.Frame

	configured bool
	duplex     bool
	modes      byte
	cc         uint8
	mode       byte
	tx         bool // duplex downlink started
	fifo       [2]int
	sent       [2][]dmr.Burst
	aborts     [2]int
	shortLC    [][]byte
	freq       []byte // pending: SET_FREQ stores it, like CIO::setFreq
	tuned      []byte // what the ADF7021 is programmed with (CIO::ifConf)
	prevMode   byte   // m_modemState_prev: the mode ifConf last ran for
	vseq       [2]uint8
	rxErr      *RXErrorModel
	hatFIFO    int               // space taken in the hat mode (D-Star, YSF, NXDN or P25)
	hatSent    map[byte][][]byte // accepted hat data frames by command
	rxBursts   uint64
	cwids      []string // accepted CW IDs
	noCW       bool     // NAK SEND_CWID
}

// New returns a fake modem.
func New(o Options) *Modem {
	if o.Protocol == 0 {
		o.Protocol = 1
	}
	if o.Description == "" {
		o.Description = DefaultDescription
	}
	if o.Modes == 0 {
		o.Modes = 0xBF
	}
	if o.Space <= 0 {
		o.Space = 10
	}
	return &Modem{o: o, changed: make(chan struct{}), loopback: o.Loopback}
}

// Open is an mmdvm.Settings.Open function: each call makes a new link,
// like opening the serial port again, and resets the modem as a reboot
// would. An earlier link is closed.
func (m *Modem) Open() (io.ReadWriteCloser, error) {
	host, dev := link()
	m.mu.Lock()
	if m.port != nil {
		_ = m.port.Close()
	}
	m.opens++
	m.port = dev
	m.mu.Unlock()
	go m.Serve(dev)
	return host, nil
}

// Serve answers the host on rw until it fails or closes.
func (m *Modem) Serve(rw io.ReadWriteCloser) {
	m.mu.Lock()
	m.port = rw
	m.configured, m.duplex, m.mode, m.tx = false, false, mmdvm.ModeIdle, false
	m.tuned, m.prevMode = nil, mmdvm.ModeIdle
	m.fifo = [2]int{}
	m.hatFIFO = 0
	m.vseq = [2]uint8{}
	m.notifyLocked()
	m.mu.Unlock()

	var dec mmdvm.Decoder
	buf := make([]byte, 512)
	for {
		n, err := rw.Read(buf)
		dec.Feed(buf[:n], func(f mmdvm.Frame) { m.handle(rw, f) })
		if err != nil {
			break
		}
	}
	m.mu.Lock()
	if m.port == rw {
		m.port = nil
	}
	m.notifyLocked()
	m.mu.Unlock()
	_ = rw.Close()
}

func (m *Modem) notifyLocked() {
	close(m.changed)
	m.changed = make(chan struct{})
}

// Wait blocks until cond (called with no lock held) is true, rechecking it
// whenever the modem's state changes.
func (m *Modem) Wait(ctx context.Context, cond func() bool) error {
	for {
		m.mu.Lock()
		ch := m.changed
		m.mu.Unlock()
		if cond() {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ch:
		}
	}
}

func (m *Modem) handle(w io.Writer, f mmdvm.Frame) {
	m.mu.Lock()
	defer m.mu.Unlock()
	defer m.notifyLocked()
	m.cmds = append(m.cmds, mmdvm.Frame{Cmd: f.Cmd, Payload: append([]byte(nil), f.Payload...)})
	if m.silent {
		return
	}
	reply := func(b []byte) { _, _ = w.Write(b) }
	nak := func(r mmdvm.Reason) { reply(mmdvm.Nak(f.Cmd, r)) }
	p := f.Payload
	switch f.Cmd {
	case mmdvm.CmdGetVersion:
		v := mmdvm.Version{Protocol: m.o.Protocol, Description: m.o.Description,
			Cap1: 0x02, CPU: mmdvm.CPUST, UDID: make([]byte, mmdvm.UDIDLen)}
		if m.o.Protocol == 1 {
			v.UDID = []byte(UDID1)
		}
		b, err := mmdvm.EncodeVersion(v)
		if err == nil {
			reply(b)
		}
	case mmdvm.CmdGetStatus:
		if m.o.AutoDrain {
			m.fifo = [2]int{}
			m.hatFIFO = 0
		}
		modes := m.modes
		if !m.configured {
			modes = m.o.Modes
		}
		s := mmdvm.Status{Protocol: m.o.Protocol, EnabledModes: modes, Mode: m.mode,
			DMRSpace1: m.o.Space - m.fifo[0], DMRSpace2: m.o.Space - m.fifo[1]}
		hs := m.o.Space - m.hatFIFO
		s.DStarSpace, s.YSFSpace, s.P25Space, s.NXDNSpace = hs, hs, hs, hs
		if m.tx || m.fifo[0]+m.fifo[1]+m.hatFIFO > 0 {
			s.Flags |= mmdvm.FlagTX
		}
		if !m.duplex {
			s.DMRSpace1 = 10 // what simplex firmware reports for slot 1
		}
		b, _ := mmdvm.EncodeStatus(s)
		reply(b)
	case mmdvm.CmdSetConfig:
		r := m.setConfig(p)
		if r != 0 {
			nak(r)
			return
		}
		reply(mmdvm.Ack(f.Cmd))
	case mmdvm.CmdSetFreq:
		if len(p) < 9 || (!m.o.AnyFrequency && !m.freqOK(p)) {
			nak(mmdvm.ReasonBadData)
			return
		}
		m.freq = append([]byte(nil), p...)
		reply(mmdvm.Ack(f.Cmd))
	case mmdvm.CmdSetMode:
		if len(p) != 1 || !m.modeEnabled(p[0]) {
			nak(mmdvm.ReasonBadData)
			return
		}
		m.mode = p[0]
		// CSerialPort::setMode: ifConf only for a non-idle mode that differs
		// from the last configured one; idle leaves that memory alone.
		if m.mode != mmdvm.ModeIdle && m.mode != m.prevMode {
			m.ifConf(m.mode)
		}
		if m.mode != mmdvm.ModeDMR {
			m.tx = false
			m.fifo = [2]int{}
		}
		if !mmdvm.IsHatMode(m.mode) {
			m.hatFIFO = 0
		}
		reply(mmdvm.Ack(f.Cmd))
	case mmdvm.CmdDMRData1, mmdvm.CmdDMRData2:
		i := 1
		if f.Cmd == mmdvm.CmdDMRData1 {
			i = 0
		}
		switch {
		case !m.configured || m.modes&0x02 == 0 || (m.mode != mmdvm.ModeIdle && m.mode != mmdvm.ModeDMR):
			nak(mmdvm.ReasonWrongState)
		case i == 0 && !m.duplex:
			nak(mmdvm.ReasonWrongState)
		case len(p) != 1+dmr.BurstLen:
			nak(mmdvm.ReasonBadData)
		case m.fifo[i] >= m.o.Space:
			nak(mmdvm.ReasonNoSpace)
		default:
			m.mode = mmdvm.ModeDMR
			m.fifo[i]++
			var b dmr.Burst
			copy(b[:], p[1:])
			m.sent[i] = append(m.sent[i], b)
			if m.loopback {
				reply(mmdvm.DMRData(i+1, m.control(i, &b), &b))
			}
		}
	case mmdvm.CmdDMRStart:
		switch {
		case !m.duplex:
			nak(mmdvm.ReasonWrongState)
		case len(p) != 1 || p[0] > 1 || m.mode != mmdvm.ModeDMR:
			nak(mmdvm.ReasonBadData)
		default:
			m.tx = p[0] == 1
		}
	case mmdvm.CmdDMRAbort:
		switch {
		case !m.duplex:
			nak(mmdvm.ReasonWrongState)
		case len(p) != 1 || (p[0] != 1 && p[0] != 2):
			nak(mmdvm.ReasonBadData)
		default:
			m.fifo[p[0]-1] = 0
			m.aborts[p[0]-1]++
		}
	case rxDStarHeader, rxDStarData, rxDStarEOT, rxYSFData, rxNXDNData, txP25Hdr, rxP25LDU:
		want, bit, size, lead := hatOf(f.Cmd)
		cost := 1
		if f.Cmd == rxDStarHeader {
			cost = 4 // CSerialPort: a header needs room for 4 frames
		}
		switch {
		case !m.configured || m.modes&bit == 0 || (m.mode != mmdvm.ModeIdle && m.mode != want):
			nak(mmdvm.ReasonWrongState)
		case !size(len(p)):
			nak(mmdvm.ReasonBadData)
		case m.hatFIFO+cost > m.o.Space:
			nak(mmdvm.ReasonNoSpace)
		default:
			m.mode = want
			m.hatFIFO += cost
			if m.hatSent == nil {
				m.hatSent = map[byte][][]byte{}
			}
			m.hatSent[f.Cmd] = append(m.hatSent[f.Cmd], append([]byte(nil), p[lead:]...))
		}
	case mmdvm.CmdSendCWID:
		// CSerialPort: only an idle modem takes a CW ID; it then reports the
		// CW state until the test calls FinishCW.
		switch {
		case m.noCW || !m.configured || m.mode != mmdvm.ModeIdle:
			nak(mmdvm.ReasonWrongState)
		case len(p) == 0:
			nak(mmdvm.ReasonBadData)
		default:
			m.cwids = append(m.cwids, string(p))
			m.mode = mmdvm.ModeCW
			reply(mmdvm.Ack(f.Cmd))
		}
	case mmdvm.CmdDMRShortLC:
		if !m.duplex || len(p) != mmdvm.ShortLCLen {
			nak(mmdvm.ReasonBadData)
			return
		}
		m.shortLC = append(m.shortLC, append([]byte(nil), p...))
	default:
		nak(mmdvm.ReasonInvalidCommand)
	}
}

func (m *Modem) modeEnabled(mode byte) bool {
	switch mode {
	case mmdvm.ModeIdle:
		return true
	case mmdvm.ModeDStar:
		return m.modes&0x01 != 0
	case mmdvm.ModeDMR:
		return m.modes&0x02 != 0
	case mmdvm.ModeYSF:
		return m.modes&0x04 != 0
	case mmdvm.ModeP25:
		return m.modes&0x08 != 0
	case mmdvm.ModeNXDN:
		return m.modes&0x10 != 0
	}
	return false
}

// hatOf is the mode, the SET_CONFIG enable bit and the frame length check of
// a hat data command.
func hatOf(cmd byte) (mode, bit byte, size func(int) bool, lead int) {
	// The firmware's command numbers and lengths (SerialPort.cpp and the
	// writeData of CDStarTX, CYSFTX, CNXDNTX, CP25TX), as literals: YSF,
	// NXDN and P25 frames come after a byte the firmware skips.
	exact := func(n int) func(int) bool { return func(l int) bool { return l == n } }
	switch cmd {
	case rxDStarHeader:
		return mmdvm.ModeDStar, 0x01, exact(rxDSHdrLen), 0
	case rxDStarData:
		return mmdvm.ModeDStar, 0x01, exact(rxDSLen), 0
	case rxDStarEOT:
		return mmdvm.ModeDStar, 0x01, exact(0), 0
	case rxYSFData:
		return mmdvm.ModeYSF, 0x04, exact(1 + rxYSFLen), 1
	case rxNXDNData:
		return mmdvm.ModeNXDN, 0x10, exact(1 + rxNXDNLen), 1
	}
	// P25_HDR and P25_LDU: at least the 18-byte terminator after the byte
	return mmdvm.ModeP25, 0x08, func(n int) bool { return n >= 1+txP25TermLen && n <= 1+rxP25Len }, 1
}

// setConfig checks and applies a SET_CONFIG payload; nonzero is a NAK.
func (m *Modem) setConfig(p []byte) mmdvm.Reason {
	var delay, initial, cc byte
	switch m.o.Protocol {
	case 1:
		if len(p) != 23 {
			return mmdvm.ReasonBadData
		}
		delay, initial, cc = p[2], p[3], p[6]
	default:
		if len(p) != 37 {
			return mmdvm.ReasonBadData
		}
		delay, initial, cc = p[3], p[4], p[26]
	}
	duplex := p[0]&0x80 == 0
	switch {
	case delay > 50, cc > 15:
		return mmdvm.ReasonBadData
	case duplex && m.o.SimplexOnly:
		return mmdvm.ReasonNoDuplex
	}
	m.modes = p[1]
	if !m.modeEnabled(initial) {
		return mmdvm.ReasonBadData
	}
	m.configured, m.duplex, m.cc, m.mode = true, duplex, cc, initial
	// CSerialPort::setConfig always runs ifConf for the first enabled mode
	// (DMR first, then the hat modes).
	for _, c := range []struct{ bit, mode byte }{{0x01, mmdvm.ModeDStar}, {0x02, mmdvm.ModeDMR}, {0x04, mmdvm.ModeYSF},
		{0x08, mmdvm.ModeP25}, {0x10, mmdvm.ModeNXDN}} {
		if m.modes&c.bit != 0 {
			m.ifConf(c.mode)
			break
		}
	}
	return 0
}

// ifConf mirrors CIO::ifConf: the pending frequency reaches the chip.
func (m *Modem) ifConf(mode byte) {
	m.tuned = append([]byte(nil), m.freq...)
	m.prevMode = mode
}

// control is the control byte the modem would report for a burst it
// received: from the sync, the slot type, or the position after sync.
func (m *Modem) control(i int, b *dmr.Burst) byte {
	s, _ := dmr.MatchSync(b, dmr.SyncMaxBitError)
	switch {
	case s.IsVoice():
		m.vseq[i] = 0
		return mmdvm.ControlVoiceSync
	case s.IsData():
		st, _ := b.SlotType()
		return mmdvm.Control(dmr.FrameDataSync, uint8(st.DataType))
	}
	m.vseq[i]++
	if m.vseq[i] > 5 {
		m.vseq[i] = 5
	}
	return m.vseq[i]
}

// ---- test controls ----

func (m *Modem) send(b []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.port == nil {
		return ErrNotConnected
	}
	if m.silent {
		return nil
	}
	_, err := m.port.Write(b)
	return err
}

// Inject sends a raw frame to the host.
func (m *Modem) Inject(b []byte) error { return m.send(b) }

// InjectDMR sends one received burst on slot 1 or 2 with the given control
// byte (see mmdvm.ParseControl).
func (m *Modem) InjectDMR(slot int, control byte, b dmr.Burst) error {
	if !m.applyErrors(control, &b) {
		return nil // too far off tune to decode: the hat says nothing
	}
	return m.send(mmdvm.DMRData(slot, control, &b))
}

// InjectFrames sends the bursts of a call as received on slot.
func (m *Modem) InjectFrames(slot int, fs []dmr.TXFrame) error {
	for _, f := range fs {
		if err := m.InjectDMR(slot, mmdvm.Control(f.FrameType, f.DTypeVSeq), f.Burst); err != nil {
			return err
		}
	}
	return nil
}

// InjectLost sends DMR_LOST for slot.
func (m *Modem) InjectLost(slot int) error { return m.send(mmdvm.DMRLost(slot)) }

// The Inject functions of the hat modes send a received frame laid out as
// the MMDVM_HS firmware sends it (SerialPort.cpp, YSFRX.cpp, NXDNRX.cpp,
// P25RX.cpp, DStarRX.cpp). They write the command bytes and lengths here
// as literals, not through the host's own frame builders, so a wrong
// command or layout in the host cannot cancel out in the tests:
//
//   - D-Star: header 0x10 (41 bytes), voice 0x11 (12 bytes), lost 0x12,
//     end 0x13; with SetRSSI two RSSI bytes after a header or voice frame.
//   - YSF 0x20 (lost 0x21), NXDN 0x40 (lost 0x41), P25 LDU 0x31 (lost
//     0x32): a sync byte in front (1, or 0 after SetNoSync), the frame
//     (120, 48 or 216 bytes) and with SetRSSI two RSSI bytes.
//
// The firmware's P25 receiver sends every frame it reads in a call as 216
// bytes, a terminator too (the bits after it are whatever came off the
// air), so InjectP25 pads a shorter frame to 216 bytes.
const (
	rxDStarHeader = 0x10
	rxDStarData   = 0x11
	rxDStarLost   = 0x12
	rxDStarEOT    = 0x13
	rxYSFData     = 0x20
	rxYSFLost     = 0x21
	rxP25LDU      = 0x31
	rxP25Lost     = 0x32
	rxNXDNData    = 0x40
	rxNXDNLost    = 0x41

	rxYSFLen   = 120
	rxNXDNLen  = 48
	rxP25Len   = 216
	rxDSHdrLen = 41
	rxDSLen    = 12

	txP25Hdr     = 0x30
	txP25TermLen = 18
)

// InjectYSF sends one received 120-byte YSF frame.
func (m *Modem) InjectYSF(frame []byte) error { return m.injectHat(rxYSFData, frame, rxYSFLen, true) }

// InjectNXDN sends one received 48-byte NXDN frame.
func (m *Modem) InjectNXDN(frame []byte) error {
	return m.injectHat(rxNXDNData, frame, rxNXDNLen, true)
}

// InjectP25 sends one received P25 LDU (216 bytes), or a terminator (any
// shorter frame) padded with zeros to 216 bytes.
func (m *Modem) InjectP25(frame []byte) error {
	if len(frame) == 0 || len(frame) > rxP25Len {
		return fmt.Errorf("fake: P25 frame of %d bytes", len(frame))
	}
	full := make([]byte, rxP25Len)
	copy(full, frame)
	return m.injectHat(rxP25LDU, full, rxP25Len, true)
}

// InjectP25Hdr sends P25_HDR (0x30): the firmware's report of a received
// header data unit (or a terminator, which some firmware sends this way). A
// sync byte goes in front of the frame, which is sent as it is (up to 216
// bytes).
func (m *Modem) InjectP25Hdr(frame []byte) error {
	if len(frame) == 0 || len(frame) > rxP25Len {
		return fmt.Errorf("fake: P25 header of %d bytes", len(frame))
	}
	return m.injectHat(txP25Hdr, frame, len(frame), true)
}

// InjectHatLost sends YSF_LOST, NXDN_LOST, P25_LOST or DSTAR_LOST for the mode.
func (m *Modem) InjectHatLost(mode byte) error {
	cmd, ok := map[byte]byte{mmdvm.ModeYSF: rxYSFLost, mmdvm.ModeNXDN: rxNXDNLost,
		mmdvm.ModeP25: rxP25Lost, mmdvm.ModeDStar: rxDStarLost}[mode]
	if !ok {
		return errors.New("fake: not a hat mode")
	}
	return m.send([]byte{0xE0, 3, cmd})
}

// InjectDStarHeader sends a received 41-byte D-Star radio header.
func (m *Modem) InjectDStarHeader(hdr []byte) error {
	return m.injectHat(rxDStarHeader, hdr, rxDSHdrLen, false)
}

// InjectDStar sends one received 12-byte D-Star voice frame.
func (m *Modem) InjectDStar(frame []byte) error {
	return m.injectHat(rxDStarData, frame, rxDSLen, false)
}

// InjectDStarEOT sends DSTAR_EOT: the end of a received transmission.
func (m *Modem) InjectDStarEOT() error { return m.send([]byte{0xE0, 3, rxDStarEOT}) }

// injectHat sends frame (n bytes) under cmd in the firmware's receive
// layout: lead puts the sync byte in front.
func (m *Modem) injectHat(cmd byte, frame []byte, n int, lead bool) error {
	if len(frame) != n {
		return fmt.Errorf("fake: frame of %d bytes for command %#02x, want %d", len(frame), cmd, n)
	}
	m.mu.Lock()
	rssi, noSync := m.rssi, m.noSync
	m.mu.Unlock()
	b := []byte{0xE0, 0, cmd}
	if lead {
		if noSync {
			b = append(b, 0x00)
		} else {
			b = append(b, 0x01)
		}
	}
	b = append(b, frame...)
	if rssi {
		b = append(b, 0x01, 0x5E)
	}
	if len(b) > 255 {
		return fmt.Errorf("fake: %d-byte frame", len(b))
	}
	b[1] = byte(len(b))
	return m.send(b)
}

// SetNoSync makes the YSF, NXDN and P25 frames the modem receives carry 0
// in their leading byte: the firmware carries on reading frames for a while
// without finding their sync.
func (m *Modem) SetNoSync(on bool) {
	m.mu.Lock()
	m.noSync = on
	m.mu.Unlock()
}

// SetRSSI makes the received hat frames carry two RSSI bytes, as firmware
// built with SEND_RSSI_DATA sends them.
func (m *Modem) SetRSSI(on bool) {
	m.mu.Lock()
	m.rssi = on
	m.mu.Unlock()
}

// HatSent returns a copy of the frames accepted for a hat data command
// (CmdDStarHeader, CmdDStarData, CmdDStarEOT, CmdYSFData, CmdNXDNData,
// CmdP25Hdr or CmdP25LDU), without the command and without the byte the
// firmware skips in front of a YSF, NXDN or P25 frame: the air frame.
// Commands keeps the frames as they came.
func (m *Modem) HatSent(cmd byte) [][]byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out [][]byte
	for _, f := range m.hatSent[cmd] {
		out = append(out, append([]byte(nil), f...))
	}
	return out
}

// SetSilent makes the modem read and log commands but answer nothing.
func (m *Modem) SetSilent(on bool) {
	m.mu.Lock()
	m.silent = on
	m.notifyLocked()
	m.mu.Unlock()
}

// SetLoopback turns loopback of transmitted bursts on or off.
func (m *Modem) SetLoopback(on bool) {
	m.mu.Lock()
	m.loopback = on
	m.mu.Unlock()
}

// Drain removes up to n bursts from the FIFO of slot, as if sent.
func (m *Modem) Drain(slot, n int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := slot - 1
	m.fifo[i] = max(0, m.fifo[i]-n)
	m.notifyLocked()
}

// DrainHat empties the FIFO of the hat mode, as if sent.
func (m *Modem) DrainHat() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.hatFIFO = 0
	m.notifyLocked()
}

// Sent returns a copy of the bursts accepted for slot 1 or 2.
func (m *Modem) Sent(slot int) []dmr.Burst {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]dmr.Burst(nil), m.sent[slot-1]...)
}

// Commands returns a copy of every frame the host sent.
func (m *Modem) Commands() []mmdvm.Frame {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]mmdvm.Frame(nil), m.cmds...)
}

// Count returns how many frames of cmd the host sent.
func (m *Modem) Count(cmd byte) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, f := range m.cmds {
		if f.Cmd == cmd {
			n++
		}
	}
	return n
}

// State is a snapshot of the modem.
type State struct {
	Connected  bool
	Opens      int
	Configured bool
	Duplex     bool
	Mode       byte
	TX         bool // duplex downlink started
	FIFO       [2]int
	Aborts     [2]int
	ColorCode  uint8
	Freq       []byte // pending, from SET_FREQ
	Tuned      []byte // programmed into the chip
	ShortLCs   int
}

// State returns a snapshot of the modem.
func (m *Modem) State() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	return State{Connected: m.port != nil, Opens: m.opens, Configured: m.configured,
		Duplex: m.duplex, Mode: m.mode, TX: m.tx, FIFO: m.fifo, Aborts: m.aborts,
		ColorCode: m.cc, Freq: append([]byte(nil), m.freq...), Tuned: append([]byte(nil), m.tuned...), ShortLCs: len(m.shortLC)}
}

// freqOK mirrors CIO::setFreq and checkZUMspot in MMDVM_HS (IO.cpp). The
// payload is a pad byte, RX and TX (u32 LE), power, and optionally the
// POCSAG frequency; the firmware uses TX when that field is omitted.
func (m *Modem) freqOK(p []byte) bool {
	u := func(i int) uint32 { return binary.LittleEndian.Uint32(p[i:]) }
	rx, tx := u(1), u(5)
	pocsag := tx
	if len(p) >= 14 {
		pocsag = u(10)
	}
	return mmdvm.Accepts(rx, tx, pocsag, mmdvm.FreqRules{UHFOnly: !m.o.DualBand})
}

// CWIDs lists the CW IDs the modem accepted.
func (m *Modem) CWIDs() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.cwids...)
}

// FinishCW ends the CW ID the modem is sending: it reports idle again.
func (m *Modem) FinishCW() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.mode == mmdvm.ModeCW {
		m.mode = mmdvm.ModeIdle
	}
	m.notifyLocked()
}

// SetNoCW makes the modem NAK every SEND_CWID.
func (m *Modem) SetNoCW(on bool) {
	m.mu.Lock()
	m.noCW = on
	m.mu.Unlock()
}
