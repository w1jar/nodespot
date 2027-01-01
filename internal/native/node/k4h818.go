package node

import (
	"errors"
	"fmt"
	"strings"

	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/native/radio/k4h818"
	"github.com/w1jar/nodespot/internal/native/radio/sa818"
)

// K4H818Config is the Kits 4 Hams K4H818 module of the K4H818 radio board
// presets. It is separate from the SA818 channel
// settings because the module has split receive and transmit frequencies
// and tones, STE, six filters and its own ranges (docs/K4H818.md).
type K4H818Config struct {
	// Port is the serial port: empty or "auto" keeps the preset's, "usb",
	// "uart" or a /dev path (the same choices as the SA818's).
	Port string `json:"port,omitempty"`
	// Reset is how the module is reset into setup mode: empty or "auto"
	// (DTR on a USB serial adapter, GPIO 19 on the Pi's UART), "dtr" or
	// "gpio19".
	Reset string `json:"reset,omitempty"`
	// RxMHz is the receive frequency; 0 leaves the module as it is.
	// TxMHz is the transmit frequency; 0 is the receive frequency.
	RxMHz float64 `json:"rxMHz,omitempty"`
	TxMHz float64 `json:"txMHz,omitempty"`
	// RxTone and TxTone are "" (none), a CTCSS tone such as "100.0", or a
	// DCS code such as "D023N" or "D023I".
	RxTone string `json:"rxTone,omitempty"`
	TxTone string `json:"txTone,omitempty"`
	// RxSTE and TxSTE add squelch tail elimination to the tone.
	RxSTE bool `json:"rxSte,omitempty"`
	TxSTE bool `json:"txSte,omitempty"`
	// Squelch is 0 to 15 (default 5).
	Squelch *int `json:"squelch,omitempty"`
	// Volume is the receive volume step, 0 to 39 (default 30), from the
	// vendor's table of the two gain registers.
	Volume *int `json:"volume,omitempty"`
	// TxGain is the transmit audio gain, 0 to 15 (default 11).
	TxGain *int `json:"txGain,omitempty"`
	// Filters are the six audio filters; unset flags are on.
	Filters *K4H818Filters `json:"filters,omitempty"`
}

// K4H818Filters are the K4H818's audio filters, true meaning on. A nil flag
// is on (the vendor default).
type K4H818Filters struct {
	Emphasis      *bool `json:"emphasis,omitempty"`
	VoiceHighPass *bool `json:"voiceHighPass,omitempty"`
	VoiceLowPass  *bool `json:"voiceLowPass,omitempty"`
	ToneLowPass   *bool `json:"toneLowPass,omitempty"`
	ToneHighPass  *bool `json:"toneHighPass,omitempty"`
	RSSILowPass   *bool `json:"rssiLowPass,omitempty"`
}

// port and reset are the overrides of k, nil-safe.
func (k *K4H818Config) port() string {
	if k == nil {
		return ""
	}
	return strings.TrimSpace(k.Port)
}

func (k *K4H818Config) reset() string {
	if k == nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(k.Reset))
}

// softwareAudio is the node's own emphasis and PL filter with a K4H818,
// whatever flatAudio and plFilter say: those may be left from the SHARI the
// board took the place of. The emphasis is on only when the module's own is
// off, so the audio gets it exactly once. The PL filter is always on: some of
// the tone gets past the module's own filter (docs/K4H818.md, section 6).
func (k *K4H818Config) softwareAudio() (flat, pl bool) {
	module := k == nil || k.Filters == nil || on(k.Filters.Emphasis, true)
	return !module, true
}

// Configured reports whether k has a frequency to program.
func (k *K4H818Config) Configured() bool { return k != nil && k.RxMHz != 0 }

// k4h818Settings is K4H818.Settings with the voice low-pass off when the node
// has one of its own (FMAudioHz).
func (r RadioConfig) k4h818Settings() (k4h818.Settings, error) {
	s, err := r.K4H818.Settings()
	if r.FMAudioHz != 0 {
		s.Filters.VoiceLowPass = false
	}
	return s, err
}

// Settings returns the module settings for k, checked against the vendor's
// ranges.
func (k *K4H818Config) Settings() (k4h818.Settings, error) {
	s := k4h818.DefaultSettings()
	if !k.Configured() {
		return s, errors.New("no receive frequency set")
	}
	tx := k.TxMHz
	if tx == 0 {
		tx = k.RxMHz
	}
	var errs []error
	var err error
	// Whole kHz only: 146.5125 is refused, not rounded.
	if s.RxKHz, err = k4h818.KHz(k.RxMHz); err != nil {
		errs = append(errs, fmt.Errorf("receive %w", err))
	}
	if s.TxKHz, err = k4h818.KHz(tx); err != nil {
		errs = append(errs, fmt.Errorf("transmit %w", err))
	}
	freqBad := len(errs) > 0
	s.RxTone, s.TxTone = strings.ToUpper(strings.TrimSpace(k.RxTone)), strings.ToUpper(strings.TrimSpace(k.TxTone))
	s.RxSTE, s.TxSTE = k.RxSTE, k.TxSTE
	if k.Squelch != nil {
		s.Squelch = *k.Squelch
	}
	if k.Volume != nil {
		v1, v2, ok := k4h818.VolumeLevel(*k.Volume)
		if !ok {
			errs = append(errs, fmt.Errorf("volume must be 0 to %d", k4h818.MaxVolume))
		}
		s.Volume1, s.Volume2 = v1, v2
	}
	if k.TxGain != nil {
		s.TxGain = *k.TxGain
	}
	if f := k.Filters; f != nil {
		s.Filters = k4h818.Filters{
			Emphasis: on(f.Emphasis, true), VoiceHighPass: on(f.VoiceHighPass, true), VoiceLowPass: on(f.VoiceLowPass, true),
			ToneLowPass: on(f.ToneLowPass, true), ToneHighPass: on(f.ToneHighPass, true), RSSILowPass: on(f.RSSILowPass, true),
		}
	}
	// Settings that did not convert are not checked again (the bands would
	// report a 0 kHz frequency).
	if !freqBad {
		if err := s.Validate(); err != nil {
			errs = append(errs, err)
		}
	}
	return s, errors.Join(errs...)
}

// validate checks k when it is set.
func (k *K4H818Config) validate() []error {
	if k == nil {
		return nil
	}
	var errs []error
	if err := sa818.CheckPortChoice(k.port()); err != nil {
		errs = append(errs, fmt.Errorf("K4H818: %w", err))
	}
	if err := k4h818.CheckResetMethod(k.reset()); err != nil {
		errs = append(errs, fmt.Errorf("K4H818: %w", err))
	}
	if k.Configured() {
		if _, err := k.Settings(); err != nil {
			errs = append(errs, fmt.Errorf("K4H818: %w", err))
		}
	} else if k.TxMHz != 0 {
		errs = append(errs, errors.New("K4H818: set the receive frequency too"))
	}
	return errs
}

// k4h818Changed reports whether the K4H818 settings to program differ.
func k4h818Changed(a, b RadioConfig) bool {
	if a.K4H818.port() != b.K4H818.port() || a.K4H818.reset() != b.K4H818.reset() {
		return true
	}
	sa, ea := a.k4h818Settings()
	sb, eb := b.k4h818Settings()
	if (ea == nil) != (eb == nil) {
		return true
	}
	return ea == nil && !sa.Equal(sb)
}

// hasK4H818 reports whether the radio in use has a K4H818 module to program.
func (e *Engine) hasK4H818() bool { return !e.o.RadioAbsent && e.info.Interface.K4H818 }

// k4h818Config is the radio config for a K4H818 session: the port and reset
// method come from the resolved interface (the preset's, or the ones r
// picks).
func (e *Engine) k4h818Config(r RadioConfig) radio.Config {
	rc := e.o.RadioConfig
	rc.K4H818Port, rc.K4H818Reset = e.info.Interface.K4H818Port, e.info.Interface.K4H818Reset
	if iface, err := r.InterfaceFor(e.info.AutoPreset()); err == nil && iface.K4H818 {
		rc.K4H818Port, rc.K4H818Reset = iface.K4H818Port, iface.K4H818Reset
	}
	return rc
}

// runK4H818 runs one K4H818 session: programming s, or only reading when s
// is nil. PTT is held off for the whole session (the module is in setup
// mode and must not transmit) and sessions never overlap.
func (e *Engine) runK4H818(r RadioConfig, s *k4h818.Settings) (k4h818.Result, error) {
	e.k4h818Mu.Lock()
	defer e.k4h818Mu.Unlock()
	e.radioSetup.Store(true)
	defer e.radioSetup.Store(false)
	e.dropPTT()
	return e.o.K4H818(e.k4h818Config(r), s)
}

// programK4H818 programs the K4H818 with r's settings.
func (e *Engine) programK4H818(r RadioConfig) error {
	s, err := r.k4h818Settings()
	if err != nil {
		return fmt.Errorf("K4H818: %w", err)
	}
	res, err := e.runK4H818(r, &s)
	if err != nil {
		return fmt.Errorf("programming the K4H818: %s", k4h818.Explain(err))
	}
	for _, w := range res.Warnings {
		e.log.Warn("K4H818", "warning", w)
	}
	if len(res.Mismatch) > 0 {
		e.log.Warn("the K4H818 read back different values", "differences", strings.Join(res.Mismatch, "; "))
	}
	e.log.Info("programmed the K4H818", "rxKHz", s.RxKHz, "txKHz", s.TxKHz, "firmware", res.Firmware)
	return nil
}

// ReadK4H818 reads the K4H818's firmware version and settings without
// changing them.
func (e *Engine) ReadK4H818() (k4h818.Result, error) {
	if e.o.RadioAbsent {
		return k4h818.Result{}, errors.New("no radio is connected")
	}
	if !e.info.Interface.K4H818 {
		return k4h818.Result{}, errors.New("this radio interface has no K4H818")
	}
	e.mu.Lock()
	r := e.cfg.Station.Radio
	e.mu.Unlock()
	res, err := e.runK4H818(r, nil)
	if err != nil {
		return res, fmt.Errorf("reading the K4H818: %s", k4h818.Explain(err))
	}
	return res, nil
}

// K4H818Detail is what the K4H818 card shows: what the module was last
// programmed with and the last session, from the state file (reading it
// sends nothing to the module).
type K4H818Detail struct {
	Programmed *k4h818.Programmed `json:"programmed,omitempty"`
	Last       *k4h818.Result     `json:"last,omitempty"`
	// Untested is true for a board nobody has tried (radio.Interface.K4H818Untested).
	Untested bool `json:"untested"`
}

// K4H818Detail returns the saved K4H818 state.
func (e *Engine) K4H818Detail() K4H818Detail {
	d := K4H818Detail{Untested: e.info.Interface.K4H818Untested()}
	if st, err := radio.SavedK4H818(e.o.RadioConfig); err == nil {
		d.Programmed, d.Last = st.Programmed, st.Last
	}
	return d
}

// k4h818UpToDate reports whether the module was last programmed with s.
func (e *Engine) k4h818UpToDate(s k4h818.Settings) bool {
	st, err := radio.SavedK4H818(e.o.RadioConfig)
	return err == nil && st.Programmed != nil && st.Programmed.Settings.Equal(s)
}
