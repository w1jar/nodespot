package k4h818

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Ranges, as P validates them.
const (
	// MaxSquelch is the highest squelch. P accepts 0-15 (P L825-L830,
	// L1316); its PDFs say 8 levels. nodespot follows the code.
	MaxSquelch = 15
	// MaxVolume is the highest friendly RX volume index (P L834-L838).
	MaxVolume = len(volume1) - 1
	// DefaultVolume is the vendor's recommended RX volume (P L996-L997).
	DefaultVolume = 30
	// MaxGain is the highest raw value of AT+14, AT+15 and AT+45 (P L848,
	// L862, L1337, L1352).
	MaxGain = 15
	// DefaultTxGain is the TX gain P sends unless told otherwise (P L855).
	DefaultTxGain = 0x0B
	// DefaultSquelch is the squelch of the vendor's default profiles (P L1000).
	DefaultSquelch = 5
)

// Band is an amateur band the module covers, in kHz, ends included
// (P L370-L373 HAM_BANDS, in_valid_ham_band uses lo <= f <= hi).
type Band struct{ LoKHz, HiKHz int }

// Bands are the module's bands: 2 m, 1.25 m and 70 cm (P L370).
var Bands = []Band{{144000, 148000}, {222000, 225000}, {420000, 450000}}

// BandOf returns the band khz is in.
func BandOf(khz int) (Band, bool) {
	for _, b := range Bands {
		if khz >= b.LoKHz && khz <= b.HiKHz {
			return b, true
		}
	}
	return Band{}, false
}

// bandsText names the bands in error messages.
const bandsText = "144-148, 222-225 or 420-450 MHz"

func formatMHz(khz int) string { return fmt.Sprintf("%.3f", float64(khz)/1000) }

// KHz converts MHz to whole kHz. AT+01 and AT+05 take integer kHz and the
// firmware neither rounds nor refuses a value (the vendor, section 8,
// question 12), so a frequency that is not a whole number of kHz (146.5125)
// is an error here instead of being rounded.
func KHz(mhz float64) (int, error) {
	x := mhz * 1000
	k := math.Round(x)
	// 146.52*1000 is 146520.00000000001: allow float noise, nothing more.
	if math.IsNaN(x) || math.IsInf(x, 0) || math.Abs(x-k) > 1e-6 {
		return 0, fmt.Errorf("frequency %v MHz is not a whole number of kHz: the K4H818 takes whole kHz (for example 146.520 or 146.525), nodespot does not round it", mhz)
	}
	return int(k), nil
}

// Filters are the module's six audio filters, true meaning the filter is on
// (the wire value 0; 1 bypasses it, P L518-L523).
type Filters struct {
	Emphasis      bool `json:"emphasis"`      // AT+40 pre/de-emphasis
	VoiceHighPass bool `json:"voiceHighPass"` // AT+41
	VoiceLowPass  bool `json:"voiceLowPass"`  // AT+42
	ToneLowPass   bool `json:"toneLowPass"`   // AT+43 CTCSS/DCS low-pass
	ToneHighPass  bool `json:"toneHighPass"`  // AT+44 CTCSS/DCS high-pass
	RSSILowPass   bool `json:"rssiLowPass"`   // AT+22
}

// AllFilters is every filter on: the vendor default (P L1001-L1006).
func AllFilters() Filters { return Filters{true, true, true, true, true, true} }

// Settings is what an operator sets, in friendly units.
type Settings struct {
	// RxKHz and TxKHz are the receive and transmit frequencies in kHz.
	RxKHz int `json:"rxKHz"`
	TxKHz int `json:"txKHz"`
	// RxTone and TxTone are "" (none), a CTCSS tone such as "100.0", or a
	// DCS code such as "D023N" or "D023I" (I = inverted).
	RxTone string `json:"rxTone,omitempty"`
	TxTone string `json:"txTone,omitempty"`
	// RxSTE and TxSTE add squelch tail elimination to a tone (sub-audible
	// types 3 and 4).
	RxSTE bool `json:"rxSte,omitempty"`
	TxSTE bool `json:"txSte,omitempty"`
	// Squelch is 0 to MaxSquelch.
	Squelch int `json:"squelch"`
	// Volume1 and Volume2 are the raw RX analog and DSP gains (AT+14, AT+15),
	// 0 to 15; [VolumeLevel] gives them for the friendly volume 0-39.
	Volume1 int `json:"volume1"`
	Volume2 int `json:"volume2"`
	// TxGain is AT+45, 0 to 15.
	TxGain  int     `json:"txGain"`
	Filters Filters `json:"filters"`
}

// DefaultSettings are the vendor default profile (P L976-L1006) without a
// frequency: squelch 5, volume 30, TX gain 11, every filter on. The RF drive
// is never sent. The tones are none (the vendor's profile sets 100.0 both ways).
func DefaultSettings() Settings {
	v1, v2, _ := VolumeLevel(DefaultVolume)
	return Settings{Squelch: DefaultSquelch, Volume1: v1, Volume2: v2, TxGain: DefaultTxGain, Filters: AllFilters()}
}

// VolumeLevel returns the AT+14 and AT+15 values of the friendly RX volume
// (P L834-L838).
func VolumeLevel(i int) (v1, v2 int, ok bool) {
	if i < 0 || i > MaxVolume {
		return 0, 0, false
	}
	return volume1[i], volume2[i], true
}

// VolumeIndex is the friendly volume of a raw pair, or -1 when the pair is
// not in the table (P L424-L430; every pair is unique).
func VolumeIndex(v1, v2 int) int {
	for i := range volume1 {
		if volume1[i] == v1 && volume2[i] == v2 {
			return i
		}
	}
	return -1
}

// inCTCSSTable reports whether x (Hz times 100) is one of the 38 tones.
func inCTCSSTable(x int) bool {
	for _, t := range ctcssX100 {
		if t == x {
			return true
		}
	}
	return false
}

// rxToneNotSupported is the error for a receive CTCSS tone outside the
// table. The firmware has a 41-entry table and nodespot knows 38 of its
// tones (K4H818-prog's); the detection threshold for any other value is
// undefined (the vendor, section 8, question 13), so nothing is sent.
func rxToneNotSupported(hz float64) string {
	return fmt.Sprintf("receive CTCSS %s Hz is not supported yet: the K4H818 only detects the tones in its own table, and nodespot knows 38 of them (67.0 to 250.3 Hz, such as 100.0); pick one of those", strconv.FormatFloat(hz, 'f', -1, 64))
}

// CTCSSTones returns the tones the module takes, in Hz (P L45-L84).
func CTCSSTones() []float64 {
	out := make([]float64, len(ctcssX100))
	for i, t := range ctcssX100 {
		out[i] = float64(t) / 100
	}
	return out
}

// DCSCodes returns the DCS codes the module takes (P L86-L94).
func DCSCodes() []string { return append([]string(nil), dcsCodes[:]...) }

// Tone is a parsed tone.
type Tone struct {
	// Kind is CSSNone, CSSCTCSS or CSSDCS (STE is added by the settings).
	Kind int
	// CTCSS is the tone in Hz times 100, as sent.
	CTCSS int
	// DCS is the code ("023") and DCSRaw the value sent (P L98-L109).
	DCS      string
	DCSRaw   int
	Inverted bool
}

var dcsRE = regexp.MustCompile(`^D([0-7]{3})([NI])$`)

// ParseRxTone is [ParseTone] for the receive side. A CTCSS tone that is not
// in the table is refused as "not supported yet" (see rxToneNotSupported).
func ParseRxTone(s string) (Tone, error) {
	t, err := ParseTone(s)
	if err == nil {
		return t, nil
	}
	if hz, perr := strconv.ParseFloat(strings.TrimSpace(s), 64); perr == nil && hz > 0 && !math.IsInf(hz, 0) {
		return Tone{}, errors.New(rxToneNotSupported(hz))
	}
	return Tone{}, err
}

// ParseTone parses "", "100.0", "D023N" or "D023I", for the transmit side.
// CTCSS tones must be one of the 38 the vendor's wizard accepts (P L1180);
// DCS codes one of its 83 (P L804).
func ParseTone(s string) (Tone, error) {
	s = strings.ToUpper(strings.TrimSpace(s))
	if s == "" || s == "NONE" {
		return Tone{}, nil
	}
	if m := dcsRE.FindStringSubmatch(s); m != nil {
		for i, c := range dcsCodes {
			if c == m[1] {
				return Tone{Kind: CSSDCS, DCS: c, DCSRaw: dcsNormal[i], Inverted: m[2] == "I"}, nil
			}
		}
		return Tone{}, fmt.Errorf("DCS code %s is not one the K4H818 takes", m[1])
	}
	if hz, err := strconv.ParseFloat(s, 64); err == nil {
		x := int(math.Round(hz * 100))
		for _, t := range ctcssX100 {
			if t == x {
				return Tone{Kind: CSSCTCSS, CTCSS: x}, nil
			}
		}
	}
	return Tone{}, fmt.Errorf("tone %q is not a standard CTCSS tone (such as 100.0) or DCS code (such as D023N)", s)
}

// String formats t the way ParseTone reads it.
func (t Tone) String() string {
	switch t.Kind {
	case CSSCTCSS:
		return strconv.FormatFloat(float64(t.CTCSS)/100, 'f', 1, 64)
	case CSSDCS:
		pol := "N"
		if t.Inverted {
			pol = "I"
		}
		return "D" + t.DCS + pol
	}
	return ""
}

// Validate checks every value against the ranges P accepts and says what is
// wrong in plain words.
func (s Settings) Validate() error {
	_, err := s.Registers()
	return err
}

// Registers converts s to the module's values, checking them.
func (s Settings) Registers() (Registers, error) {
	var errs []error
	r := Registers{TxFreq: s.TxKHz, RxFreq: s.RxKHz, Squelch: s.Squelch, Volume1: s.Volume1, Volume2: s.Volume2, TxGain: s.TxGain}
	for _, f := range []struct {
		name string
		khz  int
	}{{"receive", s.RxKHz}, {"transmit", s.TxKHz}} {
		if _, ok := BandOf(f.khz); !ok {
			errs = append(errs, fmt.Errorf("%s frequency %s MHz is not in %s", f.name, formatMHz(f.khz), bandsText))
		}
	}
	tone := func(name, s string, parse func(string) (Tone, error), ste bool, kind, ctcss, dcs, inv *int) {
		t, err := parse(s)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s tone: %w", name, err))
			return
		}
		*kind = t.Kind
		*ctcss, *dcs = t.CTCSS, t.DCSRaw
		if t.Inverted {
			*inv = 1
		}
		if ste {
			if t.Kind == CSSNone {
				errs = append(errs, fmt.Errorf("%s squelch tail elimination needs a tone", name))
				return
			}
			*kind += 2 // CTCSS 1 -> 3, DCS 2 -> 4 (P L1088-L1093)
		}
	}
	tone("receive", s.RxTone, ParseRxTone, s.RxSTE, &r.RxCSSType, &r.RxCTCSS, &r.RxDCSCode, &r.RxDCSInverted)
	tone("transmit", s.TxTone, ParseTone, s.TxSTE, &r.TxCSSType, &r.TxCTCSS, &r.TxDCSCode, &r.TxDCSInverted)
	if s.Squelch < 0 || s.Squelch > MaxSquelch {
		errs = append(errs, fmt.Errorf("squelch must be 0 to %d", MaxSquelch))
	}
	for _, g := range []struct {
		name string
		v    int
	}{{"RX analog gain (Volume1)", s.Volume1}, {"RX DSP gain (Volume2)", s.Volume2}, {"TX gain", s.TxGain}} {
		if g.v < 0 || g.v > MaxGain {
			errs = append(errs, fmt.Errorf("%s must be 0 to %d", g.name, MaxGain))
		}
	}
	b := func(on bool) int {
		if on {
			return 0
		}
		return 1
	}
	f := s.Filters
	r.BypassPreDe, r.BypassVoiceHPF, r.BypassVoiceLPF = b(f.Emphasis), b(f.VoiceHighPass), b(f.VoiceLowPass)
	r.BypassCTCSSLPF, r.BypassCTCSSHPF, r.BypassRSSILPF = b(f.ToneLowPass), b(f.ToneHighPass), b(f.RSSILowPass)
	if len(errs) == 0 {
		// The last line of defence, shared with Program.
		errs = append(errs, r.Validate())
	}
	return r, errors.Join(errs...)
}

// Equal reports whether a and b program the module the same way.
func (s Settings) Equal(o Settings) bool { return s == o }

// Decode turns registers read from the module into settings, for display.
// A tone the tables do not know reads as its raw
// value ("D?6557239", "123.4"), and a sub-audible type outside 0-4 as "?".
func Decode(r Registers) Settings {
	s := Settings{RxKHz: r.RxFreq, TxKHz: r.TxFreq, Squelch: r.Squelch, Volume1: r.Volume1, Volume2: r.Volume2, TxGain: r.TxGain}
	tone := func(kind, ctcss, dcs, inv int) (string, bool) {
		switch kind {
		case CSSNone:
			return "", false
		case CSSCTCSS, CSSCTCSSSTE:
			return strconv.FormatFloat(float64(ctcss)/100, 'f', 1, 64), kind == CSSCTCSSSTE
		case CSSDCS, CSSDCSSTE:
			pol := "N"
			if inv != 0 {
				pol = "I"
			}
			for i, raw := range dcsNormal {
				if raw == dcs {
					return "D" + dcsCodes[i] + pol, kind == CSSDCSSTE
				}
			}
			return "D?" + strconv.Itoa(dcs), kind == CSSDCSSTE
		}
		return "?", false
	}
	s.RxTone, s.RxSTE = tone(r.RxCSSType, r.RxCTCSS, r.RxDCSCode, r.RxDCSInverted)
	s.TxTone, s.TxSTE = tone(r.TxCSSType, r.TxCTCSS, r.TxDCSCode, r.TxDCSInverted)
	s.Filters = Filters{Emphasis: r.BypassPreDe == 0, VoiceHighPass: r.BypassVoiceHPF == 0, VoiceLowPass: r.BypassVoiceLPF == 0,
		ToneLowPass: r.BypassCTCSSLPF == 0, ToneHighPass: r.BypassCTCSSHPF == 0, RSSILowPass: r.BypassRSSILPF == 0}
	return s
}
