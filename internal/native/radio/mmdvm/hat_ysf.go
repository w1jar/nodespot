package mmdvm

import (
	"encoding/hex"
	"fmt"
	"log/slog"
	"math/bits"
	"strings"
	"sync/atomic"

	"github.com/w1jar/nodespot/internal/dv/network"
	air "github.com/w1jar/nodespot/internal/dv/ysf"
	"github.com/w1jar/nodespot/internal/dv/ysf/wiresx"
)

const (
	ysfFrameTotal = 6 // FICH FT: FN runs 0..6
	ysfCSMode     = 2 // FICH CS, as the network client sends it
	ysfVoicePer   = 5 // AMBE frames per communications frame
)

// ysfHat carries YSF voice that is AMBE+2, like the YSF network client's,
// between the modem and the node: V/D mode 2 ("DN") both ways, and V/D mode
// 1 from the radio (the node always transmits DN). Voice FR ("VW") frames
// hold full-rate IMBE, which the node's AMBE-only path cannot carry, so they
// are dropped and counted. Data FR transmissions carry no voice: the Wires-X
// commands among them are reported, the rest goes nowhere.
type ysfHat struct {
	log     *slog.Logger
	dropped *atomic.Uint64

	rxOn     bool
	vwLogged bool
	// rxDT is the data type of the call's last communications frame with a
	// good FICH, rxDTOK whether there is one. A frame whose FICH is lost is
	// taken as voice of that type, and only if it looks like it: taking it
	// as DN after a VW frame would send VW bits to the network as AMBE.
	rxDT   uint8
	rxDTOK bool
	stat   ysfRXStat
	// rxData is set while the open call is a data transmission (its header
	// said so, or its first frame), wx reads the Wires-X command in it.
	rxData bool
	wx     wiresx.Collector

	src  string
	buf  [][air.AMBELen]byte
	comm int
}

func (y *ysfHat) codec() network.Codec { return network.CodecAMBE }
func (y *ysfHat) size() int            { return air.AMBELen }
func (y *ysfHat) space(s Status) int   { return s.YSFSpace }

func (y *ysfHat) rxReset() {
	y.report()
	y.rxOn, y.vwLogged, y.rxDTOK, y.rxData = false, false, false, false
	y.wx.Reset()
}

// ysfRawFrames is how many frames of a transmission are kept to be logged
// when it gave no voice.
const ysfRawFrames = 6

// ysfRXStat is what a received transmission was made of, to tell in the log
// why it gave no voice.
type ysfRXStat struct {
	src                           string
	frames                        int
	headers, terms, tests         int
	voice, vw, data               int // communications frames with a good FICH; voice is DN and V/D mode 1
	guessed                       int // FICH lost, taken as voice (looksLike)
	badFICH                       int // FICH lost, dropped
	commands                      int // Wires-X commands read
	syncErrs, syncWorst, syncBits int
	raw                           []string
}

// count adds a frame to the statistics: ok is false when its FICH is lost,
// taken whether it was carried as voice all the same.
func (y *ysfHat) count(data []byte, f air.FICH, ok, taken bool) {
	t := &y.stat
	t.frames++
	if len(t.raw) < ysfRawFrames {
		t.raw = append(t.raw, hex.EncodeToString(data))
	}
	errs := 0
	for i, b := range air.Sync {
		errs += bits.OnesCount8(data[i] ^ b)
	}
	t.syncErrs += errs
	t.syncBits += 8 * air.SyncLen
	t.syncWorst = max(t.syncWorst, errs)
	switch {
	case !ok && taken:
		t.guessed++
	case !ok:
		t.badFICH++
	case f.FI == air.FIHeader:
		t.headers++
	case f.FI == air.FITerminator:
		t.terms++
	case f.FI == air.FITest:
		t.tests++
	case f.DT == air.DTVDMode1, f.DT == air.DTVDMode2:
		t.voice++
	case f.DT == air.DTVoiceFRMode:
		t.vw++
	default:
		t.data++
	}
}

// report logs a transmission that ended without any voice for the node,
// with its first frames, and forgets the statistics. A key-up too short for
// voice (a header and a terminator) is not logged, nor is a VW call or a
// Wires-X command: rx has logged those.
func (y *ysfHat) report() {
	t := y.stat
	y.stat = ysfRXStat{}
	if t.voice+t.guessed+t.commands > 0 || (t.badFICH+t.tests+t.data == 0 && t.headers < 3) {
		return
	}
	y.log.Info("mmdvm: YSF transmission received without usable voice", "src", t.src,
		"frames", t.frames, "headers", t.headers, "terminators", t.terms,
		"dataFR", t.data, "voiceFR", t.vw, "test", t.tests, "unreadableFICH", t.badFICH,
		"syncBER", fmt.Sprintf("%.1f%%", 100*float64(t.syncErrs)/float64(t.syncBits)),
		"worstSync", fmt.Sprintf("%d/%d", t.syncWorst, 8*air.SyncLen),
		"raw", strings.Join(t.raw, " "))
}

func trimCS(b []byte) string { return strings.TrimRight(string(b), " \x00") }

func padCS(s string) string {
	if len(s) > air.CallsignLen {
		s = s[:air.CallsignLen]
	}
	return s + strings.Repeat(" ", air.CallsignLen-len(s))
}

// open starts a call, ending the one that is open. With same set it is the
// same transmission, which keeps its statistics.
func (y *ysfHat) open(h network.CallHeader, same bool, o hatOut) {
	var kept ysfRXStat
	if y.rxOn && same {
		kept, y.stat = y.stat, ysfRXStat{}
	}
	o.start(h) // resets the state of a call that was open
	y.rxOn, y.rxData = true, h.Data
	y.vwLogged, y.rxDTOK = false, false
	y.wx.Reset()
	if kept.frames > 0 {
		y.stat = kept
	}
}

func (y *ysfHat) rx(data []byte, lost bool, o hatOut) {
	if lost {
		if y.rxOn {
			o.end()
		}
		y.report() // frames that never opened a call
		return
	}
	if len(data) != air.FrameLen {
		return
	}
	f, ok := air.DecodeFICH(data)
	if !ok {
		// A frame whose FICH is lost: the call goes on in the mode of its
		// last good communications frame (as the network client does) if it
		// looks like it. Anything else, or no good frame yet, is dropped: VW
		// or data bits must not go out as AMBE.
		if !y.rxOn || !y.rxDTOK || !looksLike(y.rxDT, data) {
			y.count(data, f, false, false)
			return
		}
		f = air.FICH{FI: air.FICommunications, DT: y.rxDT}
	}
	switch f.FI {
	case air.FITerminator:
		o.heard(0, 0)
		y.count(data, f, ok, false)
		if y.rxOn {
			o.end()
		}
		return
	case air.FIHeader:
		o.heard(0, 0)
		src := ""
		if csd1, ok1, _, _ := air.ReadCSD(data); ok1 {
			src = trimCS(csd1[10:])
		}
		// After nothing but headers the next one restarts the call, but it
		// is the same transmission.
		y.open(network.CallHeader{Src: src, DGID: f.DGID, Data: f.DT == air.DTDataFRMode}, y.stat.headers == y.stat.frames, o)
		y.stat.src = src
		y.count(data, f, ok, false)
		y.wx.Frame(f, data) // the callsign
		return
	case air.FICommunications:
	default:
		y.count(data, f, ok, false)
		return
	}
	switch isData := f.DT == air.DTDataFRMode; {
	case !y.rxOn:
		y.open(network.CallHeader{DGID: f.DGID, Data: isData}, false, o)
	case y.rxData && !isData:
		// Voice after all: a call like any other from here on.
		y.open(network.CallHeader{Src: y.stat.src, DGID: f.DGID}, true, o)
	}
	y.rxDT, y.rxDTOK = f.DT, true
	y.count(data, f, ok, true)
	o.heard(ysfVoiceErrs(data, f))
	switch f.DT {
	case air.DTDataFRMode:
		if r, ok := y.wx.Frame(f, data); ok {
			y.stat.commands++
			o.command(r)
		}
	case air.DTVDMode1:
		for j := 0; j < ysfVoicePer; j++ {
			a, _ := air.ReadVD1VCH(data, j)
			o.voice(a[:])
		}
	case air.DTVDMode2:
		for j := 0; j < ysfVoicePer; j++ {
			a, _ := air.ReadVCH(data, j)
			o.voice(a[:])
		}
	case air.DTVoiceFRMode:
		n := uint64(len(air.VWBlocks(f)))
		y.dropped.Add(n)
		if !y.vwLogged {
			y.vwLogged = true
			y.log.Info("mmdvm: YSF Voice FR (VW) frame dropped: only DN and V/D mode 1 (AMBE+2) voice is carried; "+
				"the rest of this call's VW frames are dropped too", "dgid", f.DGID)
		}
	}
}

// The bits of a frame's voice channels that have error correction, for each
// kind of voice: Golay and Hamming codes in V/D mode 1 and Voice FR (VW),
// each bit sent three times in V/D mode 2 (DN).
const (
	ysfVD1Bits = ambeFECBits
	ysfDNBits  = 81
	ysfVWBits  = 137
)

// ysfVoiceErrs counts the bit errors the voice FEC corrects in a
// communications frame, and the bits it protects (0 without voice). A DN
// triplet that disagrees counts as one error. VW is counted too, though
// its voice is not carried: the tuning is the same.
func ysfVoiceErrs(data []byte, f air.FICH) (errs, bits int) {
	switch f.DT {
	case air.DTVDMode1:
		for j := 0; j < ysfVoicePer; j++ {
			_, e := air.ReadVD1VCH(data, j)
			errs, bits = errs+e, bits+ysfVD1Bits
		}
	case air.DTVDMode2:
		for j := 0; j < ysfVoicePer; j++ {
			_, e := air.ReadVCH(data, j)
			errs, bits = errs+e, bits+ysfDNBits
		}
	case air.DTVoiceFRMode:
		for _, j := range air.VWBlocks(f) {
			_, e := air.ReadVW(data, j)
			errs, bits = errs+e, bits+ysfVWBits
		}
	}
	return errs, bits
}

// ysfDNMaxErrs is the most repetition triplets (of the 135 in a frame's
// five voice channels) that may disagree for a frame with no FICH to be
// taken as DN. A DN frame through a channel with 5% bit errors disagrees in
// about 14% of them (19), with 12% about 32% (43); a frame of another kind
// (VW, data) read as DN in about 75% (101; 95 to 111 in the tests), so a
// third separates them with a wide margin.
const ysfDNMaxErrs = 135 / 3

// ysfVD1MaxErrs is the most bit errors the voice FEC may correct in a frame
// (its five voice channels together) for one with no FICH to be taken as
// V/D mode 1. Measured on 20000 generated frames of each kind: random bits,
// DN, VW and callsign data read as V/D mode 1 give 23 or more, and 96% of
// V/D mode 1 frames with 5% bit errors give 20 or fewer.
const ysfVD1MaxErrs = 20

// looksLike tells whether a frame whose FICH is lost carries voice of data
// type dt. It is false for the types that are not carried.
func looksLike(dt uint8, data []byte) bool {
	switch dt {
	case air.DTVDMode1:
		return looksVD1(data)
	case air.DTVDMode2:
		return looksDN(data)
	}
	return false
}

// looksVD1 is looksDN for V/D mode 1: the data channel passes its CRC, or
// the voice FEC finds few errors.
func looksVD1(data []byte) bool {
	if _, ok := air.ReadVD1DCH(data); ok {
		return true
	}
	errs := 0
	for j := 0; j < ysfVoicePer; j++ {
		_, e := air.ReadVD1VCH(data, j)
		errs += e
	}
	return errs <= ysfVD1MaxErrs
}

// looksDN tells whether a frame whose FICH is lost carries DN (V/D mode 2):
// its data channel passes its CRC, or the three copies of each protected
// AMBE bit mostly agree. The call's last good frame being DN is not enough:
// the radio may have just switched to VW, and a VW frame read as DN is
// noise.
func looksDN(data []byte) bool {
	if _, ok := air.ReadDCH(data); ok {
		return true
	}
	errs := 0
	for j := 0; j < ysfVoicePer; j++ {
		_, e := air.ReadVCH(data, j)
		errs += e
	}
	return errs <= ysfDNMaxErrs
}

func (y *ysfHat) frame(fi, fn uint8) []byte {
	fr := make([]byte, air.FrameLen)
	copy(fr, air.Sync[:])
	air.FICH{FI: fi, CS: ysfCSMode, FN: fn, FT: ysfFrameTotal, DT: air.DTVDMode2}.Encode(fr)
	return fr
}

func (y *ysfHat) headerOrTerm(fi uint8) []byte {
	fr := y.frame(fi, 0)
	var csd1, csd2 [20]byte
	copy(csd1[:], padCS("ALL")+y.src)
	copy(csd2[:], strings.Repeat(" ", 20))
	air.WriteCSD(fr, csd1, csd2)
	out, _ := YSFData(fr)
	return out
}

func (y *ysfHat) txStart(h network.CallHeader) [][]byte {
	y.src = padCS(strings.ToUpper(strings.TrimSpace(h.Src)))
	y.buf, y.comm = nil, 0
	return [][]byte{y.headerOrTerm(air.FIHeader)}
}

func (y *ysfHat) sendComm() []byte {
	for len(y.buf) < ysfVoicePer {
		y.buf = append(y.buf, air.AMBESilence)
	}
	fn := uint8(y.comm % (ysfFrameTotal + 1))
	y.comm++
	fr := y.frame(air.FICommunications, fn)
	var dch [10]byte
	switch fn {
	case 0:
		copy(dch[:], padCS("ALL"))
	case 1, 2:
		copy(dch[:], y.src)
	default:
		copy(dch[:], strings.Repeat(" ", 10))
	}
	air.WriteDCH(fr, dch)
	for j, a := range y.buf {
		air.WriteVCH(fr, j, a)
	}
	y.buf = y.buf[:0]
	out, _ := YSFData(fr)
	return out
}

func (y *ysfHat) txVoice(data []byte) [][]byte {
	var a [air.AMBELen]byte
	copy(a[:], data)
	y.buf = append(y.buf, a)
	if len(y.buf) == ysfVoicePer {
		return [][]byte{y.sendComm()}
	}
	return nil
}

func (y *ysfHat) txEnd() [][]byte {
	var out [][]byte
	if len(y.buf) > 0 {
		out = append(out, y.sendComm())
	}
	return append(out, y.headerOrTerm(air.FITerminator))
}
