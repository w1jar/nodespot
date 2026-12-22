package rf

import (
	"strconv"
	"strings"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// HatAir says what the hat's radio puts on the air, for a mode that reaches
// it through a Bridge, a Reflector or a Readdress. The zero value is a DMR
// radio: AMBE+2 frames, DMR IDs and 24-bit talkgroups.
type HatAir struct {
	// Name is the radio's mode as the user knows it, for the log ("" is DMR).
	Name string
	// Codec is the codec of the radio's voice frames.
	Codec network.Codec
	// Calls is true for a radio that is sent callsigns and no IDs (YSF): a
	// call then always carries a name. Src, the node's callsign, stands for
	// a caller nothing is known of.
	Calls bool
	Src   string
	// OwnIDs is true when the radio's IDs are not the network side's (an
	// NXDN radio on a DMR network, a P25 radio on an NXDN reflector): an ID
	// of the network side is never put on the air as it is.
	OwnIDs bool
	// MaxTG is the largest talkgroup the radio can be sent (0: no limit). A
	// call on a larger one reaches it on the talk-through talkgroup, so an
	// answer on that talks on what is linked.
	MaxTG uint32
	// GroupUnlink makes a group call to the unlink talkgroup unlink too: not
	// every radio can make a private call to a number. On a DMR radio only
	// the private call does.
	GroupUnlink bool
	// NameID names an ID of the network side ("" unknown), for a caller the
	// mode gives no callsign for. Not used for a DMR radio (nil).
	NameID func(id uint32) string
}

func (a HatAir) name() string {
	if a.Name == "" {
		return "DMR"
	}
	return a.Name
}

// unlinks reports whether the radio's call h is the unlink call.
func (a HatAir) unlinks(h network.CallHeader, unlinkTG uint32) bool {
	return h.TG == unlinkTG && (h.Private || a.GroupUnlink)
}

// fitTG is the talkgroup a call on tg reaches the radio on: tg, or when it
// does not fit (MaxTG) the talk-through talkgroup talkTG.
func (a HatAir) fitTG(tg, talkTG uint32) uint32 {
	if a.MaxTG == 0 || tg <= a.MaxTG {
		return tg
	}
	if talkTG != 0 && talkTG <= a.MaxTG {
		return talkTG
	}
	return mode.FallbackTG
}

// callsign is the caller's callsign: src when it is one, else what the ID
// lists know of id, else "".
func (a HatAir) callsign(src string, id uint32) string {
	if src = strings.TrimSpace(src); src != "" && !digits(src) {
		return src
	}
	if a.NameID != nil && id != 0 {
		return a.NameID(id)
	}
	return ""
}

// airSrc is the source callsign the radio is sent for a caller: src as it is
// on a radio that is sent IDs, else the caller's callsign, ID or the node's
// callsign, whichever is known first.
func (a HatAir) airSrc(src string, id uint32) string {
	if !a.Calls {
		return src
	}
	if c := a.callsign(src, id); c != "" {
		return c
	}
	if id != 0 {
		return strconv.FormatUint(uint64(id), 10)
	}
	return a.Src
}

func digits(s string) bool {
	return strings.Trim(s, "0123456789") == ""
}

// linkChanged reports whether the RF call h was keyed up before the link of m
// last changed (a call the hat held for late entry; mode.ErrLinkChanged). A
// mode that does not tell says no.
func linkChanged(m mode.Mode, h network.CallHeader) bool {
	k, ok := m.(interface {
		KeyedBeforeLink(network.CallHeader) bool
	})
	return ok && k.KeyedBeforeLink(h)
}

// dmrNet reports whether mode name is a DMR network.
func dmrNet(name string) bool {
	switch mode.BaseOf(name) {
	case mode.BM, mode.DMR, mode.TGIF, mode.Beacon:
		return true
	}
	return false
}

// tgOf is s as a talkgroup, 0 when it is not one.
func tgOf(s string) uint32 {
	n, err := strconv.ParseUint(strings.TrimSpace(s), 10, 32)
	if err != nil || n > mode.DialTGMax {
		return 0
	}
	return uint32(n)
}
