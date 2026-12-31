// Package network defines what a digital voice network looks like to the
// bridge: it hears calls (Sink) and carries the node's transmissions.
package network

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
)

// Codec is the voice codec a network carries.
type Codec int

const (
	CodecAMBE Codec = iota
	CodecIMBE
	CodecC2 // Codec2 3200, 8 bytes per frame (M17)
	// CodecDStar is a D-Star voice frame, 12 bytes: 9 bytes of AMBE (not
	// AMBE+2: vocoder.DStar, vocoder.DStarCodec) and 3 bytes of slow data, as
	// on the air.
	CodecDStar
)

// DStarFrameLen is the size of a CodecDStar frame.
const DStarFrameLen = 12

// VoiceFrame is one 20 ms codec frame.
type VoiceFrame struct {
	Call uint64 // ctl.Talk.ID
	Seq  uint32
	// Codec says what Data holds. The zero value is CodecAMBE, so networks
	// that only carry AMBE need not set it. A network may mix codecs from
	// frame to frame (YSF carries DN as AMBE and Voice FR as IMBE); on TX
	// the bridge sets it to the network's Codec().
	Codec Codec
	Data  []byte // 7 (AMBE), 11 (IMBE), 8 (Codec2) or 12 (D-Star) bytes, as Codec says
	// GainDb asks a radio that can (the MMDVM driver, AMBE+2 and IMBE frames) to change
	// the frame's level by this many dB on top of its own receive level:
	// positive raises, negative lowers, 0 leaves it. Others ignore it.
	GainDb float64
	// At is when the frame arrived from the network (zero when unknown, or for
	// a frame the node made itself). A radio that knows when its audio is on
	// the air (radio.AirReporter) measures how far the air is behind the
	// network from it. Networks leave it unset.
	At time.Time
	// Silent marks a frame the node found to carry no speech (only set for a
	// network call the hat leveler follows). A radio may drop the silent frames
	// at the end of a call that are still queued when the call ends; it never
	// drops any other frame.
	Silent bool
	// Pkt is set on the first frame of a packet by the networks that follow
	// their packets' numbers (DMR, YSF and D-Star), nil on every other frame.
	Pkt *PacketInfo
	// Stale marks every frame of a packet that was overtaken or came twice
	// (Step.Stale). The node's own decoder leaves them out.
	Stale bool
	// Fill marks a silent frame the network put in the place of a lost one
	// (D-Star), for a radio that must get every frame. The node's own decoder
	// goes on with the last sound instead: silence would be heard as a click.
	Fill bool
}

// PacketInfo is what a network knows of the packet a voice frame came in.
type PacketInfo struct {
	Step
	// Guess: the network has no second number to check Lost by, so it may be
	// too high.
	Guess bool
	// LostFrames is how many frames the lost packets (Step.Lost) held.
	LostFrames int
	// BitErrs is how many bit errors the codec's error correction found in
	// the packet's frames, from the caller's radio link.
	BitErrs int
}

// CallHeader starts a call.
type CallHeader struct {
	Call    uint64
	Src     string // callsign
	SrcID   uint32
	TG      uint32
	Room    string
	Slot    int
	Private bool
	// LoopExempt marks a call the RF loop guard must not take for the RF
	// talker's own echo, though its SrcID equals the talker's (a bridged
	// call that carries the node's ID because the talker had none).
	LoopExempt bool
	// OrigID is the caller's ID on the YSF or NXDN side of a reflector call
	// passed to a radio of another mode (xmode.FromReflector): SrcID is then an
	// ID of the radio's mode, or the node's own when the caller has none. On a
	// DMR network's call to an NXDN radio it is the caller's DMR ID
	// (rf.Readdress). 0 when there is none (YSF has no IDs) or for any other
	// call.
	OrigID uint32
	// Suffix is the D-Star caller's 4-character MY suffix ("" when none).
	Suffix string
	// Keyed is when the radio keyed up an RF call whose header comes
	// late: an MMDVM hat holds a transmission it joined late until it
	// knows the caller (docs/MMDVM-NXDN.md). A mode whose link changed
	// since (a tune, an unlink, a restart, another mode on the radio's
	// slot) passes the call to no one (mode.ErrLinkChanged): speech held
	// from before the change never reaches the new link. Zero for a
	// header sent as the radio keyed up.
	Keyed time.Time
	// Data marks a YSF transmission from the radio that carries data and no
	// voice (Data FR: a Wires-X command, a picture, a position): it is no
	// call to pass on or to show.
	Data bool
	// DGID is the DG-ID a YSF radio transmitted with (1 to 99), 0 for none:
	// it goes on to the reflector in place of the target's (ctl.Target.DGID).
	DGID uint8
}

// Callsign is the callsign of the caller to show: h.Src, or "" when Src is
// only the decimal form of SrcID (the Homebrew-style networks, DMR+ and
// TGIF among them, send no callsign, and the digits are not one). The ID is
// then resolved to a callsign through the radioid.net list.
func (h CallHeader) Callsign() string {
	if h.Src == "" || h.Src == strconv.FormatUint(uint64(h.SrcID), 10) {
		return ""
	}
	return h.Src
}

// Sink receives what a network hears. Calls come from the network's
// goroutine; implementations (the bridge router) must not block.
type Sink interface {
	Header(h CallHeader)
	Voice(f VoiceFrame)
	End(call uint64)
	Login(ctl.LoginState, string)
}

// Network is one digital voice network.
type Network interface {
	Mode() string // ctl.Mode*
	Codec() Codec
	Run(ctx context.Context, s Sink) error // connect/login/keepalive until ctx ends
	Tune(ctx context.Context, t ctl.Target) error
	Unlink(ctx context.Context) error
	// Local TX from the node.
	StartTX(h CallHeader) error
	WriteVoice(f VoiceFrame) error
	EndTX(call uint64) error
	Status() ctl.NetStatus
}

// Settler is implemented by a network whose Tune finishes in the
// background (a master that is logged in to again). WaitTuned blocks until
// the tune has taken effect or ctx ends, so that a call sent after a retune
// does not go out ahead of it. A network whose Tune is complete when it
// returns does not implement it.
type Settler interface {
	WaitTuned(ctx context.Context) error
}

// SessionTX is implemented by a network whose link is a session that ends
// with every Tune and Unlink (D-Star, NXDN, P25), and on D-Star also when
// the link is lost. A transmission belongs to the
// session it was keyed in: Session names the current one when the call is
// keyed, and StartTXIn starts h only while that session is still the
// current one. Otherwise it sends nothing and returns ErrSessionEnded, so
// audio coded after a retune (by a slow vocoder) never reaches the next
// link. A session that is ending (its unlink sent) has ended for
// StartTXIn. Session numbers are unique in the process: a network built
// again never reuses one.
type SessionTX interface {
	Session() uint64
	StartTXIn(session uint64, h CallHeader) error
}

// NextSession numbers a new link session (SessionTX). The numbers are
// shared by every network in the process, so a transmission keyed on a
// network that was replaced, or on another, never matches the new one.
func NextSession() uint64 { return sessions.Add(1) }

var sessions atomic.Uint64

// ErrSessionEnded is StartTXIn's error for a transmission keyed in a link
// session that has ended (SessionTX).
var ErrSessionEnded = errors.New("network: the link the transmission was keyed on was retuned, unlinked or lost")

// ErrReceiveOnly is StartTX's error on a link that lets the node receive
// only (a D-Star REF login answered "OKRO"): nothing is sent.
var ErrReceiveOnly = errors.New("network: the reflector lets this node receive only")

// ErrNotLinked is StartTX's error, and TxReady's, while there is no link
// up to transmit on: none tuned, still linking or logging in, refused, or
// dropped by the reflector.
var ErrNotLinked = errors.New("network: not linked")

// TxReady is implemented by a network that can tell, before a transmission
// is keyed, whether StartTX would take it now (D-Star): nil when the link
// is up with write access, ErrReceiveOnly when it is up to receive only,
// ErrNotLinked otherwise. A push-to-talk is refused at the key-up, before
// any audio is coded.
type TxReady interface {
	TxReady() error
}

// ReceiveOnly is implemented by a network whose link can be receive-only
// (D-Star): ReceiveOnly is true while the current link is up without
// write access.
type ReceiveOnly interface {
	ReceiveOnly() bool
}

// Forgetter is implemented by a network that can drop its target without
// telling the master (the Homebrew client sends no kerchunk to the unlink
// talkgroup). It is for a caller that has already cleared the master's side
// by other means, such as the BrandMeister API.
type Forgetter interface {
	Forget(ctx context.Context) error
}

// Statics are the static talkgroups of a network's login, per slot, as the
// node knows them.
type Statics struct {
	// Known is false when the node does not know them (nothing learned yet,
	// or a network whose statics it never learns): the network then filters
	// as it did before it was told.
	Known bool
	// Slot holds the static talkgroups of slot 1 and 2 at their index; index
	// 0 holds those without a slot (a simplex login, an auto-static), which
	// count on either slot.
	Slot [3][]uint32
}

// Has reports whether tg is a known static on slot: one of that slot's, or
// one without a slot. With no slot (not 1 or 2), a static of either counts.
func (s Statics) Has(slot int, tg uint32) bool {
	if !s.Known || tg == 0 {
		return false
	}
	for i, l := range s.Slot {
		if i != 0 && (slot == 1 || slot == 2) && i != slot {
			continue
		}
		for _, x := range l {
			if x == tg {
				return true
			}
		}
	}
	return false
}

// StaticsSetter is implemented by a network that plays a received group call
// only when its talkgroup is the one tuned on its slot or one of that slot's
// statics (the Homebrew client on a DMR master). SetStatics tells it the
// statics, again whenever they change. OnUnwanted sets f, called (outside the
// network's locks) once per received call it does not play for that reason,
// so the caller can learn the statics again: one may have been added
// elsewhere.
type StaticsSetter interface {
	SetStatics(Statics)
	OnUnwanted(f func(slot int, tg uint32))
}

// SpeechTeller is implemented by a network that tells when a received group
// call with speech ends (the Homebrew client). OnSpeechCall sets f, called
// outside the network's locks with the call's slot and talkgroup once the call
// has ended (by its terminator or the receive timeout). A kerchunk, or a call
// of silence or noise only, is not told: the test is the call hang's (enough
// voice frames above the speech floor of the gain index).
type SpeechTeller interface {
	OnSpeechCall(f func(slot int, tg uint32))
}

// SlotUnlinker is implemented by a network that keeps one target per slot
// (the Homebrew client on both slots of a duplex hat): a Tune with a slot
// replaces only that slot's target, and these drop one slot's target and
// leave the other. UnlinkSlot tells the master (a kerchunk to the unlink
// talkgroup on that slot); ForgetSlot sends nothing, like Forget.
type SlotUnlinker interface {
	UnlinkSlot(ctx context.Context, slot int) error
	ForgetSlot(ctx context.Context, slot int) error
}

// IdleUnlinker is implemented by a network that can send a group call to its
// unlink talkgroup (TG 4000) on a slot, as Unlink does: a short header and
// terminator, like a tune, with the target left as it is. TGIF keeps the last link of an ID and slot across logins, and
// answers this call by dropping it. The frames are written to the master
// before it returns, so a logout sent next arrives after them. It sends
// nothing when the network is not logged in.
type IdleUnlinker interface {
	UnlinkIdle(ctx context.Context, slot int) error
}

// Releaser is implemented by a network that can drop the target of a slot
// as a lapsed tune (the Homebrew client): nothing is sent to the master and
// the talkgroup is not treated as unlinked, so it plays again like any other
// call. A slot other than 1 or 2 drops every target.
type Releaser interface {
	ReleaseSlot(ctx context.Context, slot int) error
}

// Hanger is implemented by a network with a call hang (the Homebrew client
// on DMR and TGIF): after a group call ends on a slot, only its talkgroup
// plays there for a while. HangTG reports that talkgroup, its slot and the
// time left; tg is 0 when no hang is running on slot.
type Hanger interface {
	HangTG(slot int) (tg uint32, tgSlot int, left time.Duration)
}

// HangAirer is implemented by a network whose call hang can follow the
// node's radio (the Homebrew client): HangAired tells it that the call with
// id call (CallHeader.Call) finished playing on the radio at at, so the hang
// that call started runs from then.
type HangAirer interface {
	HangAired(call uint64, at time.Time)
}

// Camper is implemented by a network whose master links a dynamic
// talkgroup only for a while after the last voice on it (IPSC3: the
// "camp"). The client keys up once to link a talkgroup whose link has
// lapsed before the call itself, so the call is not lost.
type Camper interface {
	// SetCampTimeouts gives the link timeout of each talkgroup: f returns
	// 0 for one it does not know (the client's default is used).
	SetCampTimeouts(f func(tg uint32) time.Duration)
	// Camp is the talkgroup linked on slot (0: none) and whether its link
	// is still up as far as the client knows.
	Camp(slot int) (tg uint32, live bool)
}

// CampClock is a Camper that tells when a link lapses.
type CampClock interface {
	// CampUntil is the talkgroup linked on slot (0: none), when the client
	// takes its link as lapsed unless more voice comes, and the whole
	// window a voice gives it.
	CampUntil(slot int) (tg uint32, until time.Time, window time.Duration)
}

// Factory builds a network from its config.
type Factory func(cfg ctl.NetConfig, id ctl.Identity) (Network, error)

var (
	mu       sync.RWMutex
	registry = map[string]Factory{}
)

// Register adds a factory for mode. It panics on a duplicate.
func Register(mode string, f Factory) {
	mu.Lock()
	defer mu.Unlock()
	if _, dup := registry[mode]; dup {
		panic("network: duplicate registration of " + mode)
	}
	registry[mode] = f
}

// Available reports whether mode has an implementation in this build.
func Available(mode string) bool {
	mu.RLock()
	defer mu.RUnlock()
	_, ok := registry[mode]
	return ok
}

// Error is returned by New for an unregistered mode; Code is
// ctl.CodeNotAvailable.
type Error struct{ Code, Mode string }

func (e *Error) Error() string { return fmt.Sprintf("network %s: %s", e.Mode, e.Code) }

// New builds the network for cfg.Mode.
func New(cfg ctl.NetConfig, id ctl.Identity) (Network, error) {
	mu.RLock()
	f := registry[cfg.Mode]
	mu.RUnlock()
	if f == nil {
		return nil, &Error{Code: ctl.CodeNotAvailable, Mode: cfg.Mode}
	}
	return f(cfg, id)
}
