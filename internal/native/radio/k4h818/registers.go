package k4h818

import (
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
	CmdRFPower      = "AT+13"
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
	// CmdReadConfig, CmdEraseEEPROM and CmdFirmware are sent with a
	// trailing comma, as P does (P L451, L967, L443).
	CmdReadConfig  = "AT+93,"
	CmdEraseEEPROM = "AT+96,"
	CmdFirmware    = "AT+98,"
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
// field in the order of P L462-L483, with the vendor's names in the JSON.
// Frequencies are kHz, CTCSS is Hz times 100, DCS codes are the raw 24-bit
// values of the dcs_normal table, and the Bypass flags are 1 for "filter
// bypassed".
type Registers struct {
	TxFreq         int `json:"txFreq"`
	RxFreq         int `json:"rxFreq"`
	TxCTCSS        int `json:"txCTCSS"`
	RxCTCSS        int `json:"rxCTCSS"`
	RFPower        int `json:"rfPower"`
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

// Commands returns the programming sequence for r in the order of P
// L534-L700 (_programRadioInner). Tones are sent only for the types that
// use them; AT+13 only with withRFPower (P L593-L601, rfPower None is not
// sent). The first command is AT+01, which also answers OK or FAIL.
func (r Registers) Commands(withRFPower bool) []string {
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
	if withRFPower {
		out = append(out, c(CmdRFPower, r.RFPower))
	}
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

// Differences lists the fields Commands(withRFPower) would set that differ
// between want and got, as "name: want X, read Y". The fields not sent
// (the tones of an unused type, AT+13 without withRFPower) are skipped.
func Differences(want, got Registers, withRFPower bool) []string {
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
	if withRFPower {
		cmp("rfPower", want.RFPower, got.RFPower)
	}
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

// Program sends the whole sequence for r (P L534-L700). It stops at the
// first command the module does not confirm. Like P, it does not erase the
// EEPROM first: every field is sent.
func (s *Session) Program(r Registers, withRFPower bool) error {
	for i, cmd := range r.Commands(withRFPower) {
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
