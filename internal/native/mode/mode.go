// Package mode defines what one network looks like to the native node.
//
// AllStar, EchoLink, BrandMeister, the other DMR (Homebrew) masters, YSF,
// P25, NXDN and M17 are each a Mode, and all of them are equal: the node has
// one radio, exactly one mode is active at a time, the mode's audio goes out
// to the radio and the radio's audio goes out to the mode. Networks are never
// bridged to each other.
//
// Audio is 8 kHz audio.Frame both ways. A Mode never generates local
// telemetry: the ID belongs to the node and reaches the radio
// only.
package mode

import (
	"context"
	"strings"
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
)

// Mode names. They are the keys of the modes section of the node config
// and the names the control API uses.
const (
	AllStar  = "allstar"
	EchoLink = "echolink"
	BM       = "bm"     // BrandMeister
	DMR      = "dmr"    // a DMR+ connection (a Homebrew master login): "dmr", or "dmr:<slug>" (see BaseOf)
	TGIF     = "tgif"   // the TGIF Homebrew master
	Beacon   = "beacon" // the QSO One Beacon Homebrew master (one hotspot key per node)
	YSF      = "ysf"
	P25      = "p25"
	NXDN     = "nxdn"
	M17      = "m17"
	DStar    = "dstar"    // D-Star reflectors (DPlus, DExtra, DCS); the radio never talks to it (PlayOnly)
	EchoTest = "echotest" // local echo test, no network
	// RFOnly is the pseudo mode name of an RF call heard while no mode is
	// selected: it is shown (Via "rf", Talker.NoMode) and nothing is passed
	// on. It is not a mode the operator can select.
	RFOnly = "rf"
)

// Target is where a mode connects: a node number (AllStar), a callsign,
// conference or node number (EchoLink), a talkgroup (BM, DMR, P25, NXDN), a
// reflector (YSF) or a reflector and module (M17, "M17-XXX B"; D-Star,
// "XRF757 B"). Each mode's Spec says what ID means for it. Host and Port
// name a reflector directly when the mode needs an address and its reflector
// list does not have the ID.
type Target struct {
	ID      string `json:"id"`
	Name    string `json:"name,omitempty"`
	Host    string `json:"host,omitempty"`
	Port    int    `json:"port,omitempty"`
	Slot    int    `json:"slot,omitempty"`    // DMR timeslot 1 or 2; 0 = the mode's default
	Private bool   `json:"private,omitempty"` // DMR private call
	// Incoming: the far node linked to us (AllStar). Such a target is
	// never saved or redialed.
	Incoming bool `json:"incoming,omitempty"`
	// App: an incoming connection from a phone app or the Web
	// Transceiver; ID and Name are its callsign.
	App bool `json:"app,omitempty"`
}

// ViaLocal is Talker.Via for a local station heard on a sound-chip radio
// (an analog radio sends no ID, so the station callsign stands for it).
const ViaLocal = "local"

// ViaWeb is Talker.Via for the operator talking from the web app's
// push-to-talk: the station callsign, sent to the network only.
const ViaWeb = "web"

// State is where a mode is in its life.
type State string

// States.
const (
	StateIdle       State = "idle"       // not active, or active with no target
	StateStarting   State = "starting"   // logging in (directory, master)
	StateReady      State = "ready"      // logged in, no target
	StateConnecting State = "connecting" // linking to the target
	StateConnected  State = "connected"  // linked to the target
	StateError      State = "error"      // the last attempt failed (Status.Error)
)

// Talker is who is talking on the network now (or was, in Heard).
type Talker struct {
	Callsign string `json:"callsign,omitempty"`
	Name     string `json:"name,omitempty"`
	Place    string `json:"place,omitempty"`
	// Country is the country name and CC its ISO 3166-1 alpha-2 code; the API
	// fills them from the caller lists.
	Country string `json:"country,omitempty"`
	CC      string `json:"cc,omitempty"`
	ID      uint32 `json:"id,omitempty"`     // DMR or NXDN radio id, when the network sends one
	Target  string `json:"target,omitempty"` // talkgroup or room the call is on
	// Via is "local" for a station on an analog radio (see ViaLocal), "web"
	// for the web app's push-to-talk (see ViaWeb), "rf" when the talker is on this node's own radio (a handheld
	// on the MMDVM modem) and empty when the network sent the call. Slot is
	// the DMR slot of an RF call, and of a network call on a mode that runs
	// on both slots of a duplex hat (Status.Slots).
	Via  string `json:"via,omitempty"`
	Slot int    `json:"slot,omitempty"`
	// NoMode is true for an RF call heard while no mode is selected: it is
	// shown, but not passed on.
	NoMode bool      `json:"noMode,omitempty"`
	Since  time.Time `json:"since"`
}

// EventKind says what an Event reports.
type EventKind string

// Event kinds.
const (
	EventTalkStart EventKind = "talk_start" // Talker started talking
	EventTalkEnd   EventKind = "talk_end"   // Talker stopped
	EventState     EventKind = "state"      // State, Target or Detail changed
	EventError     EventKind = "error"      // Err is a problem worth showing
	EventText      EventKind = "text"       // Text arrived (EchoLink chat, AllStar text)
)

// Event is something a mode reports. Events are for display: the node does
// not need them for audio, which flows through Recv and Talking.
type Event struct {
	Kind   EventKind `json:"kind"`
	Mode   string    `json:"mode"`
	At     time.Time `json:"at"`
	Talker *Talker   `json:"talker,omitempty"`
	State  State     `json:"state,omitempty"`
	Target *Target   `json:"target,omitempty"`
	Text   string    `json:"text,omitempty"`
	Err    string    `json:"error,omitempty"`
}

// Registration is the AllStarLink registration, for the UI.
type Registration struct {
	Registered  bool      `json:"registered"`
	Ready       bool      `json:"ready"` // registered and our DNS record shows our IP
	PublicIP    string    `json:"publicIp,omitempty"`
	DNSOK       bool      `json:"dnsOk"`
	LastAttempt time.Time `json:"lastAttempt,omitempty"`
	LastSuccess time.Time `json:"lastSuccess,omitempty"`
	// Since is when the node was first accepted at its current address.
	Since      time.Time `json:"since,omitempty"`
	LastError  string    `json:"lastError,omitempty"`
	HTTPStatus int       `json:"httpStatus,omitempty"`
}

// RefusedOut is a link a node refused or hung up while our AllStar
// registration was new: other nodes refuse us until their node lists
// update, up to about 10 minutes after we register.
type RefusedOut struct {
	Node  string    `json:"node"`
	Cause string    `json:"cause,omitempty"` // such as "cause code 0"
	At    time.Time `json:"at"`
	// Registered is when our registration started (Registration.Since);
	// Until is when other nodes should know our address.
	Registered time.Time `json:"registered"`
	Until      time.Time `json:"until"`
}

// Inbound is the state of the listener for incoming AllStar links.
type Inbound struct {
	Listening bool `json:"listening"`
	Port      int  `json:"port"`
	// Reason says why the node is not listening ("ASL is not the active
	// mode", a bind error).
	Reason      string   `json:"reason,omitempty"`
	LastRefused *Refused `json:"lastRefused,omitempty"`
}

// Refused is an incoming link the node turned down.
type Refused struct {
	Node string `json:"node"`           // empty for an app
	Name string `json:"name,omitempty"` // the calling name, if any
	// App: a phone app or the Web Transceiver; Callsign is its callsign
	// once AllStarLink confirmed it.
	App      bool      `json:"app,omitempty"`
	Callsign string    `json:"callsign,omitempty"`
	Addr     string    `json:"addr,omitempty"` // the source IP
	At       time.Time `json:"at"`
	Reason   string    `json:"reason"` // the rule that refused it
	Busy     bool      `json:"busy,omitempty"`
}

// LinkStats are the counters of the current AllStar or EchoLink link, for
// diagnosing audio problems. Proto says which: "" (AllStar, the IAX2
// counters) or "echolink" (audio packets; RxVoiceFull is the packets
// received, TxVoice the packets sent, Late the duplicate or late packets
// dropped, ParseErrors the undecodable ones, Dropped the frames lost
// because a receive queue was full, in the connection or the mode, and
// TxErrors the packets the socket refused).
type LinkStats struct {
	Proto       string `json:"proto,omitempty"`
	RxVoiceFull uint64 `json:"rxVoiceFull"` // voice full frames received
	RxVoiceMini uint64 `json:"rxVoiceMini"` // voice mini frames received
	TxVoice     uint64 `json:"txVoice"`
	VNAKSent    uint64 `json:"vnakSent"`
	VNAKRecv    uint64 `json:"vnakRecv"`
	Retransmits uint64 `json:"retransmits"`
	ParseErrors uint64 `json:"parseErrors"`
	Dropped     uint64 `json:"dropped"`
	Gaps        uint64 `json:"gaps"`
	Late        uint64 `json:"late,omitempty"`
	TxErrors    uint64 `json:"txErrors,omitempty"`
}

// Status is a snapshot of a mode for the UI. It never carries a password.
type Status struct {
	Mode   string    `json:"mode"`
	Title  string    `json:"title"`
	Active bool      `json:"active"`
	State  State     `json:"state"`
	Target *Target   `json:"target,omitempty"`
	Since  time.Time `json:"since,omitempty"` // when State was entered
	// Detail is a short line about the login or link ("TG 91", "logged in
	// to the directory").
	Detail string `json:"detail,omitempty"`
	Error  string `json:"error,omitempty"` // why the last attempt failed
	// ReceiveOnly: the link is up but the reflector lets the node listen
	// only (a D-Star REF login answered "OKRO"); push-to-talk is refused.
	ReceiveOnly bool `json:"receiveOnly,omitempty"`
	// Note is a remark that is not an error: a call the mode did not pass
	// on and why ("TG 91 is static on TS1; not sent on TS2"). The mode
	// clears it on the next call or tune that goes through.
	Note string `json:"note,omitempty"`
	// LinkDown: IPSC3 only. The tuned dynamic talkgroups whose link on the
	// server is down (timed out with no voice, or taken by another
	// talkgroup). The tune is kept: the next key-up on it, or tuning it
	// again, links it again.
	LinkDown []LinkDown `json:"linkDown,omitempty"`
	// LinkUp: IPSC3 only. The tuned dynamic talkgroups whose link on the
	// server is up, and when it drops unless someone talks on it.
	LinkUp []LinkUp `json:"linkUp,omitempty"`
	// Talker is who is talking now; with two calls at once (one per slot,
	// Talkers) the one that started last.
	Talker *Talker `json:"talker,omitempty"`
	// Talkers: every current talker, one per slot, on a mode that runs on
	// both slots of a duplex hat (set only then, and only while someone
	// talks). Ordered by slot.
	Talkers []Talker `json:"talkers,omitempty"`
	// Slots: the two slots of a DMR mode that runs on both slots of a
	// duplex hat, each with its own tune (set only for such a mode).
	// Target is then the slot tuned last.
	Slots []SlotStatus `json:"slots,omitempty"`
	// Hang: the call hang of a DMR mode with statics, or of AllStar with
	// monitored nodes, while nothing is tuned (with a tune per slot, in Slots
	// instead).
	Hang *Hang `json:"hang,omitempty"`
	// Monitors: the nodes AllStar listens to while it is not linked, in the
	// order of the setting.
	Monitors []Monitor `json:"monitors,omitempty"`
	// Registration: AllStar only.
	Registration *Registration `json:"registration,omitempty"`
	// RefusedOut: AllStar only. The last node that refused or hung up on a
	// link while our registration was new, until a link works or Until.
	RefusedOut *RefusedOut `json:"refusedOut,omitempty"`
	// Inbound: the listener for incoming links (AllStar, when turned on).
	Inbound *Inbound `json:"inbound,omitempty"`
	// Link: counters of the current link (AllStar and EchoLink).
	Link *LinkStats `json:"link,omitempty"`
	// Links: the far side's link list (AllStar) or conference members, when known.
	Links []string `json:"links,omitempty"`
	// Levels: the level report of the last recording (echo test only).
	Levels *audio.Report `json:"levels,omitempty"`
}

// LinkDown is a tuned talkgroup whose link on an IPSC3 server is down: TG
// on timeslot Slot (1 or 2; 0 is the mode's default timeslot).
type LinkDown struct {
	Slot int    `json:"slot"`
	TG   uint32 `json:"tg"`
}

// LinkUp is a tuned talkgroup linked on an IPSC3 server: TG on timeslot
// Slot (as in LinkDown). Until is when the link drops with no more voice on
// it; zero while a call holds it (voice in the last moment, or our own
// transmission). Seconds is the whole window a voice gives it.
type LinkUp struct {
	Slot    int       `json:"slot"`
	TG      uint32    `json:"tg"`
	Until   time.Time `json:"until,omitzero"`
	Seconds int       `json:"seconds"`
}

// Monitor is a node AllStar listens to while it is not linked to one
// (docs/ASL_MONITOR.md): a link that never transmits.
type Monitor struct {
	Node string `json:"node"`
	// State is connected, connecting, error (Error says why; it is tried
	// again) or idle (not listening: the node is linked elsewhere or in the
	// background, or the far node ended the link, see Error).
	State State  `json:"state"`
	Error string `json:"error,omitempty"`
}

// SlotStatus is one slot of a DMR mode that runs on both slots of a duplex
// hat: its own target (nil: not linked on this slot), state, detail line and
// talker.
type SlotStatus struct {
	Slot   int     `json:"slot"`
	Target *Target `json:"target,omitempty"`
	// State is the mode's state for a linked slot (connecting, connected,
	// error), and ready (or starting, before the login) for a slot that is
	// not linked.
	State  State   `json:"state"`
	Detail string  `json:"detail,omitempty"`
	Talker *Talker `json:"talker,omitempty"`
	// Hang: the call hang of a slot with nothing tuned (see Status.Hang).
	Hang *Hang `json:"hang,omitempty"`
}

// Hang is a running call hang: after a group call ends on a slot with
// nothing tuned, only its talkgroup plays there, and a keyup goes to it,
// until Until.
type Hang struct {
	TG    uint32    `json:"tg"`             // AllStar: the node number
	Slot  int       `json:"slot,omitempty"` // the talkgroup's timeslot
	Until time.Time `json:"until"`
}

// Heard is one finished (or, with a zero End, ongoing) call, in the one
// format the node keeps for every mode.
type Heard struct {
	Mode     string        `json:"mode"`
	Callsign string        `json:"callsign,omitempty"`
	Name     string        `json:"name,omitempty"`
	Place    string        `json:"place,omitempty"`
	Country  string        `json:"country,omitempty"` // filled by the API like Talker's
	CC       string        `json:"cc,omitempty"`
	ID       uint32        `json:"id,omitempty"`
	Target   string        `json:"target,omitempty"`
	Via      string        `json:"via,omitempty"` // "rf" (hat) or "local" (analog radio): heard on the node's own radio; "web": the web app's push-to-talk
	Slot     int           `json:"slot,omitempty"`
	Start    time.Time     `json:"start"`
	End      time.Time     `json:"end,omitempty"`
	Duration time.Duration `json:"durationNs,omitempty"`
	// NoAudio: a network call with no speech, never sent to the radio.
	NoAudio bool `json:"noAudio,omitempty"`
	// BER and Loss are the received quality of an RF call on the MMDVM hat
	// (DMR only), as fractions: the bit error rate of the voice and the
	// share of voice bursts lost. Absent for every other call.
	BER  *float64 `json:"ber,omitempty"`
	Loss *float64 `json:"loss,omitempty"`
}

// Mode is one network. The node builds it from its settings (Spec.New),
// calls Start when the operator selects it and Stop when another mode is
// selected; a Mode can be started again after Stop. Methods are safe for
// concurrent use.
type Mode interface {
	// Name is the mode's name (AllStar, EchoLink, ...).
	Name() string
	// Start brings the mode up: a directory or master login when it has
	// one. It returns once the start is under way; progress shows in
	// Status and Events.
	Start(ctx context.Context) error
	// Connect links to t, dropping a link the mode already has. It
	// returns once the attempt is under way (or with an error when t is
	// not valid for the mode); the outcome shows in Status and Events.
	Connect(ctx context.Context, t Target) error
	// Disconnect drops the link. The mode stays started.
	Disconnect(ctx context.Context) error
	// Stop drops the link and logs out. It waits for the mode's
	// goroutines (bounded).
	Stop() error

	// Send is one frame of the radio's audio for the network, called
	// every 20 ms while the local station transmits. It never blocks.
	Send(f audio.Frame)
	// EndTx says the local station stopped transmitting.
	EndTx()
	// Recv carries the network's audio for the radio. The channel stays
	// the same for the life of the Mode.
	Recv() <-chan audio.Frame
	// Talking reports whether the network is sending audio now (keyed),
	// including short gaps between frames.
	Talking() bool

	// Events carries what the mode reports. The channel stays the same
	// for the life of the Mode; events are dropped when it is full.
	Events() <-chan Event
	// Status is a snapshot for the UI.
	Status() Status
}

// Muter is a Mode that can run in the background, connected and tuned but
// not the active mode: received calls still raise talk events, and their
// audio is dropped before any vocoder or codec sees it. Base implements
// it; a mode that decodes before Deliver overrides it to skip the decode.
type Muter interface {
	SetMuted(on bool)
	Muted() bool
}

// Background is implemented by a mode that has work to do whenever it is
// configured, active or not: AllStar registers with AllStarLink and sends
// status reports while it runs and watches for it to start. The node runs RunBackground in its own
// goroutine until ctx ends (the settings changed or the node stops).
type Background interface {
	RunBackground(ctx context.Context)
}

// NamesPerson reports whether a talker of mode m with callsign call is the
// person speaking, so the callsign's owner may be named from a callsign list
// (radioid.net, hamdb.org). An AllStar node is usually a hub under someone's
// callsign and the echo test is no one. On EchoLink only a plain callsign is
// one person (on a PC or a phone): a link (-L), a repeater (-R) or a
// conference (*NAME*) carries whoever talks through it, not its owner.
func NamesPerson(m, call string) bool {
	switch m {
	case AllStar, EchoTest:
		return false
	case EchoLink:
		return call != "" && !strings.ContainsAny(call, "-*/ ")
	}
	return true
}
