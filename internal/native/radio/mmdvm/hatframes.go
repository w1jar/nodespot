package mmdvm

import "fmt"

// Frame sizes of the YSF, NXDN and P25 modes. The modem carries the whole
// air frame (sync, channel information, FEC, whitening) as the host built
// it, with no control byte in front, and only modulates it.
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
	}
	return 0, 0
}

// IsHatMode is true for the modes a hat can run besides DMR: YSF, NXDN and P25.
func IsHatMode(mode byte) bool { return mode == ModeYSF || mode == ModeNXDN || mode == ModeP25 }
