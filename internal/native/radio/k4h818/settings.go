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
	// MaxGain is the highest raw value of AT+13, AT+14, AT+15 and AT+45
	// (P L848, L862, L1337, L1352).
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

// KHz converts MHz to integer kHz, rounding as P's ini import does (P L760,
// int(round(MHz*1000)); its wizard truncates instead, P L1048, which turns
// 146.52 into 146519 on some inputs).
func KHz(mhz float64) int { return int(math.Round(mhz * 1000)) }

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
	TxGain int `json:"txGain"`
	// RFDrive is AT+13, 0 to 15; nil does not send it, so the module keeps
	// its factory value (P L593-L601, L859-L869).
	RFDrive *int    `json:"rfDrive,omitempty"`
	Filters Filters `json:"filters"`
}

// DefaultSettings are the vendor default profile (P L976-L1006) without a
// frequency: squelch 5, volume 30, TX gain 11, every filter on, RF drive not
// sent. The tones are none (the vendor's profile sets 100.0 both ways).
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

// ParseTone parses "", "100.0", "D023N" or "D023I". CTCSS tones must be one
// of the 38 the vendor's wizard accepts (P L1180); DCS codes one of its 83
// (P L804).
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
			errs = append(errs, fmt.Errorf("%s frequency %.3f MHz is not in 144-148, 222-225 or 420-450 MHz", f.name, float64(f.khz)/1000))
		}
	}
	tone := func(name, s string, ste bool, kind, ctcss, dcs, inv *int) {
		t, err := ParseTone(s)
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
	tone("receive", s.RxTone, s.RxSTE, &r.RxCSSType, &r.RxCTCSS, &r.RxDCSCode, &r.RxDCSInverted)
	tone("transmit", s.TxTone, s.TxSTE, &r.TxCSSType, &r.TxCTCSS, &r.TxDCSCode, &r.TxDCSInverted)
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
	if s.RFDrive != nil {
		if *s.RFDrive < 0 || *s.RFDrive > MaxGain {
			errs = append(errs, fmt.Errorf("RF drive must be 0 to %d", MaxGain))
		}
		r.RFPower = *s.RFDrive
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
	return r, errors.Join(errs...)
}

// Equal reports whether a and b program the module the same way.
func (s Settings) Equal(o Settings) bool {
	if (s.RFDrive == nil) != (o.RFDrive == nil) || (s.RFDrive != nil && *s.RFDrive != *o.RFDrive) {
		return false
	}
	s.RFDrive, o.RFDrive = nil, nil
	return s == o
}

// Decode turns registers read from the module into settings, for display.
// RFDrive is always set. A tone the tables do not know reads as its raw
// value ("D?6557239", "123.4"), and a sub-audible type outside 0-4 as "?".
func Decode(r Registers) Settings {
	s := Settings{RxKHz: r.RxFreq, TxKHz: r.TxFreq, Squelch: r.Squelch, Volume1: r.Volume1, Volume2: r.Volume2, TxGain: r.TxGain}
	rf := r.RFPower
	s.RFDrive = &rf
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
