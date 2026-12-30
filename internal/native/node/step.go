package node

import (
	"context"
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/dtmf"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// stepParams are the station settings the 20 ms step uses, derived from
// the config whenever it changes.
type stepParams struct {
	hang      time.Duration
	txTimeout time.Duration
	// rxAGC and txAGC are the AGC settings with no mode active; the step
	// takes them from agcFor with the active mode's path.
	rxAGC    audio.AGCParams // radio to network
	txAGC    audio.AGCParams // network to radio
	advanced Advanced
	modeAGC  bool
	radioAGC bool
	id       idParams
	callsign string
	cw       audio.CWOptions
	voice    string

	rxGainDb, txGainDb float64
	flatAudio          bool // software pre- and de-emphasis
	listenEmph         bool // brighter Listen (applied only on an MMDVM hat or with no radio, see syncListenEmph)
	plFilter           bool
	wideAudio          bool // a USB sound device with no radio, at 48 kHz (wide.go)
	rxOnDelay          time.Duration
	txOnDelay          time.Duration // key-up delay before network audio
	hangTail           time.Duration // extra time added to hang
}

// paramsFor derives the step settings; in is the radio interface in use, whose
// module decides the PL filter and the software emphasis (an SA818 only their
// defaults, a K4H818 both, see K4H818Config.softwareAudio).
func paramsFor(c *Config, in radio.Interface) stepParams {
	st := c.Station
	p := stepParams{
		hang:      st.Advanced.Hang(),
		txTimeout: st.Advanced.TxTimeout(),
		callsign:  st.Callsign,
		cw:        st.ID.CW(),
		voice:     st.ID.VoiceFile,

		rxGainDb: st.Advanced.RxGainDB, txGainDb: st.Advanced.TxGainDB,
		flatAudio:  st.Advanced.Flat(in.SA818, st.Radio.Filters().Emphasis),
		listenEmph: st.Advanced.ListenEmph(),
		plFilter:   st.Advanced.PL(in.SA818),
		wideAudio:  st.Advanced.WideAudio && in.Preset == radio.PresetURI && !in.SA818,
		rxOnDelay:  st.Advanced.RxOnDelay(), hangTail: st.Advanced.TxOffDelay(),
		txOnDelay: st.Advanced.TxOnDelay(),
		id: idParams{
			on:       st.ID.IDOn() && st.Callsign != "",
			interval: st.ID.Interval(),
			tail:     st.ID.TailWindow(),
			endQuiet: st.ID.EndQuiet(),
		},
	}
	if in.K4H818 {
		p.flatAudio, p.plFilter = st.Radio.K4H818.softwareAudio()
	}
	if p.wideAudio {
		p.flatAudio, p.plFilter = false, false // both are for a radio
	}
	p.advanced = st.Advanced
	p.rxAGC, p.txAGC, p.modeAGC, p.radioAGC = st.Advanced.AGC(PathFor("", ""))
	return p
}

// agcFor is the AGC settings of both directions on path.
func (p stepParams) agcFor(path LevelPath, codec string) (rx, tx audio.AGCParams) {
	rx, tx, _, _ = p.advanced.AGCFor(path, codec)
	return rx, tx
}

// simplex is the radio-side state the step keeps. Guarded by Engine.mu.
type simplex struct {
	ptt       bool
	pttAt     time.Time // when PTT last keyed
	hangUntil time.Time
	// pttStuck: unkeying failed, so the transmitter may still be keyed
	// although ptt is false. Every step tries to unkey again.
	pttStuck bool

	cos      bool      // last carrier state seen
	led      bool      // the carrier LED state last written
	rfStart  time.Time // a local transmission into the receiver began
	rfSentTo mode.Mode // the mode that received its audio
	rfLocked bool      // timed out: ignore the carrier until it drops
	// rfSound: the transmission has had its first frame with sound; until
	// then nothing is sent to the mode (see stepRF).
	rfSound bool
	// rfHold is a FIFO of the last rfHeld conditioned frames not yet sent,
	// so the frames of a '*' still in it can be dropped when it is
	// recognized.
	rfHold    [dtmf.MinFrames]audio.Frame
	rfHeld    int
	rfCmdTail bool // a command ended with '#': mute what is left of its tone
	// rfOn: a local transmission is being received and forwarded to the
	// active mode (for the status).
	rfOn bool
	// rfTalkMode is the mode a local transmission was shown as a talker on
	// (empty: none shown).
	rfTalkMode string

	// over is the local transmission in progress, and notLinked is set while
	// it goes nowhere (see notlinked.go).
	over      rfOver
	notLinked bool
	nlSaid    notLinkedLimit

	netStart time.Time // the network started keying the transmitter
	txLocked bool      // timed out: ignore the network until it stops

	// Playout prebuffer: at the start of each talk spurt the network's
	// audio waits until prebufFrames are queued (or prebufWait passes)
	// so that network jitter does not cause gaps on the air.
	netPlaying bool
	prebufAt   time.Time // when the spurt's first frame was seen waiting
	// fill is what goes out in a digital call while its next frame is late.
	fill audio.Concealer

	// netDropped counts frames of the active mode's audio the node threw
	// away rather than played: the receiver had priority (a local station
	// transmitting) or the transmit timeout had locked the network out.
	// It restarts when the active mode changes.
	netDropped uint64

	id    audio.Source // ID playing
	idPre bool         // it is a voice file sent with the software pre-emphasis
	idT   idTimer

	// ann is the spoken mode name (see announce.go): it waits until the
	// channel is free (annGo false) or gives up at annLimit, then plays.
	ann      *clipSource
	annGo    bool
	annLimit time.Time
	annMode  string

	// tone is the transmit test tone (TestTone), nil when none; it starts
	// once the transmitter has been keyed for the key-up delay and is
	// dropped at toneLimit whatever happens.
	tone      audio.Source
	toneLimit time.Time

	modeAGC, radioAGC *audio.AGC
	// lout is the outgoing audio (network, tones, the ID), for Listen: one
	// frame per tick goes out (listenFlush). The radio's own received audio
	// is never played in Listen.
	lout  audio.Frame
	lhave bool
	// lpre says lout carries network audio or recorded speech after the
	// software pre-emphasis (flatAudio), so Listen must not emphasise it again.
	lpre bool
	// rxAcc sums up the local transmission in progress; lastRx is the
	// summary of the last one long enough to judge, kept until the next.
	rxAcc  *audio.RxAccum
	lastRx *audio.RxSummary
	// auto is the receive auto-set in progress (see autoset.go).
	auto *autoRun
	// tune is the guided audio test (see audiotune.go); tp is what it plays
	// on the radio (nil: nothing) and tpLimit when that is dropped
	// whatever happens.
	tune    *tuneSession
	tp      audio.Source
	tpLimit time.Time
	// Station audio conditioning: PL high-pass and de-emphasis on the way
	// from the radio, pre-emphasis on the way to it.
	rxPL     *audio.HighPass
	rxDeemph *audio.Emphasis
	txPre    *audio.Emphasis
	// txEss holds down hissy sounds before the pre-emphasis lifts them, of a
	// mode with RecvHeadroomDb only (D-Star, see tapSound).
	txEss *audio.DeEsser

	// wide is the 48 kHz side of the audio above (wide.go); lwide is lout's
	// when the network's audio came at 48 kHz.
	wide  wideAudio
	lwide *audio.Wide

	// dtmf is the DTMF command being entered (see dtmfcmd.go).
	dtmf dtmfState

	cosSince time.Time // the carrier has been present since (zero: absent)

	// rx is the receive level over the last 100 ms, taken from every frame
	// the sound chip delivers (before the AGC); rxAt is when the last one
	// arrived.
	rx   audio.Rolling
	rxAt time.Time
}

// Playout prebuffer at the start of a talk spurt: 2 frames, or what has
// arrived after 60 ms. The step itself paces playout at 20 ms. Speech decoded
// by an AMBE server on another computer waits for 6 frames, 160 ms at most:
// the network adds its own delays, over Wi-Fi up to about 100 ms.
const (
	prebufFrames = 2
	prebufWait   = 60 * time.Millisecond

	prebufRemote     = 6
	prebufRemoteWait = 160 * time.Millisecond
)

// maxCatchUp bounds how many captured frames one step forwards when the
// sound card clock runs ahead of the step clock.
const maxCatchUp = 3

// Run steps the engine on clock until ctx ends. It drops PTT before it
// returns.
func (e *Engine) Run(ctx context.Context, clock audio.Clock) {
	e.running.Store(true) // the PTT carries the network: "Now calling" follows it
	defer e.running.Store(false)
	defer e.dropPTT()
	defer e.webStop() // a browser transmission ends with the engine
	for {
		select {
		case <-ctx.Done():
			return
		case t := <-clock.C():
			e.Step(t)
			e.stepHat(t)
		}
	}
}

// stepLED lights the board's carrier LED (the SHARI's yellow one) while the
// receiver has a carrier, as the vendor's rpt.conf does with RPT_RXKEYED. It
// writes only on a change, and a failed write is logged and not repeated until the next change.
func (e *Engine) stepLED(carrier bool, now time.Time) {
	if e.info.Interface.COSLED == 0 || carrier == e.sx.led {
		return
	}
	l, ok := e.o.Radio.(radio.COSLEDer)
	if !ok {
		return
	}
	e.sx.led = carrier // a failed write is logged once, not retried every frame
	if err := l.SetCOSLED(carrier); err != nil {
		e.logf(now, "radio carrier LED: %v", err)
	}
}

// Step runs one 20 ms frame of the simplex logic at now. It never blocks.
func (e *Engine) Step(now time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	defer e.listenFlush()
	s := &e.sx
	p := e.stepParamsLocked()
	m := e.analogModeLocked()
	e.setNetWide(m)
	wr := e.wideRadioLocked(p)
	if s.pttStuck && !s.ptt {
		e.retryUnkey(now)
	}

	e.autosetTick(now)
	e.tuneTick(now, m)
	// Radio side: a local station transmitting into our receiver. While
	// we transmit the receiver hears nothing of use (simplex).
	carrier := e.o.Radio.Carrier()
	if carrier != s.cos {
		s.cos = carrier
		e.publishOn(EventCOS, carrier, now)
	}
	e.stepLED(carrier, now)
	// The carrier counts as a received signal after it has been present for
	// the receive-on delay. While we transmit it is not trusted, and the
	// delay starts again from the moment we unkey.
	switch {
	case !carrier:
		s.cosSince = time.Time{}
	case s.ptt, s.cosSince.IsZero():
		s.cosSince = now
	}
	rfActive := carrier && !s.ptt && now.Sub(s.cosSince) >= p.rxOnDelay
	if !carrier {
		s.rfLocked = false
	}
	// While the guided test waits for a take or plays on the radio, what the
	// radio hears is measured, not sent on.
	// Nor does it reach a mode it only plays (D-Star).
	mRF := m
	if e.tuneBlocksRF() || m != nil && playOnly(m) {
		mRF = nil
	}
	e.stepRF(now, mRF, rfActive, wr)
	on := rfActive && !s.rfLocked && mRF != nil
	nowhere := on && e.goesNowhere(mRF)
	if nowhere {
		e.setNotLinked(true, now) // before EventRx, so nobody sees "sending" first
	}
	if on != s.rfOn {
		s.rfOn = on
		e.publishOn(EventRx, on, now)
		e.localTalker(on, now)
	}
	if !nowhere {
		e.setNotLinked(false, now)
	}

	// Network side: the active mode's audio for the radio.
	var nf audio.Frame
	var nw *audio.Wide // nf at 48 kHz, when it came so
	haveNet, netTalking := false, false
	late := false // no frame in a call that goes on: the next one is late
	if m != nil {
		if rfActive {
			s.netDropped += uint64(netDrain(m)) // the receiver has priority
			s.netPlaying, s.prebufAt = false, time.Time{}
		} else {
			e.prebuffer(now, m)
			// After the network keys the transmitter its audio waits for
			// the key-up delay, so the first word goes out on the air.
			keyedUp := p.txOnDelay <= 0 || (s.ptt && now.Sub(s.pttAt) >= p.txOnDelay)
			if s.netPlaying && (keyedUp || s.txLocked) {
				if nf, nw, haveNet = e.netNext(m); !haveNet {
					ambe, builtIn := e.codedSpeechLocked()
					late = (ambe || builtIn) && m.Talking() && !s.txLocked
				}
			}
		}
		netTalking = haveNet || m.Talking() || netQueued(m) > 0
	}
	if !netTalking {
		s.netStart, s.txLocked = time.Time{}, false
		s.netPlaying, s.prebufAt = false, time.Time{}
		s.fill.Reset()
		s.modeAGC.Reset()
		s.txPre.Reset()
		s.txEss.Reset()
		s.wide.netEnd()
	}
	wantNet := netTalking && !rfActive && !s.txLocked
	if wantNet {
		if s.netStart.IsZero() {
			s.netStart = now
		}
		if now.Sub(s.netStart) >= p.txTimeout {
			s.txLocked, wantNet = true, false
			e.logf(now, "transmit timeout: the network has keyed the radio for %s", p.txTimeout)
		}
	}
	if haveNet && !wantNet {
		s.netDropped++ // locked out by the transmit timeout
	}
	// The browser's push-to-talk: to the network only, never on the air.
	webOn := e.stepWeb(now, rfActive, p)

	// Mix what goes on the air: out is what the node adds (a tone, a
	// message, the ID), net the network's audio, netAir the same for the radio.
	var out, net, netAir audio.Frame
	netPre := false // out carries the software pre-emphasis
	if wantNet && haveNet {
		net = nf
		// The AGC makes up for the mode's headroom, so that a loud call does
		// not clip before it; without the AGC the gain does.
		gain, room := p.txGainDb, recvHeadroom(m)
		agc := p.txAGC
		agc.HeadroomDb = room
		if !p.modeAGC {
			gain += room
		}
		audio.ApplyGain(&net, gain)
		if p.flatAudio {
			if room > 0 {
				s.txEss.Process(&net)
			}
			s.txPre.Process(&net)
			netPre = true
		}
		if p.modeAGC {
			s.modeAGC.Process(&net, agc)
		}
		netAir = net
		s.fill.Good(&netAir)
		if nw != nil {
			// The same at 48 kHz, without the pre-emphasis: that is for a radio,
			// which never gets this.
			audio.ApplyGainWide(nw, gain)
			if p.modeAGC {
				s.wide.netAGC.ProcessWide(nw, agc)
			}
		}
	} else if wantNet && late {
		// Without this the radio sends a click, 20 ms of silence and another
		// click. Only the radio gets the made-up sound: it cannot wait. The
		// browser's Listen has a buffer, and the late frame still comes in time.
		s.fill.Missing(&netAir)
	}
	// The test tone: it gives way to a local station or the network.
	toneOn := false
	if s.tone != nil {
		switch {
		case rfActive || netTalking:
			e.endTone(now, "the test tone stopped: the radio or the network became busy")
		case now.After(s.toneLimit):
			e.endTone(now, "")
		case s.ptt && now.Sub(s.pttAt) >= p.txOnDelay:
			var f audio.Frame
			if s.tone.Next(&f) {
				mix(&out, &f)
				toneOn = true
			} else {
				e.endTone(now, "")
			}
		default:
			toneOn = true // keying up
		}
	}
	// The guided test's playback: it gives way to a local station, and a call
	// from the network ends the test.
	tpOn := false
	if s.tp != nil {
		switch {
		case rfActive:
			e.tunePlayEnd(now, "the guided test's playback stopped: the radio started receiving")
		case netTalking:
			e.tuneAbortLocked("A call came in from the network during the test, so it was stopped. Your settings were not changed.")
		case now.After(s.tpLimit):
			e.tunePlayEnd(now, "")
		case s.ptt && now.Sub(s.pttAt) >= p.txOnDelay:
			var f audio.Frame
			if s.tp.Next(&f) {
				mix(&out, &f)
				tpOn = true
			} else {
				e.tunePlayEnd(now, "")
			}
		default:
			tpOn = true // keying up
		}
	}
	// The spoken mode name waits for a quiet channel and never cuts into a call.
	annOn := false
	if s.ann != nil {
		busy := rfActive || netTalking || toneOn || tpOn || s.id != nil || webOn
		switch {
		case !s.annGo && busy && now.After(s.annLimit):
			e.log.Info("announce: skipped: the channel is busy", "mode", s.annMode)
			s.ann = nil
		case !s.annGo && busy:
			// wait for the channel
		case rfActive || netTalking:
			e.log.Info("announce: stopped: the radio or the network became busy", "mode", s.annMode)
			s.ann = nil
		case s.ptt && now.Sub(s.pttAt) >= p.txOnDelay:
			s.annGo = true
			var f audio.Frame
			if s.ann.Next(&f) {
				mix(&out, &f)
				annOn = true
				netPre = netPre || s.ann.emphasised()
			} else {
				s.ann = nil
			}
		default:
			s.annGo = true
			annOn = true // keying up
		}
	}
	if wantNet || toneOn || annOn || tpOn {
		s.idT.transmitted(now, p.id)
	}

	// The station ID: RF only.
	if s.id == nil {
		inTail := s.ptt && !wantNet && !toneOn && !annOn && !tpOn
		if why := s.idT.due(now, p.id, s.ptt, inTail, rfActive); why != idNone {
			if src := e.idSource(now, p); src != nil {
				clip, voice := src.(*clipSource)
				s.idPre = voice && clip.emphasised()
				if !s.ptt {
					src = &silenceThen{n: leadIn, s: src}
				}
				s.id = src
				s.idT.sent(now, why)
				e.hub.publish(Event{Kind: EventID, At: now, Text: string(why)})
			}
		}
	}
	idPlaying := false
	if s.id != nil {
		var f audio.Frame
		if s.id.Next(&f) {
			mix(&out, &f)
			idPlaying = true
			netPre = netPre || s.idPre
		} else {
			s.id = nil
		}
	}

	// PTT.
	content := wantNet || idPlaying || toneOn || annOn || tpOn
	if content {
		s.hangUntil = now.Add(p.hang + p.hangTail)
	}
	// Only audio the node really sends is published: a network call that
	// reaches the radio as coded frames (a hat) has a talker but no audio here,
	// and its silence would interleave with the hat meter's decoded frames
	// (listenpace.go), which share tag 0 on the one tile.
	if (wantNet && haveNet || idPlaying || toneOn || annOn || tpOn) && e.listen.Active() {
		s.lpre = netPre
		s.lout, s.lhave = out, true
		mix(&s.lout, &net) // published at the end of the tick (listenFlush)
		if wantNet && nw != nil {
			lw := *nw
			addWide(&lw, &out, s.wide.listenUp)
			s.lwide = &lw
		}
	}
	want := !rfActive && (content || (s.ptt && now.Before(s.hangUntil)))
	if e.radioSetup.Load() {
		// A K4H818 session is running: the module is in setup mode and
		// must not be keyed (docs/K4H818.md).
		want = false
	}
	if want != s.ptt {
		e.setPTT(want, now)
	}
	if s.ptt {
		if !wantNet {
			nw = nil
		}
		e.playAir(wr, &out, &netAir, nw)
	}
}

// analogModeLocked is the active mode whose audio is the analog radio's, nil
// when there is none: a bridged mode's audio goes to the DMR radio, and
// D-Star's to an analog radio only (offRadio), never to a hat. Called with mu.
func (e *Engine) analogModeLocked() mode.Mode {
	if e.active == nil || e.bridged.Load() || playOnly(e.active.m) && !e.analogRadio() {
		return nil
	}
	return e.active.m
}

// playOnly reports whether the radio only plays m (mode.PlayOnly).
func playOnly(m mode.Mode) bool {
	o, ok := m.(mode.PlayOnly)
	return ok && o.PlayOnly()
}

// recvHeadroom is how far under its level m's audio comes (mode.Headroomer).
func recvHeadroom(m mode.Mode) float64 {
	if h, ok := m.(mode.Headroomer); ok {
		return h.RecvHeadroomDb()
	}
	return 0
}

// codedSpeechLocked reports whether the active mode's calls are speech the
// AMBE vocoder decodes (ambe), or a codec built into the node does (builtIn).
// Called with mu.
func (e *Engine) codedSpeechLocked() (ambe, builtIn bool) {
	if e.active == nil {
		return false, false
	}
	switch mode.BaseOf(e.active.name) {
	case mode.BM, mode.DMR, mode.TGIF, mode.YSF, mode.NXDN, mode.DStar:
		return true, false
	case mode.P25, mode.M17:
		return false, true
	}
	return false, false
}

// prebuffer decides whether the network's audio may start playing.
func (e *Engine) prebuffer(now time.Time, m mode.Mode) {
	s := &e.sx
	if s.netPlaying {
		return
	}
	q := netQueued(m)
	if q == 0 {
		return
	}
	if s.prebufAt.IsZero() {
		s.prebufAt = now
	}
	frames, wait := prebufFrames, prebufWait
	if ambe, _ := e.codedSpeechLocked(); ambe && e.params.advanced.Vocoder == VocoderServer {
		frames, wait = prebufRemote, prebufRemoteWait
	}
	if q >= frames || now.Sub(s.prebufAt) >= wait || !m.Talking() {
		s.netPlaying = true
	}
}

// stepRF forwards the receiver's audio to the active mode while a local
// station transmits, and ends the transmission when it unkeys. wr is the radio
// when it runs at 48 kHz.
func (e *Engine) stepRF(now time.Time, m mode.Mode, rfActive bool, wr radio.WideRadio) {
	s := &e.sx
	p := e.stepParamsLocked()
	capt := e.o.Radio.Capture()
	var captWide <-chan radio.WideFrame
	if wr != nil {
		captWide = wr.CaptureWide()
	}
	if !rfActive || s.rfLocked {
		e.drainRX(capt, captWide, now)
		if !rfActive && !s.rfStart.IsZero() {
			e.overEnd(now, m) // before endRF, which ends the measurements
			e.endRF(now, m)
		}
		return
	}
	if s.rfStart.IsZero() {
		s.rfStart = now
		s.over = rfOver{start: now}
		s.radioAGC.Reset()
		s.rxAcc.Reset()
		s.rxPL.Reset()
		s.rxDeemph.Reset()
		s.wide.rfStart()
		s.rfSound, s.rfHeld, s.rfCmdTail = false, 0, false
		if s.dtmf.det != nil {
			s.dtmf.det.Reset()
		}
	}
	if now.Sub(s.rfStart) >= p.txTimeout {
		s.rfLocked = true
		e.logf(now, "receive timeout: the local station has transmitted for %s", p.txTimeout)
		e.endRF(now, m)
		s.rfStart = now // keep the carrier marked busy until it drops
		e.drainRX(capt, captWide, now)
		return
	}
	if s.rfSentTo != nil && s.rfSentTo != m {
		s.rfSentTo.EndTx()
		s.rfSentTo = nil
		s.rfHeld = 0 // what was held was for the other mode
	}
	if s.rfHeld > 0 && m == nil {
		s.rfHeld = 0 // no mode to send what is held to
	}
	for i := 0; i < maxCatchUp; i++ {
		var f audio.Frame
		var w *audio.Wide // f at 48 kHz
		select {
		case f = <-capt:
		case wf := <-captWide:
			f, w = wf.Frame, &wf.Wide
		default:
			return
		}
		s.rx.Add(&f)
		s.rxAt = now
		e.autosetFrame(&f)
		rawClip := 0
		if s.tune != nil {
			rawClip = clipCount(&f)
		}
		// Keypad tones are read from the audio as it comes in, before the
		// filters; a command in progress is not sent on.
		muted := e.dtmfFrame(&f)
		// The audio is conditioned the same way with no mode to send it
		// to, so the tuning page can measure it.
		if p.plFilter {
			s.rxPL.Process(&f)
		}
		if p.flatAudio {
			s.rxDeemph.Process(&f)
		}
		e.tuneFrame(&f, rawClip)
		audio.ApplyGain(&f, p.rxGainDb)
		pre := f
		if p.radioAGC {
			s.radioAGC.Process(&f, p.rxAGC)
		}
		if w != nil {
			audio.ApplyGainWide(w, p.rxGainDb)
			if p.radioAGC {
				s.wide.rfAGC.ProcessWide(w, p.rxAGC)
			}
		}
		s.rxAcc.Add(&pre, &f, s.radioAGC.GainDb(), p.rxAGC.MaxGainDb, p.radioAGC)
		if m == nil {
			s.dtmf.done = false
			continue
		}
		if muted || s.rfCmdTail {
			// A command in progress, or the rest of the tone that ended
			// one: nothing goes out, and what is held (the first frames of
			// the '*') is dropped.
			s.rfHeld, s.over.cmd = 0, true
			if !muted && !soundFrame(&pre) {
				s.rfCmdTail = false
			}
			if s.dtmf.done {
				s.dtmf.done, s.rfCmdTail = false, true
				s.rfSound = false // what follows the command starts afresh
			}
			continue
		}
		if !s.rfSound {
			if !soundFrame(&pre) {
				continue // leading silence is not sent
			}
			s.rfSound, s.over.sound = true, true
		}
		// Hold each frame for dtmf.MinFrames frames before it is sent.
		if s.rfHeld == len(s.rfHold) {
			sendRF(m, s.rfHold[0], s.wide.rfHold[0])
			s.rfSentTo = m
			copy(s.rfHold[:], s.rfHold[1:])
			copy(s.wide.rfHold[:], s.wide.rfHold[1:])
			s.rfHeld--
		}
		s.rfHold[s.rfHeld], s.wide.rfHold[s.rfHeld] = f, w
		s.rfHeld++
	}
}

// soundFloorDb is the level of the conditioned audio (RMS of a frame, dBFS)
// at or above which a frame has sound: the same -50 dBFS that counts a frame
// as voiced in the level reports. A quiet receiver's noise floor is well
// below it; if the noise is above it the leading silence is simply sent.
const soundFloorDb = audio.VoicedFloorDb

// soundFrame reports whether the frame is louder than soundFloorDb.
func soundFrame(f *audio.Frame) bool {
	var r audio.Rolling
	r.Add(f)
	_, rms := r.Levels()
	return rms >= soundFloorDb
}

// drainRX drops the receiver's queued audio after measuring it.
func (e *Engine) drainRX(c <-chan audio.Frame, cw <-chan radio.WideFrame, now time.Time) {
	for {
		select {
		case f := <-c:
			e.sx.rx.Add(&f)
			e.sx.rxAt = now
		case f := <-cw:
			e.sx.rx.Add(&f.Frame)
			e.sx.rxAt = now
		default:
			return
		}
	}
}

// endRF finishes a local transmission: the mode that got its audio hears
// the end. The radio is not keyed for it.
func (e *Engine) endRF(now time.Time, m mode.Mode) {
	s := &e.sx
	// What is held goes out before the end, unless a command is in progress.
	if s.rfHeld > 0 && !s.dtmf.on && !s.rfCmdTail && m != nil {
		for i := 0; i < s.rfHeld; i++ {
			sendRF(m, s.rfHold[i], s.wide.rfHold[i])
		}
		s.rfSentTo = m
	}
	s.rfHeld = 0
	e.dtmfEnd()
	e.autosetRFEnd()
	e.tuneRFEnd()
	if sum, ok := s.rxAcc.Summary(now); ok {
		s.lastRx = &sum
	}
	s.rxAcc.Reset()
	sent := s.rfSentTo
	s.rfStart, s.rfSentTo = time.Time{}, nil
	if sent == nil {
		return
	}
	sent.EndTx()
}

// idSource builds the ID audio, or nil with a logged reason. A voice file goes
// out like network speech (clipSource); CW is a tone and goes out as it is.
func (e *Engine) idSource(now time.Time, p stepParams) audio.Source {
	if p.voice != "" {
		w, err := audio.LoadWAV(p.voice)
		if err == nil {
			return newClipSource(w, p)
		}
		e.logf(now, "ID voice file: %v; sending CW", err)
	}
	cw, err := audio.NewCW(p.callsign, p.cw)
	if err != nil {
		e.logf(now, "ID: %v", err)
		return nil
	}
	return cw
}

func (e *Engine) setPTT(on bool, now time.Time) {
	var err error
	if !on || !e.params.wideAudio { // no radio behind the device: its PTT line is never keyed
		err = e.o.Radio.SetPTT(on)
	}
	if err != nil {
		e.logf(now, "PTT: %v", err)
		if on {
			return
		}
		// The transmitter may still be keyed: keep trying.
		e.sx.pttStuck = true
	} else {
		e.sx.pttStuck = false
	}
	e.sx.ptt = on
	if on {
		e.sx.pttAt = now
	} else {
		e.sx.netStart = time.Time{}
	}
	e.publishOn(EventPTT, on, now)
	e.airPTTLocked(on, now)
}

// airPTTLocked tells the air view that the transmitter keyed or unkeyed. An
// unkeyed sound-chip radio carries no call, whatever mode is active: during a
// mode switch none is, and the old mode's call would stay on the air for good.
// Called with mu.
func (e *Engine) airPTTLocked(on bool, now time.Time) {
	gov := e.airGovOfLocked(e.active)
	if !on && e.analogRadio() {
		gov = airPTT
	}
	e.air.ptt(on, e.activeNameLocked(), gov, now)
}

// retryUnkey tries again to unkey a transmitter that failed to unkey.
// Called with mu.
func (e *Engine) retryUnkey(now time.Time) {
	if err := e.o.Radio.SetPTT(false); err != nil {
		return // logged when it first failed; Status shows it
	}
	e.sx.pttStuck = false
	e.logf(now, "PTT: unkeyed after an earlier failure")
}

// dropPTT unkeys the transmitter, whatever the state.
func (e *Engine) dropPTT() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.o.Radio.SetPTT(false); err != nil {
		e.sx.pttStuck = true
		e.log.Warn("PTT: unkey failed", "err", err)
	} else {
		e.sx.pttStuck = false
	}
	if e.sx.ptt {
		e.sx.ptt = false
		e.publishOn(EventPTT, false, e.now())
		e.airPTTLocked(false, e.now())
	}
	e.sx.id, e.sx.ann, e.sx.tp = nil, nil, nil
	if e.sx.tone != nil {
		e.endTone(e.now(), "")
	}
}

// localTalker shows a local transmission into the sound-chip radio's
// receiver as a talker of the active mode (Via mode.ViaLocal), so it appears
// in Now calling and Last heard as RF calls of the hat do. An analog radio
// sends no ID, so the station callsign stands for whoever keys it. Not for the
// MMDVM hat (it reports its own RF calls).
func (e *Engine) localTalker(on bool, now time.Time) {
	s := &e.sx
	if !on {
		name := s.rfTalkMode
		if name == "" {
			return
		}
		s.rfTalkMode = ""
		ev := mode.Event{Kind: mode.EventTalkEnd, Mode: name, At: now}
		e.heard.end(name, now)
		e.hub.publish(Event{Kind: EventMode, At: now, Mode: &ev})
		return
	}
	if e.active == nil || radio.Canonical(radio.Preset(e.cfg.Station.Radio.Preset)) == radio.PresetMMDVM {
		return
	}
	call := e.cfg.Station.Callsign
	if call == "" {
		call = "Local radio"
	}
	t := mode.Talker{Callsign: call, Via: mode.ViaLocal, Since: now}
	if tg := e.active.m.Status().Target; tg != nil {
		t.Target = tg.ID
	}
	s.rfTalkMode = e.active.name
	e.heard.start(e.active.name, t)
	ev := mode.Event{Kind: mode.EventTalkStart, Mode: e.active.name, At: now, Talker: &t}
	e.hub.publish(Event{Kind: EventMode, At: now, Mode: &ev})
}

func (e *Engine) publishOn(k EventKind, on bool, now time.Time) {
	v := on
	e.hub.publish(Event{Kind: k, At: now, On: &v})
}

func (e *Engine) logf(now time.Time, format string, args ...any) {
	ev := Event{Kind: EventLog, At: now, Text: e.scrub(sprintf(format, args...))}
	e.log.Warn(ev.Text)
	e.hub.publish(ev)
}

// drain empties c and returns how many frames it held.
func drain[T any](c <-chan T) int {
	n := 0
	for {
		select {
		case <-c:
			n++
		default:
			return n
		}
	}
}

// mix adds b into a with saturation.
func mix(a, b *audio.Frame) { mixSamples(a[:], b[:]) }

func mixSamples(a, b []int16) {
	for i := range a {
		v := int32(a[i]) + int32(b[i])
		if v > 32767 {
			v = 32767
		} else if v < -32768 {
			v = -32768
		}
		a[i] = int16(v)
	}
}

// listenFlush gives the listeners this tick's outgoing audio: what goes to the
// radio (network, tones, the ID). What the radio itself receives is not played.
// Called with mu, at the end of Step.
func (e *Engine) listenFlush() {
	s := &e.sx
	if s.lhave {
		f := s.lout
		// Already pre-emphasised by the transmit chain (lpre): not again.
		e.listen.PublishWide(0, &f, s.lwide, s.lpre)
	}
	s.lhave, s.lpre, s.lwide = false, false, nil
}
