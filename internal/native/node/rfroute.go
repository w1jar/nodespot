package node

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/dv/vocoder/ambe3000"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
	"github.com/w1jar/nodespot/internal/native/mode/echotest"
	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// dmrHat is true when the modem runs DMR.
func (e *Engine) dmrHat() bool {
	return e.o.ModemConfig.HatMode == "" || e.o.ModemConfig.HatMode == HatDMR
}

// ysfHat reports whether the radio is an MMDVM hat in its YSF mode.
func (e *Engine) ysfHat() bool { return e.o.RF != nil && e.o.ModemConfig.HatMode == HatYSF }

// envFor is the environment of mode name under c: env, plus RFBothSlots
// when the mode is a DMR network on a duplex hat: the selected mode owns the
// radio and gets both of its slots.
func (e *Engine) envFor(c *Config, name string) mode.Env {
	env := e.env(c)
	env.Title = c.ModeTitle(name)
	if hw, ok := env.AMBE.(*ambe3000.Client); ok {
		env.AMBE = modeAMBE{e: e, c: hw, name: name} // takes the pin in Split
	}
	env.RFBothSlots = e.bothSlots(c, name, env)
	if env.RFBothSlots {
		env.RFSlot = dv.OnlySlot(c.Modes[name])
	}
	return env
}

// hatFor is the MMDVM hat's details for the Homebrew login: set when the
// radio preset is mmdvm and a receive frequency is configured. The
// frequencies are the configured ones, without the board offsets; a simplex
// hat (or no transmit frequency) transmits on the receive frequency.
func (e *Engine) hatFor(c *Config) mode.Hat {
	r := c.Station.Radio
	if radio.Canonical(radio.Preset(r.Preset)) != radio.PresetMMDVM {
		return mode.Hat{}
	}
	s := r.MMDVM.Resolved()
	if s.RXFreqHz == 0 {
		return mode.Hat{}
	}
	h := mode.Hat{Set: true, RXHz: s.RXFreqHz, TXHz: s.TXFreqHz, ColorCode: s.ColorCode, PowerPct: -1}
	// In Split each network sees a simplex hotspot, so the login says so.
	if !s.Duplex || s.Split || h.TXHz == 0 {
		h.TXHz = h.RXHz
	}
	if r.MMDVM != nil && r.MMDVM.RFPower != nil {
		h.PowerPct = min(max(s.RFPower, 0), 99)
	}
	return h
}

// hatPackageFor is the Homebrew package name of the MMDVM hat, read from
// the modem's GET_VERSION description at each login: "MMDVM_MMDVM_HS" for
// an MMDVM_HS board, as other hotspot software names it. Before the modem
// has answered it is "MMDVM", the protocol family alone. Nil with no hat.
func (e *Engine) hatPackageFor(c *Config) func() string {
	h := e.hatFor(c)
	if !h.Set {
		return nil
	}
	duplex := h.TXHz != h.RXHz
	m := e.o.Modem
	return func() string {
		if m == nil {
			return mmdvm.PackageName("", duplex)
		}
		return mmdvm.PackageName(m.Status().Description, duplex)
	}
}

func (e *Engine) bothSlots(c *Config, name string, env mode.Env) bool {
	if name == mode.BM && mode.BMConnection(env, c.Modes[name]) != mode.ConnHomebrew {
		return false // Rewind carries one talkgroup on one slot
	}
	if name == mode.Beacon {
		return false // its server takes timeslot 2 only
	}
	if e.o.RF == nil || !IsDMRNet(name) || !e.dmrHat() || len(e.o.RF.Slots()) != 2 {
		return false
	}
	return !env.RFSplit // in Split each mode has one slot
}

// IsDMRNet reports whether a mode is a DMR network (one that carries a
// DMR radio's AMBE frames as they are).
func IsDMRNet(d string) bool {
	return d == mode.BM || d == mode.TGIF || d == mode.Beacon || mode.IsDMRPlus(d)
}

// hatName is the hat's mode as the user knows it. It is ModeInfo.Radio of the
// Parrot, which records the radio's frames and plays them back as they came,
// with no vocoder (rf.Parrot).
func (e *Engine) hatName() string {
	switch e.o.ModemConfig.HatMode {
	case HatDStar:
		return "D-Star"
	case HatYSF:
		return "YSF"
	case HatNXDN:
		return "NXDN"
	case HatP25:
		return "P25"
	}
	return "DMR"
}

// airCodec is the codec of the voice frames the hat's radio carries.
func (e *Engine) airCodec() network.Codec {
	switch e.o.ModemConfig.HatMode {
	case HatDStar:
		return network.CodecDStar
	case HatP25:
		return network.CodecIMBE
	}
	return network.CodecAMBE
}

// parrotCodec is the codec setting of the Parrot in c (plain by default). It is
// for an analog radio: on a hat the Parrot has none.
func (e *Engine) parrotCodec(c *Config) string {
	if e.parrotRadio(mode.EchoTest) {
		return echotest.CodecPlain
	}
	return echotest.CodecOf(c.Modes[mode.EchoTest])
}

// parrotRadio reports whether the hat's radio reaches mode name as frames the
// Parrot records and replays (rf.Parrot): there is a hat, in any mode, and
// the mode is Parrot.
func (e *Engine) parrotRadio(name string) bool {
	return e.o.RF != nil && name == mode.EchoTest
}

// parrotAudio reports whether the browser's audio to mode name goes to
// rf.Parrot: not on a D-Star hat, where nothing can code it for the radio.
func (e *Engine) parrotAudio(name string) bool {
	return e.parrotRadio(name) && e.airCodec() != network.CodecDStar
}

// IsReflectorMode reports whether a mode is a YSF or NXDN reflector client,
// which any radio with AMBE+2 voice frames can use (see rf.Reflector).
func IsReflectorMode(d string) bool { return d == mode.YSF || d == mode.NXDN }

// ownMode reports whether mode name is the hat's own: its calls pass as they
// are. The DMR networks are a DMR hat's.
func (e *Engine) ownMode(name string) bool {
	switch e.o.ModemConfig.HatMode {
	case HatDStar:
		return name == mode.DStar
	case HatYSF:
		return name == mode.YSF
	case HatNXDN:
		return name == mode.NXDN
	case HatP25:
		return name == mode.P25
	}
	return IsDMRNet(name)
}

// offRadio reports whether mode in has no way to the node's radio at all:
// D-Star (mode.PlayOnly) on every hat but a D-Star one, and on a node with no
// radio. It is for the browser's Listen and push-to-talk only: its audio is
// never coded again for the radio, and the radio's calls are not passed to it.
// An analog radio plays it.
func (e *Engine) offRadio(in *instance) bool {
	return in != nil && playOnly(in.m) && !e.analogRadio() && !(e.o.RF != nil && e.ownMode(in.name))
}

// analogRadio reports whether the node has a sound-chip radio. It does not
// change while the engine runs.
func (e *Engine) analogRadio() bool {
	return e.o.RF == nil && e.o.Modem == nil && !e.o.RadioAbsent && e.info.Interface.Preset != radio.PresetMMDVM
}

// reflectorRadio reports whether the hat's radio reaches mode name through
// calls repacked for its reflectors (rf.Reflector): the mode is YSF or NXDN
// and the hat is another one with AMBE+2 voice frames.
func (e *Engine) reflectorRadio(name string) bool {
	return e.o.RF != nil && e.airCodec() == network.CodecAMBE && IsReflectorMode(name) && !e.ownMode(name)
}

// readdressRadio reports whether the hat's radio reaches mode name with its
// own voice frames under another address (rf.Readdress): a DMR network on a
// YSF or NXDN hat.
func (e *Engine) readdressRadio(name string) bool {
	return e.o.RF != nil && e.airCodec() == network.CodecAMBE && IsDMRNet(name) && !e.ownMode(name)
}

// bridgedRadio reports whether the hat's radio reaches mode name as audio
// (rf.Bridge), because the mode has no voice frames (ASL, EchoLink) or not
// the radio's: P25 and M17 on a hat with AMBE+2 frames; the DMR networks,
// YSF, NXDN and M17 on a P25 hat. Nothing can code D-Star's for the radio.
func (e *Engine) bridgedRadio(name string) bool {
	if e.o.RF == nil || e.ownMode(name) || e.airCodec() == network.CodecDStar {
		return false
	}
	switch name {
	case mode.AllStar, mode.EchoLink, mode.P25, mode.M17:
		return true
	}
	return e.airCodec() == network.CodecIMBE && ambeMode(name)
}

// bridgeNeedsAMBE reports whether the bridge of mode name codes AMBE+2: for
// the radio's frames, or on a P25 hat (whose coder is built in) for the
// mode's.
func (e *Engine) bridgeNeedsAMBE(name string) bool {
	return e.bridgedRadio(name) && (e.airCodec() == network.CodecAMBE || ambeMode(name))
}

// transcodedRadio reports whether a bridged mode codes the audio again, so
// the radio's call passes two vocoders. ASL and EchoLink carry audio.
func (e *Engine) transcodedRadio(name string) bool {
	return e.bridgedRadio(name) && name != mode.AllStar && name != mode.EchoLink
}

// radioText is ModeInfo.Radio of mode name, and the warning that goes with
// it, for the radio on the hat: "DMR, repacked" (the same voice frames in
// other calls), "DMR, via vocoder" (decoded to audio) or "DMR, transcoded"
// (two vocoders), with the hat's mode, and "" when the mode carries the
// radio's own calls or cannot take them.
func (e *Engine) radioText(name string) (text, warning string) {
	hat := e.hatName()
	switch {
	case e.parrotRadio(name):
		return hat, ""
	case e.reflectorRadio(name), e.readdressRadio(name):
		return hat + ", repacked", ""
	case e.transcodedRadio(name):
		return hat + ", transcoded", TranscodeWarning(hat, name)
	case e.bridgedRadio(name):
		return hat + ", via vocoder", ""
	}
	return "", ""
}

// TranscodeWarning is the quality warning for a radio of mode hat ("DMR") on
// a mode it reaches through two vocoders.
func TranscodeWarning(hat, name string) string {
	to, radio := "", ""
	switch {
	case name == mode.P25:
		to, radio = "P25", "a P25"
	case name == mode.M17:
		to, radio = "M17", "an M17"
	case name == mode.YSF:
		to, radio = "YSF", "a YSF"
	case name == mode.NXDN:
		to, radio = "NXDN", "an NXDN"
	case IsDMRNet(name):
		to, radio = "DMR", "a DMR"
	default:
		return ""
	}
	article := "A "
	if hat == "NXDN" {
		article = "An "
	}
	return article + hat + " radio reaches " + to + " through two vocoders, which loses audio quality. Use " + radio + " radio for the best audio."
}

// ambeVocoder is the AMBE vocoder the bridge uses: Options.AMBE, the AMBE
// chip when one is configured, or one client of the software vocoder shared
// by every bridge, at the configured address.
func (e *Engine) ambeVocoder() vocoder.AMBE {
	if e.o.AMBE != nil {
		return e.o.AMBE
	}
	e.mu.Lock()
	a := e.cfg.Station.Advanced
	e.mu.Unlock()
	if hw := e.hwVocoder(a); hw != nil {
		return hw
	}
	addr := a.MD380
	if addr == "" {
		addr = dv.DefaultMD380
	}
	timeout := time.Duration(a.MD380TimeoutMS) * time.Millisecond
	e.ambeMu.Lock()
	defer e.ambeMu.Unlock()
	if e.ambeOwn == nil {
		e.ambeOwn = vocoder.NewMD380(addr, timeout)
	} else {
		e.ambeOwn.Reconfigure(addr, timeout)
	}
	return e.ambeOwn
}

// closeAMBE closes the vocoder client the engine made.
func (e *Engine) closeAMBE() {
	e.ambeMu.Lock()
	own, own2, hw := e.ambeOwn, e.voc2.own, e.ambeHW
	e.ambeOwn, e.voc2.own, e.ambeHW, e.pin = nil, nil, nil, vocPin{}
	e.ambeMu.Unlock()
	if hw != nil {
		_ = hw.Close()
	}
	if own != nil {
		_ = own.Close()
	}
	if own2 != nil {
		_ = own2.Close()
	}
}

// syncRF links the RF endpoint's slots to the active mode in (nil: none).
// The selected mode owns the radio: a mode that carries the modem's frames
// (the DMR networks on a DMR hat) gets RF calls, on both slots of a duplex
// hat when it runs on both (Env.RFBothSlots; one connection, calls split by
// slot) and on the one slot of a simplex hat. A mode with the same voice
// frames in other calls gets them through rf.Reflector (YSF, NXDN) or
// rf.Readdress (a DMR network), and one with none or other frames through
// rf.Bridge, as audio; both on the one slot (slot 2 of a duplex hat). The
// Parrot on any hat gets them through rf.Parrot, which replays the frames
// with no vocoder, on the slot each call came in on. D-Star cannot take
// them: RF calls are dropped, and the note says why.
//
// The slot of a mode on one slot is its Timeslot setting (default 2; see
// radioSlot): a duplex hat links the mode to that slot, and a simplex hat
// marks the calls it sends with it (direct mode TS1 or TS2, pushed to the
// modem here on every mode change and settings save). Called with opMu
// (Close calls it with nil).
func (e *Engine) syncRF(in *instance) {
	if e.o.RF == nil {
		return
	}
	slots := e.o.RF.Slots()
	if len(slots) == 0 {
		return
	}
	if e.splitOn() {
		e.syncSplit() // each slot follows its own mode
		return
	}
	// The web UI shows a tile per timeslot only while the mode runs on both
	// slots (web/src/lib/hatsplit.ts duplexSlotTiles); every other mode has
	// the one tile, which Listen reaches as slot 0.
	e.listenSlots.Store(len(slots) == 2 && in != nil && in.env.RFBothSlots && in.env.RFSlot == 0)
	if e.rfSplit {
		e.rfSplit = false
		e.rfKey = "" // from Split: relink every slot
	}
	want := e.radioSlot(in)
	if m, ok := e.o.Modem.(interface{ SetMarkSlot(int) }); ok {
		m.SetMarkSlot(want)
	}
	// The slot the mode is linked to: its Timeslot when the endpoint has
	// it, else the last slot (the only one of a simplex modem).
	slot := slots[len(slots)-1]
	if slices.Contains(slots, want) {
		slot = want
	}
	note := ""
	var fm mode.FrameMode
	frames := e.o.ModemConfig.RFFrames()
	pick := "select a mode other than D-Star"
	if e.dmrHat() {
		pick = "select BrandMeister, TGIF or another DMR network"
	}
	hint := " " + strings.ToUpper(pick[:1]) + pick[1:] + "."
	bridge := in != nil && e.bridgedRadio(in.name)
	parrot := in != nil && e.parrotRadio(in.name)
	e.bridged.Store(bridge || parrot) // their audio goes to the hat's radio, not the analog one
	switch {
	case in == nil || bridge || parrot:
	case e.offRadio(in):
		// Not left to Link's codec check: a mode has no codec until it runs.
		note = "RF calls are not passed to " + in.name + ": it is for the browser only, never on the radio." + hint
	default:
		var ok bool
		if fm, ok = in.m.(mode.FrameMode); !ok {
			note = "RF calls are not passed to " + in.name + ": it does not carry " + frames + " frames." + hint
			fm = nil
		}
	}
	// One mode on every slot of the endpoint. A mode that runs on both
	// slots is split into one view per slot; any other gets its Timeslot
	// (default 2; the only slot of a simplex modem) and the rest stay unlinked.
	have := fm != nil || bridge || parrot // a mode is linked to the radio
	e.airLinked.Store(e.airRF && have)    // "Now calling" follows the hat's air
	// A mode on one slot of a duplex hat (including a DMR network limited to
	// one slot by its Timeslots setting) hears the radio on either slot (see
	// rf.ShareAny); Parrot and the modes on both slots handle each slot already.
	onBoth := fm != nil && !bridge && in != nil && in.env.RFBothSlots && in.env.RFSlot == 0
	anySlot := have && !parrot && len(slots) == 2 && !onBoth
	both := (parrot || onBoth) && len(slots) == 2
	refl := fm != nil && in != nil && e.reflectorRadio(in.name)
	readdr := fm != nil && in != nil && e.readdressRadio(in.name)
	key := ""
	if have {
		key = fmt.Sprintf("%p|%t|%t|%t|%t|%d|%t", in, both, refl, bridge, parrot, slot, anySlot)
		if refl || bridge || readdr {
			key += fmt.Sprintf("|%d", e.unlinkTG()) // a changed dial plan builds a new one
		}
	}
	if key == "" || key != e.rfKey {
		for _, n := range slots {
			_ = e.o.RF.Link(n, nil)
		}
		e.radioLast.Store(nil)
		e.bridgeRF.Store(nil) // the old bridge is gone; bridge() sets the new one
		if refl {
			fm = e.reflector(in, fm, slot)
		}
		if readdr {
			fm = e.readdress(in, fm)
		}
		if bridge {
			fm = e.bridge(in, slot)
		}
		if parrot {
			fm = e.parrot(in)
		}
		views := map[int]mode.FrameMode{slot: fm}
		if anySlot {
			vs, last := rf.ShareAny(fm, slots, slot)
			e.radioLast.Store(&last)
			views = map[int]mode.FrameMode{}
			for i, v := range vs {
				views[slots[i]] = v
			}
		}
		if both {
			views = map[int]mode.FrameMode{}
			for i, v := range rf.Share(fm, slots) {
				views[slots[i]] = v
			}
		}
		linkErr, linked := error(nil), false
		for _, n := range slots {
			if v, ok := views[n]; ok && v != nil {
				if err := e.o.RF.Link(n, v); err == nil {
					linked = true
				} else if linkErr == nil {
					linkErr = err
				}
			}
		}
		e.rfKey = key
		if linkErr != nil {
			e.rfKey = ""
			if !linked {
				have = false // nothing reaches the radio: do not wait for its air
				e.airLinked.Store(false)
			}
			if in != nil && note == "" {
				note = "RF calls are not passed to " + in.name + ": it does not carry " + frames + " frames (" + linkErr.Error() + ")." + hint
			}
		}
	}
	// With no mode selected the endpoint still shows an RF call as a
	// talker (nothing is sent); with a mode that cannot carry it, it only
	// drops the call.
	blocked := ""
	if in != nil && !have {
		blocked = in.name
	}
	if u, ok := e.o.RF.(interface{ SetUnlinked(blocked, hint string) }); ok {
		u.SetUnlinked(blocked, pick)
	}
	e.setRFNote(note)
}

// radioSlot is the Timeslot of mode in for the hat's radio: the mode's
// "slot" setting, 1 or 2, default 2 (the hotspot convention). BrandMeister has
// no such setting and uses 2; no mode at all too.
func (e *Engine) radioSlot(in *instance) int {
	if in == nil {
		return mode.DefaultRadioSlot
	}
	if s := in.slot.Load(); s != 0 {
		return int(s) // Split: the slot the mode is selected on
	}
	if in.name == mode.Beacon {
		return mode.DefaultRadioSlot // no Timeslot setting: TS2, whatever an old saved value says
	}
	if in.env.RFBothSlots && (in.env.RFSlot == 1 || in.env.RFSlot == 2) {
		return in.env.RFSlot // Timeslots: TS1 only or TS2 only
	}
	return mode.RadioSlot(in.settings)
}

func (e *Engine) setRFNote(note string) {
	e.mu.Lock()
	changed := e.rfNote != note
	e.rfNote = note
	e.mu.Unlock()
	if note != "" && changed {
		e.log.Info("rf: " + note)
	}
}

// rfNoteText is why RF calls are dropped now, or "".
func (e *Engine) rfNoteText() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.rfNote
}

// callOf is look as a callsign by ID, nil when there is no list.
func callOf(look Lookup) func(uint32) string {
	if look == nil {
		return nil
	}
	return func(id uint32) string {
		if p, ok := look(id, ""); ok {
			return p.Callsign
		}
		return ""
	}
}

// hatStation is the hat's radio as mode name reaches it, with the node's own
// ID on it (0: none) and the ID lists of the radio's mode.
type hatStation struct {
	air    rf.HatAir
	id     uint32 // the node's ID for a caller with none
	zero   bool   // such a caller carries ID 0 instead
	call   string // the node's callsign
	callOf func(uint32) string
	idOf   func(string) uint32
}

func (e *Engine) hatStation(name string) hatStation {
	e.mu.Lock()
	st := e.cfg.Station
	e.mu.Unlock()
	h := hatStation{air: rf.HatAir{Name: e.hatName(), Codec: e.airCodec()}, call: st.Callsign,
		id: st.DMRID, zero: st.FallbackID == FallbackIDZero, callOf: callOf(e.o.Callers), idOf: e.o.CallerID}
	hat := e.o.ModemConfig.HatMode
	if e.dmrHat() {
		return h
	}
	h.air.NameID = callOf(e.o.Callers) // P25 uses DMR IDs too
	if name == mode.NXDN {
		h.air.NameID = callOf(e.o.NXDNCallers)
	}
	switch hat {
	case HatYSF: // no IDs on the air, and no talkgroups
		h.air.Calls, h.air.Src = true, st.Callsign
		h.id, h.idOf = 0, nil
	case HatNXDN:
		h.air.OwnIDs, h.air.MaxTG, h.air.GroupUnlink = true, 65535, true
		h.id, h.callOf, h.idOf = st.NXDNID, callOf(e.o.NXDNCallers), e.o.NXDNCallerID
	case HatP25:
		h.air.OwnIDs = name == mode.NXDN
		h.air.MaxTG, h.air.GroupUnlink = 65535, true
	}
	return h
}

// reflector wraps YSF or NXDN mode in, which carries the radio's frames as
// fm, for the hat's radio on slot (see rf.Reflector).
func (e *Engine) reflector(in *instance, fm mode.FrameMode, slot int) mode.FrameMode {
	h := e.hatStation(in.name)
	return rf.NewReflector(rf.ReflectorConfig{Mode: fm, Air: h.air, Slot: slot, Link: e.linker(in), Unlink: e.unlinker(in),
		CallOf: h.callOf, IDOf: h.idOf, StationID: h.id, ZeroFallback: h.zero,
		UnlinkTG: e.unlinkTG(), TalkTG: e.talkTG(), Logger: e.log})
}

// readdress wraps DMR network in, which carries the radio's frames as fm,
// for the radio of a YSF or NXDN hat (see rf.Readdress).
func (e *Engine) readdress(in *instance, fm mode.FrameMode) mode.FrameMode {
	h := e.hatStation(in.name)
	c := rf.ReaddressConfig{Mode: fm, Air: h.air, TalkTG: e.talkTG(), StationID: h.id, StationCall: h.call,
		CallOf: h.callOf, DMRID: e.o.CallerID, AirID: h.idOf, Logger: e.log}
	if h.zero {
		c.StationID = 0
	}
	return rf.NewReaddress(c)
}

// bridge wraps mode in for the hat's radio on slot (see rf.Bridge).
func (e *Engine) bridge(in *instance, slot int) mode.FrameMode {
	e.mu.Lock()
	lv := e.bridgeLevelsLocked(e.levelPathOf(in.name), e.levelCodecOf(in.name))
	e.mu.Unlock()
	h := e.hatStation(in.name)
	c := rf.BridgeConfig{Levels: lv, Mode: in.m, Air: h.air, AMBE: e.vocoderFor(slot), Slot: slot,
		Target: e.dialTarget(in), Link: e.targetLinker(in), Unlink: e.unlinker(in),
		CallOf: h.callOf, IDOf: h.idOf, StationID: h.id, ZeroFallback: h.zero,
		OnTalk: e.rfOnlyEvent, UnlinkTG: e.unlinkTG(), TalkTG: e.talkTG(), Logger: e.log}
	c.Tap = e.bridgeTap(slot)
	b := rf.NewBridge(c)
	if in.slot.Load() == 1 {
		e.bridgeRF1.Store(b) // Split: the bridge on TS1
	} else {
		e.bridgeRF.Store(b)
	}
	return b
}

// parrot wraps the Parrot mode in, for the hat's radio (see rf.Parrot). Its
// length cap and playback delay are the mode's own.
func (e *Engine) parrot(in *instance) mode.FrameMode {
	delay, err := in.settings.Int(echotest.KeyDelay, int(echotest.DefaultDelay/time.Millisecond))
	if err != nil || delay < 0 {
		delay = int(echotest.DefaultDelay / time.Millisecond)
	}
	e.mu.Lock()
	st := e.cfg.Station
	e.mu.Unlock()
	pc := rf.ParrotConfig{Mode: in.m, MaxFrames: echotest.MaxFrames, Air: e.airCodec(),
		Delay: time.Duration(delay) * time.Millisecond, StationID: st.DMRID, Callsign: echotest.Callsign, Logger: e.log}
	switch e.o.ModemConfig.HatMode {
	case HatDStar, HatYSF: // no IDs on the air: the node's callsign
		pc.StationID, pc.Src, pc.FollowTG = 0, st.Callsign, true
	case HatNXDN: // 16-bit IDs: never the DMR ID
		pc.StationID, pc.WebTG, pc.FollowTG = st.NXDNID, rf.ParrotTG, true
	case HatP25:
		pc.WebTG, pc.FollowTG = rf.ParrotTG, true
	}
	// The radio's frames are replayed as they came; the vocoder is for the
	// browser's push-to-talk (not needed on P25).
	pc.AMBE = e.vocoderFor(e.radioSlot(in))
	p := rf.NewParrot(pc)
	in.parrotRF.Store(p)
	return p
}

// dialTarget maps a number dialed on the radio to a target of mode in: the
// mode's own list first, then (P25, M17) the downloaded host lists, else the
// bare target, which the mode resolves itself. On a P25 hat a DMR network's
// target is the talkgroup, and a YSF or NXDN one a reflector of the lists.
func (e *Engine) dialTarget(in *instance) func(uint32) (mode.Target, error) {
	return func(n uint32) (mode.Target, error) {
		var t mode.Target
		var err error
		if IsReflectorMode(in.name) {
			return e.reflectorFor(in, strconv.FormatUint(uint64(n), 10))
		}
		if IsDMRNet(in.name) {
			t.ID = strconv.FormatUint(uint64(n), 10)
		} else if in.name == mode.M17 {
			t, err = mode.DialM17(n, e.m17Designators(in))
		} else {
			t, err = mode.DialTarget(in.name, n)
		}
		if err != nil {
			return t, err
		}
		if r, ok := in.settings.Reflector(t.ID); ok {
			return r, nil
		}
		if (in.name == mode.P25 || in.name == mode.M17) && e.o.Reflectors != nil {
			if r, ok := e.o.Reflectors(in.name, t.ID); ok {
				if r.ID == "" {
					r.ID = t.ID
				}
				return r, nil
			}
		}
		return t, nil
	}
}

// m17Designators lists the M17 reflectors the node knows: the mode's own
// list and the downloaded host list.
func (e *Engine) m17Designators(in *instance) []string {
	var out []string
	for _, r := range in.settings.Reflectors {
		out = append(out, r.ID)
	}
	if e.o.ReflectorNames != nil {
		out = append(out, e.o.ReflectorNames(mode.M17)...)
	}
	return out
}

// targetLinker links mode in to t as a call from the radio does, and
// remembers the tune like one made from the UI.
func (e *Engine) targetLinker(in *instance) func(mode.Target) error {
	return func(t mode.Target) error {
		if err := in.m.Connect(e.ctx, t); err != nil {
			return err
		}
		now := in.m.Status().Target
		go e.retuned(in, now)
		return nil
	}
}

// linker links reflector mode in to a reflector number dialed on the radio.
func (e *Engine) linker(in *instance) func(string) error {
	link := e.targetLinker(in)
	return func(ref string) error {
		t, err := e.reflectorFor(in, ref)
		if err != nil {
			return err
		}
		return link(t)
	}
}

// unlinker unlinks mode in, as a call to the unlink talkgroup from the radio does.
func (e *Engine) unlinker(in *instance) func() error {
	return func() error {
		if err := in.m.Disconnect(e.ctx); err != nil {
			return err
		}
		go e.retuned(in, nil)
		return nil
	}
}

// reflectorFor is reflectorTarget with the error a radio's dial gets.
func (e *Engine) reflectorFor(in *instance, ref string) (mode.Target, error) {
	t, ok := e.reflectorTarget(in, ref)
	if !ok {
		return t, fmt.Errorf("%s reflector %s is not in the reflector list", strings.ToUpper(in.name), ref)
	}
	return t, nil
}

// reflectorTarget finds reflector ref of mode in: in the mode's own
// reflector list, else in the downloaded host lists (Options.Reflectors).
func (e *Engine) reflectorTarget(in *instance, ref string) (mode.Target, bool) {
	want := strings.TrimLeft(strings.TrimSpace(ref), "0")
	if want == "" {
		return mode.Target{}, false
	}
	for _, t := range in.settings.Reflectors {
		if strings.EqualFold(strings.TrimLeft(strings.TrimSpace(t.ID), "0"), want) {
			return t, true
		}
	}
	if e.o.Reflectors == nil {
		return mode.Target{}, false
	}
	id := want
	if in.name == mode.YSF {
		if n, err := strconv.Atoi(want); err == nil {
			id = fmt.Sprintf("%05d", n)
		}
	}
	t, ok := e.o.Reflectors(in.name, id)
	if ok && t.ID == "" {
		t.ID = id
	}
	return t, ok
}

// bridgeLevels are the analog audio settings (AGCs and static gains) as the
// bridge uses them: the network to radio ones for the mode's audio to the
// radio, the radio to network ones for the radio's audio to the mode.
func bridgeLevels(p stepParams, path LevelPath, codec string) rf.Levels {
	p.rxAGC, p.txAGC = p.agcFor(path, codec)
	return rf.Levels{
		ToRadioAGC: p.modeAGC, ToRadioParams: p.txAGC, ToRadioGainDb: p.txGainDb,
		FromRadioAGC: p.radioAGC, FromRadioParams: p.rxAGC, FromRadioGainDb: p.rxGainDb,
	}
}

// listenTagOf is the tag of a Listen frame of a call on slot: the slot when
// the dashboard has a tile per timeslot (Split, or a DMR network on both
// slots of a duplex hat), else 0, the one tile (YSF, NXDN, P25, M17, the
// analog bridges, Parrot, a DMR network limited to one slot).
func (e *Engine) listenTagOf(slot int) int {
	if e.listenSlots.Load() {
		return slot
	}
	return 0
}

// bridgeTap publishes a bridge's audio to the listeners, tagged by listenTagOf.
func (e *Engine) bridgeTap(slot int) func(*audio.Frame) {
	return func(f *audio.Frame) { e.listen.Publish(e.listenTagOf(slot), f) }
}

// syncListenEmph switches the Listen pre-emphasis to the setting: on only for
// an MMDVM hat and a node with no radio, whose Listen audio is flat (an analog
// radio's audio carries its own, see Step). Called when e.params changes.
func (e *Engine) syncListenEmph() {
	e.mu.Lock()
	on := (e.o.RF != nil || e.o.RadioAbsent) && e.params.listenEmph
	e.mu.Unlock()
	e.listen.SetEmphasis(on)
}
