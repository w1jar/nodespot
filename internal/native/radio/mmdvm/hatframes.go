package mmdvm

import "fmt"

// Frame sizes of the YSF, NXDN and P25 modes. The host builds the whole
// air frame (sync, channel information, FEC, whitening) and these builders
// put it in a frame as it is. What the modem receives comes in the
// firmware's own layout, with a byte in front and RSSI bytes after
// (hatRXFrame). Whether the firmware wants that byte in front of a
// transmitted frame too is unverified: these modes do not transmit.
const (
	YSFFrameLen  = 120 // sync, FICH and payload
	NXDNFrameLen = 48  // FSW, LICH, SACCH and two 144-bit halves
	P25LDULen    = 216 // an LDU1 or LDU2 with its status symbols
	P25HdrLen    = 99  // a header data unit
)

// YSFData is a YSF_DATA frame carrying one 120-byte YSF frame.
func YSFData(frame []byte) ([]byte, error) { return hatData(CmdYSFData, frame, YSFFrameLen) }

// YSFLost is the modem's YSF_LOST frame: it lost the signal.
func YSFLost() []byte { return encode(CmdYSFLost) }

// NXDNData is an NXDN_DATA frame carrying one 48-byte NXDN frame.
func NXDNData(frame []byte) ([]byte, error) { return hatData(CmdNXDNData, frame, NXDNFrameLen) }

// NXDNLost is the modem's NXDN_LOST frame.
func NXDNLost() []byte { return encode(CmdNXDNLost) }

// P25Hdr is a P25_HDR frame carrying a header data unit (99 bytes).
func P25Hdr(frame []byte) ([]byte, error) { return hatData(CmdP25Hdr, frame, P25HdrLen) }

// P25LDU is a P25_LDU frame. It carries an LDU1 or LDU2 (216 bytes) or a
// terminator data unit (any shorter frame, which starts with the sync).
func P25LDU(frame []byte) ([]byte, error) {
	if len(frame) == 0 || len(frame) > P25LDULen {
		return nil, fmt.Errorf("mmdvm: P25 frame of %d bytes", len(frame))
	}
	return encode(CmdP25LDU, frame...), nil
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
