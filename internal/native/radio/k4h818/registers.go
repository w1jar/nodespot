package k4h818

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Command codes (P L534-L700, L442-L452, L967).
const (
	CmdTxFreq       = "AT+01"
	CmdRxFreq       = "AT+05"
	CmdTxCTCSS      = "AT+09"
	CmdRxCTCSS      = "AT+11"
	CmdVolume1      = "AT+14"
	CmdVolume2      = "AT+15"
	CmdSquelch      = "AT+16"
	CmdTxCSSType    = "AT+20"
	CmdRxCSSType    = "AT+21"
	CmdBypassRSSI   = "AT+22"
	CmdTxDCSCode    = "AT+24"
	CmdRxDCSCode    = "AT+28"
	CmdTxDCSInvert  = "AT+32"
	CmdRxDCSInvert  = "AT+33"
	CmdBypassPreDe  = "AT+40"
	CmdBypassVHPF   = "AT+41"
	CmdBypassVLPF   = "AT+42"
	CmdBypassCSSLPF = "AT+43"
	CmdBypassCSSHPF = "AT+44"
	CmdTxGain       = "AT+45"
	// CmdReadConfig and CmdFirmware are sent with a trailing comma, as P
	// does (P L451, L443).
	//
	// nodespot never sends AT+13 (RF drive) or AT+96 (erase the EEPROM): the
	// vendor asked for neither, because AT+96 also restores the factory RF
	// drive, and there are no expert settings (docs/K4H818.md section 9).
	CmdReadConfig = "AT+93,"
	CmdFirmware   = "AT+98,"
)

// Sub-audible types, the values of AT+20 and AT+21 (P L124-L125, L1085-L1090).
const (
	CSSNone     = 0
	CSSCTCSS    = 1
	CSSDCS      = 2
	CSSCTCSSSTE = 3
	CSSDCSSTE   = 4
)

// RegisterFields is how many fields AT+93 returns (P L456).
const RegisterFields = 21

// Registers is the module's configuration as AT+93 returns it, field for
// field in the order of P L462-L483, with the vendor's names in the JSON
// (RFPower, the factory RF drive, is read and never shown or written).
// Frequencies are kHz, CTCSS is Hz times 100, DCS codes are the raw 24-bit
// values of the dcs_normal table, and the Bypass flags are 1 for "filter
// bypassed".
type Registers struct {
	TxFreq         int `json:"txFreq"`
	RxFreq         int `json:"rxFreq"`
	TxCTCSS        int `json:"txCTCSS"`
	RxCTCSS        int `json:"rxCTCSS"`
	RFPower        int `json:"-"`
	Volume1        int `json:"volume1"`
	Volume2        int `json:"volume2"`
	Squelch        int `json:"squelch"`
	TxCSSType      int `json:"txcssType"`
	RxCSSType      int `json:"rxcssType"`
	BypassRSSILPF  int `json:"bypassRSSIlpf"`
	TxDCSCode      int `json:"txCDCSScode"`
	RxDCSCode      int `json:"rxCDCSScode"`
	TxDCSInverted  int `json:"TXnormalCDCSS"` // 1 = inverted (P L498)
	RxDCSInverted  int `json:"RXnormalCDCSS"`
	BypassPreDe    int `json:"bypassPreDe"`
	BypassVoiceHPF int `json:"bypassVoiceHPF"`
	BypassVoiceLPF int `json:"bypassVoiceLPF"`
	BypassCTCSSLPF int `json:"bypassCtcssLPF"`
	BypassCTCSSHPF int `json:"bypassCtcssHPF"`
	TxGain         int `json:"txGainNibble"`
}

func (r *Registers) fields() []*int {
	return []*int{&r.TxFreq, &r.RxFreq, &r.TxCTCSS, &r.RxCTCSS, &r.RFPower, &r.Volume1, &r.Volume2,
		&r.Squelch, &r.TxCSSType, &r.RxCSSType, &r.BypassRSSILPF, &r.TxDCSCode, &r.RxDCSCode,
		&r.TxDCSInverted, &r.RxDCSInverted, &r.BypassPreDe, &r.BypassVoiceHPF, &r.BypassVoiceLPF,
		&r.BypassCTCSSLPF, &r.BypassCTCSSHPF, &r.TxGain}
}

// ParseRegisters parses the data line of AT+93: at least 21 comma separated
// integers (P L453-L483; extra fields are ignored, as P does).
func ParseRegisters(line string) (Registers, error) {
	var r Registers
	parts := strings.Split(strings.TrimSpace(line), ",")
	if len(parts) < RegisterFields {
		return r, fmt.Errorf("%w: expected %d fields, got %q", ErrShortReply, RegisterFields, line)
	}
	for i, p := range r.fields() {
		v, err := strconv.Atoi(strings.TrimSpace(parts[i]))
		if err != nil {
			return Registers{}, fmt.Errorf("%w: field %d is %q, not a number", ErrShortReply, i+1, parts[i])
		}
		*p = v
	}
	return r, nil
}

// String formats r as the AT+93 data line.
func (r Registers) String() string {
	parts := make([]string, 0, RegisterFields)
	for _, p := range r.fields() {
		parts = append(parts, strconv.Itoa(*p))
	}
	return strings.Join(parts, ",")
}

// Validate checks every value Commands would send, before anything goes to
// the module: it stores numbers without range checks, a squelch above 15
// would index outside its lookup table and byte-sized fields keep only the
// low 8 bits (the vendor, section 8, question 19). Flags must be 0 or 1,
// the gains and squelch 0 to 15, the sub-audible types 0 to 4, the
// frequencies whole kHz in the three bands, and a receive CTCSS tone one of
// the tones in the table.
func (r Registers) Validate() error {
	var errs []error
	for _, f := range []struct {
		name string
		khz  int
	}{{"receive", r.RxFreq}, {"transmit", r.TxFreq}} {
		if _, ok := BandOf(f.khz); !ok {
			errs = append(errs, fmt.Errorf("%s frequency %s MHz is not in %s", f.name, formatMHz(f.khz), bandsText))
		}
	}
	for _, f := range []struct {
		name string
		v    int
		max  int
	}{
		{"squelch", r.Squelch, MaxSquelch}, {"RX analog gain (Volume1)", r.Volume1, MaxGain}, {"RX DSP gain (Volume2)", r.Volume2, MaxGain},
		{"TX gain", r.TxGain, MaxGain}, {"transmit tone type", r.TxCSSType, CSSDCSSTE}, {"receive tone type", r.RxCSSType, CSSDCSSTE},
		{"RSSI low-pass flag", r.BypassRSSILPF, 1}, {"transmit DCS polarity", r.TxDCSInverted, 1}, {"receive DCS polarity", r.RxDCSInverted, 1},
		{"pre/de-emphasis flag", r.BypassPreDe, 1}, {"voice high-pass flag", r.BypassVoiceHPF, 1}, {"voice low-pass flag", r.BypassVoiceLPF, 1},
		{"tone low-pass flag", r.BypassCTCSSLPF, 1}, {"tone high-pass flag", r.BypassCTCSSHPF, 1},
	} {
		if f.v < 0 || f.v > f.max {
			errs = append(errs, fmt.Errorf("%s must be 0 to %d", f.name, f.max))
		}
	}
	if r.TxCSSType == CSSCTCSS || r.TxCSSType == CSSCTCSSSTE {
		if r.TxCTCSS < 1 || r.TxCTCSS > 0xFFFF {
			errs = append(errs, fmt.Errorf("transmit CTCSS %d is out of range", r.TxCTCSS))
		}
	}
	if r.RxCSSType == CSSCTCSS || r.RxCSSType == CSSCTCSSSTE {
		if !inCTCSSTable(r.RxCTCSS) {
			errs = append(errs, fmt.Errorf("%s", rxToneNotSupported(float64(r.RxCTCSS)/100)))
		}
	}
	for _, f := range []struct {
		name string
		typ  int
		code int
	}{{"transmit", r.TxCSSType, r.TxDCSCode}, {"receive", r.RxCSSType, r.RxDCSCode}} {
		if (f.typ == CSSDCS || f.typ == CSSDCSSTE) && (f.code < 0 || f.code > 0xFFFFFF) {
			errs = append(errs, fmt.Errorf("%s DCS code %d is out of range", f.name, f.code))
		}
	}
	return errors.Join(errs...)
}

// Commands returns the programming sequence for r in the order of P
// L534-L700 (_programRadioInner). Tones are sent only for the types that
// use them. AT+13 is never sent (the factory RF drive stays). The first
// command is AT+01, which also answers OK or FAIL.
func (r Registers) Commands() []string {
	c := func(code string, v int) string { return code + "," + strconv.Itoa(v) }
	ctcss := func(t int) bool { return t == CSSCTCSS || t == CSSCTCSSSTE }
	dcs := func(t int) bool { return t == CSSDCS || t == CSSDCSSTE }
	out := []string{c(CmdTxFreq, r.TxFreq), c(CmdRxFreq, r.RxFreq)}
	if ctcss(r.TxCSSType) {
		out = append(out, c(CmdTxCTCSS, r.TxCTCSS))
	}
	if ctcss(r.RxCSSType) {
		out = append(out, c(CmdRxCTCSS, r.RxCTCSS))
	}
	out = append(out, c(CmdVolume1, r.Volume1), c(CmdVolume2, r.Volume2), c(CmdTxGain, r.TxGain))
	out = append(out, c(CmdSquelch, r.Squelch), c(CmdTxCSSType, r.TxCSSType), c(CmdRxCSSType, r.RxCSSType),
		c(CmdBypassRSSI, r.BypassRSSILPF))
	if dcs(r.TxCSSType) {
		out = append(out, c(CmdTxDCSCode, r.TxDCSCode))
	}
	if dcs(r.RxCSSType) {
		out = append(out, c(CmdRxDCSCode, r.RxDCSCode))
	}
	if dcs(r.TxCSSType) {
		out = append(out, c(CmdTxDCSInvert, r.TxDCSInverted))
	}
	if dcs(r.RxCSSType) {
		out = append(out, c(CmdRxDCSInvert, r.RxDCSInverted))
	}
	return append(out, c(CmdBypassPreDe, r.BypassPreDe), c(CmdBypassVHPF, r.BypassVoiceHPF),
		c(CmdBypassVLPF, r.BypassVoiceLPF), c(CmdBypassCSSLPF, r.BypassCTCSSLPF), c(CmdBypassCSSHPF, r.BypassCTCSSHPF))
}

// Differences lists the fields Commands would set that differ between want
// and got, as "name: sent X, read back Y". The fields not sent (the tones of
// an unused type, the RF drive) are skipped.
func Differences(want, got Registers) []string {
	var out []string
	cmp := func(name string, a, b int) {
		if a != b {
			out = append(out, fmt.Sprintf("%s: sent %d, read back %d", name, a, b))
		}
	}
	ctcss := func(t int) bool { return t == CSSCTCSS || t == CSSCTCSSSTE }
	dcs := func(t int) bool { return t == CSSDCS || t == CSSDCSSTE }
	cmp("txFreq", want.TxFreq, got.TxFreq)
	cmp("rxFreq", want.RxFreq, got.RxFreq)
	if ctcss(want.TxCSSType) {
		cmp("txCTCSS", want.TxCTCSS, got.TxCTCSS)
	}
	if ctcss(want.RxCSSType) {
		cmp("rxCTCSS", want.RxCTCSS, got.RxCTCSS)
	}
	cmp("volume1", want.Volume1, got.Volume1)
	cmp("volume2", want.Volume2, got.Volume2)
	cmp("txGainNibble", want.TxGain, got.TxGain)
	cmp("squelch", want.Squelch, got.Squelch)
	cmp("txcssType", want.TxCSSType, got.TxCSSType)
	cmp("rxcssType", want.RxCSSType, got.RxCSSType)
	cmp("bypassRSSIlpf", want.BypassRSSILPF, got.BypassRSSILPF)
	if dcs(want.TxCSSType) {
		cmp("txCDCSScode", want.TxDCSCode, got.TxDCSCode)
		cmp("TXnormalCDCSS", want.TxDCSInverted, got.TxDCSInverted)
	}
	if dcs(want.RxCSSType) {
		cmp("rxCDCSScode", want.RxDCSCode, got.RxDCSCode)
		cmp("RXnormalCDCSS", want.RxDCSInverted, got.RxDCSInverted)
	}
	cmp("bypassPreDe", want.BypassPreDe, got.BypassPreDe)
	cmp("bypassVoiceHPF", want.BypassVoiceHPF, got.BypassVoiceHPF)
	cmp("bypassVoiceLPF", want.BypassVoiceLPF, got.BypassVoiceLPF)
	cmp("bypassCtcssLPF", want.BypassCTCSSLPF, got.BypassCTCSSLPF)
	cmp("bypassCtcssHPF", want.BypassCTCSSHPF, got.BypassCTCSSHPF)
	return out
}

// Program sends the whole sequence for r (P L534-L700), one command at a
// time: each is written once and its echo (and OK or FAIL for AT+01) is
// read before the next goes out. Every value is checked first
// ([Registers.Validate]), so nothing is sent for a bad one. It stops at the
// first command the module does not confirm. Like P, it does not erase the
// EEPROM first: every field is sent.
func (s *Session) Program(r Registers) error {
	if err := r.Validate(); err != nil {
		return err
	}
	for i, cmd := range r.Commands() {
		var err error
		if i == 0 {
			err = s.ExecFrequency(cmd)
		} else {
			err = s.Exec(cmd)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
