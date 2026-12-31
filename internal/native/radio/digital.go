package radio

import (
	"context"
	"time"

	"github.com/w1jar/nodespot/internal/dv/dstar"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/ysf/wiresx"
)

// DigitalRadio is a radio that carries codec frames and call headers per
// slot instead of PCM: an MMDVM modem. It reuses the DV network types, so an
// RF call and a network call look the same to the node.
//
// Calls on the receive side are reported to the Sink given to Run (Header,
// Voice, End; Login is never called). CallHeader.Slot says which slot the
// call is on. Transmit calls are started with StartTX, whose header's Call
// names the call for WriteVoice and whose Slot picks the slot.
type DigitalRadio interface {
	// Slots is 2 for a duplex modem (slots 1 and 2), 1 for a simplex one
	// (one slot, numbered as the modem's configuration says).
	Slots() int
	// Run opens the modem and keeps it open until ctx ends or Close is
	// called, reopening it when it stops answering. Received calls go to
	// sink, from Run's goroutines; sink must not block.
	Run(ctx context.Context, sink network.Sink) error
	// StartTX starts a transmission on h.Slot.
	StartTX(h network.CallHeader) error
	// WriteVoice adds one codec frame (7-byte AMBE for DMR) to the
	// transmission f.Call.
	WriteVoice(f network.VoiceFrame) error
	// EndTX ends the transmission on slot behind the frames already queued.
	EndTX(slot int) error
	// Abort stops all transmission now, on every slot.
	Abort()
	// Status is a snapshot for the UI.
	Status() ModemStatus
	// Close stops Run and releases the modem.
	Close() error
}

// WiresXSink is a sink that also takes the Wires-X commands a YSF radio sends
// to its node. call is the received call (a CallHeader with Data set) that
// carried the command; it may still be open.
type WiresXSink interface {
	WiresX(call uint64, r wiresx.Request)
}

// DStarSink is a sink that also takes the link and unlink commands a D-Star
// radio sends to its node in the UR field of a call. from is the callsign the
// radio sent. The call itself is not reported; it has ended.
type DStarSink interface {
	DStarCommand(from string, c dstar.Command)
}

// TextSender is a radio that can show a text beside a call it transmits: a
// D-Star hat sends it as the call's message, in place of the caller's own.
type TextSender interface {
	// SetTXText sets the text of transmission call ("" for none). It
	// reports whether that call is on the air and can carry one.
	SetTXText(call uint64, text string) bool
}

// YSFSender is a radio that can transmit ready YSF frames (120 bytes each,
// header and terminator included): the node's answers to Wires-X commands.
type YSFSender interface {
	// SendYSF queues the frames as a transmission of their own, numbered
	// call. It sends nothing and returns an error while a call is open.
	SendYSF(call uint64, frames [][]byte) error
}

// AirKind says what an AirEvent reports.
type AirKind int

// Air event kinds.
const (
	// AirOn: the transmission's first burst is on the air (it was written to
	// the modem, and the modem's buffer ahead of it has played).
	AirOn AirKind = iota + 1
	// AirOff: the transmission's terminator has played: the modem's buffer is
	// empty of it.
	AirOff
)

// AirEvent is what a radio that knows its own playout reports about one
// transmission (the Call of its StartTX header).
type AirEvent struct {
	Kind AirKind
	Slot int
	Call uint64
	At   time.Time
}

// AirReporter is a digital radio that knows when its audio is on the air
// (the MMDVM driver). SetAirFunc sets f to receive its
// AirEvents; f is called from the radio's own goroutine, never while one of
// the radio's methods runs, and must return quickly. ReportsAir is false when
// this radio cannot tell: the caller then reports from what it sends.
type AirReporter interface {
	SetAirFunc(f func(AirEvent))
	ReportsAir() bool
}

// ModemStatus is what a digital radio reports about its modem.
type ModemStatus struct {
	// Open is true while the modem is open and answering.
	Open bool `json:"open"`
	// Protocol is the modem protocol version (MMDVM: 1 or 2), 0 until known.
	Protocol int `json:"protocol,omitempty"`
	// Description is the modem's own description of its board and firmware.
	Description string `json:"description,omitempty"`
	// Board, Firmware and BuildDate (YYYY-MM-DD) are read from the
	// description, empty when it does not say.
	Board     string `json:"board,omitempty"`
	Firmware  string `json:"firmware,omitempty"`
	BuildDate string `json:"buildDate,omitempty"`
	// DuplexCapable is true when the board can run both slots (a dual-chip
	// hotspot or a full-size modem).
	DuplexCapable bool `json:"duplexCapable"`
	// Modes names the modes the firmware has enabled (protocol 1 reports
	// them in every status reply).
	Modes []string `json:"modes,omitempty"`
	// State names Mode ("idle", "dmr", ...).
	State string `json:"state,omitempty"`
	// Flags is the raw status flag byte.
	Flags int `json:"flags"`
	// Duplex is true when the modem runs both slots.
	Duplex bool `json:"duplex"`
	// Mode is the modem's current mode (MMDVM mode number).
	Mode int `json:"mode"`
	// TX is true while the modem transmits.
	TX bool `json:"tx"`
	// Flags reported by the modem.
	ADCOverflow   bool `json:"adcOverflow,omitempty"`
	RXOverflow    bool `json:"rxOverflow,omitempty"`
	TXOverflow    bool `json:"txOverflow,omitempty"`
	DACOverflow   bool `json:"dacOverflow,omitempty"`
	Lockout       bool `json:"lockout,omitempty"`
	CarrierDetect bool `json:"carrierDetect,omitempty"`
	// RXOverflows and TXOverflows count the status replies that newly
	// set the overflow flag.
	RXOverflows uint64 `json:"rxOverflows"`
	TXOverflows uint64 `json:"txOverflows"`
	// Space is the free transmit buffer per slot (index 0 is slot 1), in
	// frames, as last reported.
	Space [2]int `json:"space"`
	// LastStatus is when the modem last answered a status poll.
	LastStatus time.Time `json:"lastStatus,omitempty"`
	// Reopens counts how often the modem was closed and opened again.
	Reopens int `json:"reopens"`
	// NAKs counts refused commands; Dropped counts transmit bursts that
	// did not fit in the host queue.
	NAKs    uint64 `json:"naks"`
	Dropped uint64 `json:"dropped"`
	// TXAllowed is true when the driver may transmit (the node's settings let the hat transmit).
	TXAllowed bool `json:"txAllowed,omitempty"`
	// TXTimeouts counts transmissions the driver cut at its TX timeout.
	TXTimeouts uint64 `json:"txTimeouts,omitempty"`
	// Receive is true when the driver is set up to receive DMR in simplex
	// and never transmit.
	Receive bool `json:"receive,omitempty"`
	// RXCall is the call being received from RF, nil when none.
	RXCall *RXCall `json:"rxCall,omitempty"`
	// LastRXCall is the last RF call that ended, with End set; nil before
	// the first.
	LastRXCall *RXCall `json:"lastRxCall,omitempty"`
	// Error is the last problem (open failure, no answer, a NAK).
	Error string `json:"error,omitempty"`
	// NotFound is true when the last open failed because the serial device
	// does not exist (not plugged in, wrong path). It is how "the hat is
	// missing" is told from "the hat has not finished starting".
	NotFound bool `json:"notFound,omitempty"`
}

// RXCall is a call being received from RF.
type RXCall struct {
	Slot    int       `json:"slot"`
	Src     uint32    `json:"src"`
	Dst     uint32    `json:"dst"`
	Private bool      `json:"private,omitempty"`
	Since   time.Time `json:"since"`
	// End is when the call ended (LastRXCall only).
	End time.Time `json:"end,omitzero"`
	// Quality is the received signal quality so far; nil when the radio
	// cannot measure it (an MMDVM hat in a mode other than DMR) or no
	// voice was heard yet.
	Quality *RFQuality `json:"quality,omitempty"`
}

// RFQuality is the received signal quality of an RF call, as Pi-Star and
// MMDVMHost show it. BER is the bit error rate of the FEC-protected voice
// bits as a fraction (0.008 is 0.8 %); Loss the share of voice bursts that
// were missing or too damaged to decode, 0 to 1.
type RFQuality struct {
	Bursts int     `json:"bursts"`
	BER    float64 `json:"ber"`
	Loss   float64 `json:"loss"`
}
