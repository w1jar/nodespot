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
		return false // Beacon is timeslot 2 only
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

// RadioDMRReplay is ModeInfo.Radio of Parrot on a DMR hat with the plain
// codec: the radio's DMR frames are recorded and played back as they came,
// with no vocoder (rf.Parrot). Any other codec is a transcoding test through
// the software AMBE vocoder (RadioDMRVocoder). On another hat it is that
// hat's name (hatName), with the same endings (parrotText).
const RadioDMRReplay = "DMR"

// hatName is the hat's mode as the user knows it.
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

// parrotCodec is the codec setting of the Parrot in c (plain by default).
func parrotCodec(c *Config) string { return echotest.CodecOf(c.Modes[mode.EchoTest]) }

// hatParrotCodec is the codec the Parrot with settings s uses on the hat: the
// setting, but plain on a D-Star hat, whose frames nothing here can decode.
func (e *Engine) hatParrotCodec(s mode.Settings) string {
	if e.airCodec() == network.CodecDStar {
		return echotest.CodecPlain
	}
	return echotest.CodecOf(s)
}

// parrotVocoder reports whether the Parrot of c, on a hat, runs the radio's
// frames through the software AMBE vocoder: any codec but plain, and on a P25
// hat (whose IMBE is coded without it) only ambe.
func (e *Engine) parrotVocoder(c *Config) bool {
	codec := e.hatParrotCodec(c.Modes[mode.EchoTest])
	if !e.parrotRadio(mode.EchoTest) || codec == echotest.CodecPlain {
		return false
	}
	return e.airCodec() != network.CodecIMBE || codec == echotest.CodecAMBE
}

// parrotText is ModeInfo.Radio of the Parrot on the hat.
func (e *Engine) parrotText(c *Config) string {
	switch {
	case e.parrotVocoder(c):
		return e.hatName() + ", via vocoder"
	case e.hatParrotCodec(c.Modes[mode.EchoTest]) != echotest.CodecPlain:
		return e.hatName() + ", transcoded"
	}
	return e.hatName()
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
// which a DMR radio can use (see rf.Reflector).
func IsReflectorMode(d string) bool { return d == mode.YSF || d == mode.NXDN }

// reflectorRadio reports whether a DMR radio on the hat reaches mode name
// through DMR calls repacked for its reflectors (rf.Reflector): the hat
// speaks DMR and the mode is YSF or NXDN. With a YSF or NXDN hat the mode
// carries the radio's own frames and nothing is repacked.
func (e *Engine) reflectorRadio(name string) bool {
	return e.o.RF != nil && e.dmrHat() && IsReflectorMode(name)
}

// RadioDMRRepacked is ModeInfo.Radio of YSF and NXDN on a DMR hat.
const RadioDMRRepacked = "DMR, repacked"

// ModeInfo.Radio of ASL, EchoLink, P25 and M17 on a DMR hat: the radio's
// AMBE frames are decoded to audio and the mode's audio is encoded back with
// the software AMBE vocoder (rf.Bridge). P25 and M17 code the audio a second
// time (IMBE, Codec2), so the call goes through two vocoders.
const (
	RadioDMRVocoder    = "DMR, via vocoder"
	RadioDMRTranscoded = "DMR, transcoded"
)

// IsBridgeMode reports whether a DMR radio can use mode name through the
// software AMBE vocoder (see rf.Bridge): ASL, EchoLink, P25 and M17.
func IsBridgeMode(d string) bool {
	return d == mode.AllStar || d == mode.EchoLink || d == mode.P25 || d == mode.M17
}

// IsTranscodedMode reports whether a bridged mode codes the audio again
// (P25 IMBE, M17 Codec2), so a DMR radio's call passes two vocoders.
func IsTranscodedMode(d string) bool { return d == mode.P25 || d == mode.M17 }

// bridgedRadio reports whether a DMR radio on the hat reaches mode name as
// audio through the software AMBE vocoder (rf.Bridge).
func (e *Engine) bridgedRadio(name string) bool {
	return e.o.RF != nil && e.dmrHat() && IsBridgeMode(name)
}

// radioText is ModeInfo.Radio of mode name, and the warning that goes with
// it, for the radio on the hat.
func (e *Engine) radioText(name string, c *Config) (text, warning string) {
	switch {
	case e.parrotRadio(name):
		return e.parrotText(c), ""
	case e.reflectorRadio(name):
		return RadioDMRRepacked, ""
	case e.bridgedRadio(name) && IsTranscodedMode(name):
		return RadioDMRTranscoded, TranscodeWarning(name)
	case e.bridgedRadio(name):
		return RadioDMRVocoder, ""
	}
	return "", ""
}

// TranscodeWarning is the quality warning for a DMR radio on P25 or M17.
func TranscodeWarning(name string) string {
	switch name {
	case mode.P25:
		return "A DMR radio reaches P25 through two vocoders, which loses audio quality. Use a P25 radio for the best audio."
	case mode.M17:
		return "A DMR radio reaches M17 through two vocoders, which loses audio quality. Use an M17 radio for the best audio."
	}
	return ""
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
// slot) and on the one slot of a simplex hat. YSF and NXDN on a DMR hat get
// them through rf.Reflector, on the same one slot (slot 2 of a duplex hat).
// ASL, EchoLink, P25 and M17 on a DMR hat get them through rf.Bridge (the
// software AMBE vocoder), on that same slot. The Parrot on a DMR hat gets
// them through rf.Parrot, which replays the frames with no vocoder, on the
// slot each call came in on. Any other mode cannot take them: RF calls are
// dropped, and the note says why.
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
	pick := "select a mode that carries the same voice frames"
	if e.dmrHat() {
		pick = "select BrandMeister, TGIF or another DMR network"
	}
	hint := " " + strings.ToUpper(pick[:1]) + pick[1:] + "."
	bridge := in != nil && e.bridgedRadio(in.name)
	parrot := in != nil && e.parrotRadio(in.name)
	e.bridged.Store(bridge || parrot) // their audio goes to the DMR radio, not the analog one
	if in != nil && !bridge && !parrot {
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
	key := ""
	if have {
		key = fmt.Sprintf("%p|%t|%t|%t|%t|%d|%t", in, both, refl, bridge, parrot, slot, anySlot)
		if parrot {
			key += "|" + e.hatParrotCodec(in.settings) // a codec change builds a new Parrot
		}
		if refl || bridge {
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
		linkErr := error(nil)
		for _, n := range slots {
			if v, ok := views[n]; ok && v != nil {
				if err := e.o.RF.Link(n, v); err != nil && linkErr == nil {
					linkErr = err
				}
			}
		}
		e.rfKey = key
		if linkErr != nil {
			e.rfKey = ""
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

// radioSlot is the Timeslot of mode in for a DMR radio on the hat: the mode's
// "slot" setting, 1 or 2, default 2 (the hotspot convention). BrandMeister has
// no such setting and uses 2; no mode at all too.
func (e *Engine) radioSlot(in *instance) int {
	if in == nil {
		return mode.DefaultRadioSlot
	}
	if in.name == mode.Beacon {
		return mode.DefaultRadioSlot // Beacon is timeslot 2 only, whatever an old setting says
	}
	if s := in.slot.Load(); s != 0 {
		return int(s) // Split: the slot the mode is selected on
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

// reflector wraps YSF or NXDN mode in, which carries the radio's frames as
// fm, for a DMR radio on slot (see rf.Reflector).
func (e *Engine) reflector(in *instance, fm mode.FrameMode, slot int) mode.FrameMode {
	c := rf.ReflectorConfig{Mode: fm, Slot: slot, Link: e.linker(in), Unlink: e.unlinker(in),
		IDOf: e.o.CallerID, UnlinkTG: e.unlinkTG(), TalkTG: e.talkTG(), Logger: e.log}
	e.mu.Lock()
	c.StationID = e.cfg.Station.DMRID
	c.ZeroFallback = e.cfg.Station.FallbackID == FallbackIDZero
	e.mu.Unlock()
	if look := e.o.Callers; look != nil {
		c.CallOf = func(id uint32) string {
			if p, ok := look(id, ""); ok {
				return p.Callsign
			}
			return ""
		}
	}
	return rf.NewReflector(c)
}

// bridge wraps audio mode in for a DMR radio on slot (see rf.Bridge).
func (e *Engine) bridge(in *instance, slot int) mode.FrameMode {
	e.mu.Lock()
	lv := e.bridgeLevelsLocked(e.levelPathOf(in.name), e.levelCodecOf(in.name))
	e.mu.Unlock()
	c := rf.BridgeConfig{Levels: lv, Mode: in.m, AMBE: e.vocoderFor(slot), Slot: slot,
		Target: e.dialTarget(in), Link: e.targetLinker(in), Unlink: e.unlinker(in),
		IDOf: e.o.CallerID, OnTalk: e.rfOnlyEvent, UnlinkTG: e.unlinkTG(), TalkTG: e.talkTG(), Logger: e.log}
	c.Tap = e.bridgeTap(slot)
	e.mu.Lock()
	c.StationID = e.cfg.Station.DMRID
	c.ZeroFallback = e.cfg.Station.FallbackID == FallbackIDZero
	e.mu.Unlock()
	if look := e.o.Callers; look != nil {
		c.CallOf = func(id uint32) string {
			if p, ok := look(id, ""); ok {
				return p.Callsign
			}
			return ""
		}
	}
	b := rf.NewBridge(c)
	if in.slot.Load() == 1 {
		e.bridgeRF1.Store(b) // Split: the bridge on TS1
	} else {
		e.bridgeRF.Store(b)
	}
	return b
}

// parrot wraps the Parrot mode in, for the hat's radio (see rf.Parrot). Its
// length cap, playback delay and codec are the mode's own.
func (e *Engine) parrot(in *instance) mode.FrameMode {
	delay, err := in.settings.Int(echotest.KeyDelay, int(echotest.DefaultDelay/time.Millisecond))
	if err != nil || delay < 0 {
		delay = int(echotest.DefaultDelay / time.Millisecond)
	}
	e.mu.Lock()
	st := e.cfg.Station
	e.mu.Unlock()
	pc := rf.ParrotConfig{Mode: in.m, MaxFrames: echotest.MaxFrames, Codec: e.hatParrotCodec(in.settings), Air: e.airCodec(),
		Delay: time.Duration(delay) * time.Millisecond, StationID: st.DMRID, Callsign: echotest.Callsign, Logger: e.log}
	switch e.o.ModemConfig.HatMode {
	case HatDStar, HatYSF: // no IDs on the air: the node's callsign
		pc.StationID, pc.Src, pc.FollowTG = 0, st.Callsign, true
	case HatNXDN: // 16-bit IDs: never the DMR ID
		pc.StationID, pc.WebTG, pc.FollowTG = st.NXDNID, rf.ParrotTG, true
	case HatP25:
		pc.WebTG, pc.FollowTG = rf.ParrotTG, true
	}
	// A transcoding test codes the radio's frames with the vocoder (plain
	// replays them as they came); the browser's push-to-talk always needs it
	// (but on P25).
	pc.AMBE = e.vocoderFor(e.radioSlot(in))
	p := rf.NewParrot(pc)
	in.parrotRF.Store(p)
	return p
}

// dialTarget maps a number dialed on the radio to a target of mode in: the
// mode's own list first, then (P25, M17) the downloaded host lists, else the
// bare target, which the mode resolves itself.
func (e *Engine) dialTarget(in *instance) func(uint32) (mode.Target, error) {
	return func(n uint32) (mode.Target, error) {
		var t mode.Target
		var err error
		if in.name == mode.M17 {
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

// unlinker unlinks mode in, as a private call to the unlink talkgroup from the radio does.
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
// an MMDVM hat (an analog radio's audio carries its own, see Step). Called
// when e.params changes.
func (e *Engine) syncListenEmph() {
	e.mu.Lock()
	on := e.o.RF != nil && e.params.listenEmph
	e.mu.Unlock()
	e.listen.SetEmphasis(on)
}
