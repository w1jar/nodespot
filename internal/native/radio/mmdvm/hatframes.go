package mmdvm

import (
	"fmt"
	"time"
)

// Frame sizes of the YSF, NXDN and P25 modes. The host builds the whole
// air frame (sync, channel information, FEC, whitening). Both ways the
// firmware puts a byte in front of it: on transmit MMDVM_HS skips that byte
// (CYSFTX, CNXDNTX and CP25TX writeData, which also check the length: YSF
// and NXDN exactly one more than the frame, P25 at least 19 bytes), and
// MMDVMHost sends 0x00 there, as these builders do. On receive the byte
// says whether the modem found the frame's sync, and RSSI bytes may follow
// the frame (hatRXFrame).
const (
	YSFFrameLen  = 120 // sync, FICH and payload
	NXDNFrameLen = 48  // FSW, LICH, SACCH and two 144-bit halves
	P25LDULen    = 216 // an LDU1 or LDU2 with its status symbols
	P25HdrLen    = 99  // a header data unit
	P25TermLen   = 18  // the shortest P25 frame the firmware sends: a terminator
)

// hatLead is the byte MMDVMHost puts in front of a transmitted YSF, NXDN or
// P25 frame; the firmware skips it.
const hatLead = 0x00

// YSFData is a YSF_DATA frame carrying one 120-byte YSF frame, after the
// leading byte.
func YSFData(frame []byte) ([]byte, error) { return hatLeadData(CmdYSFData, frame, YSFFrameLen) }

// YSFLost is the modem's YSF_LOST frame: it lost the signal.
func YSFLost() []byte { return encode(CmdYSFLost) }

// NXDNData is an NXDN_DATA frame carrying one 48-byte NXDN frame, after the
// leading byte.
func NXDNData(frame []byte) ([]byte, error) { return hatLeadData(CmdNXDNData, frame, NXDNFrameLen) }

// NXDNLost is the modem's NXDN_LOST frame.
func NXDNLost() []byte { return encode(CmdNXDNLost) }

// P25Hdr is a P25_HDR frame carrying a header data unit (99 bytes), after
// the leading byte.
func P25Hdr(frame []byte) ([]byte, error) { return hatLeadData(CmdP25Hdr, frame, P25HdrLen) }

// P25LDU is a P25_LDU frame. After the leading byte it carries an LDU1 or
// LDU2 (216 bytes) or a terminator data unit (P25TermLen bytes up to an
// LDU, starting with the sync).
func P25LDU(frame []byte) ([]byte, error) {
	if len(frame) < P25TermLen || len(frame) > P25LDULen {
		return nil, fmt.Errorf("mmdvm: P25 frame of %d bytes, want %d to %d", len(frame), P25TermLen, P25LDULen)
	}
	return encode(CmdP25LDU, append([]byte{hatLead}, frame...)...), nil
}

// P25Lost is the modem's P25_LOST frame.
func P25Lost() []byte { return encode(CmdP25Lost) }

// D-Star frame sizes: the 41-byte radio header (with its CRC) and a 12-byte
// voice frame (9 bytes AMBE, 3 bytes slow data).
const (
	DStarHeaderLen = 41
	DStarDataLen   = 12
)

// DStarHeader is a DSTAR_HEADER frame carrying the radio header.
func DStarHeader(hdr []byte) ([]byte, error) { return hatData(CmdDStarHeader, hdr, DStarHeaderLen) }

// DStarData is a DSTAR_DATA frame carrying one voice frame.
func DStarData(frame []byte) ([]byte, error) { return hatData(CmdDStarData, frame, DStarDataLen) }

// DStarLost is the modem's DSTAR_LOST frame.
func DStarLost() []byte { return encode(CmdDStarLost) }

// DStarEOT is a DSTAR_EOT frame: the end of a transmission.
func DStarEOT() []byte { return encode(CmdDStarEOT) }

func hatLeadData(cmd byte, frame []byte, n int) ([]byte, error) {
	if len(frame) != n {
		return nil, fmt.Errorf("mmdvm: %s frame of %d bytes, want %d", CommandName(cmd), len(frame), n)
	}
	return encode(cmd, append([]byte{hatLead}, frame...)...), nil
}

func hatData(cmd byte, frame []byte, n int) ([]byte, error) {
	if len(frame) != n {
		return nil, fmt.Errorf("mmdvm: %s frame of %d bytes, want %d", CommandName(cmd), len(frame), n)
	}
	return encode(cmd, frame...), nil
}

// hatCommands maps the data and lost commands of a hat mode.
func hatCommands(mode byte) (data, lost byte) {
	switch mode {
	case ModeYSF:
		return CmdYSFData, CmdYSFLost
	case ModeNXDN:
		return CmdNXDNData, CmdNXDNLost
	case ModeP25:
		return CmdP25LDU, CmdP25Lost
	case ModeDStar:
		return CmdDStarData, CmdDStarLost
	}
	return 0, 0
}

// IsHatMode is true for the modes a hat can run besides DMR: D-Star, YSF,
// NXDN and P25.
func IsHatMode(mode byte) bool {
	return mode == ModeDStar || mode == ModeYSF || mode == ModeNXDN || mode == ModeP25
}

// hatCost is how much of the modem's free space a frame takes: a D-Star
// header 4 (as MMDVMHost counts it), anything else 1.
func hatCost(frame []byte) int {
	if len(frame) > 2 && frame[2] == CmdDStarHeader {
		return 4
	}
	return 1
}

// hatUnitTime is how long the audio of one unit of a hat mode's free space
// (hatCost) lasts on the air: a YSF frame, an NXDN frame, a P25 LDU or a
// D-Star voice frame.
func hatUnitTime(mode byte) time.Duration {
	switch mode {
	case ModeYSF:
		return 100 * time.Millisecond
	case ModeNXDN:
		return 80 * time.Millisecond
	case ModeP25:
		return 180 * time.Millisecond
	}
	return 20 * time.Millisecond // D-Star
}

// hatFrameTime is how long a modem command frame of a hat mode lasts on the
// air. The short ones: a D-Star header (its 660 bits at 4800 bit/s), and
// the P25 terminator, which is a fraction of an LDU.
func hatFrameTime(mode byte, frame []byte) time.Duration {
	switch {
	case len(frame) > 2 && frame[2] == CmdDStarHeader:
		return 138 * time.Millisecond
	case mode == ModeP25 && len(frame) < P25LDULen:
		return 15 * time.Millisecond
	}
	return hatUnitTime(mode)
}
