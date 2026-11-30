package homebrew

import (
	"strings"
	"testing"
)

// The RPTC of a node with an MMDVM hat, byte for byte: placeholder
// frequencies, callsign and ID, no station details.
func TestMarshalRPTCGoldenHat(t *testing.T) {
	got := marshalRPTC(rptcInfo{
		ID: 1234567, Callsign: "N0CALL", RxFreq: 438800000, TxFreq: 431200000,
		Power: 50, ColourCode: 1, Slots: '4', Software: "20261129_nodespot", Package: "MMDVM_nodespot",
	})
	want := "RPTC" + "\x00\x12\xd6\x87" + // ID 1234567, big endian
		"N0CALL  " + // callsign, 8
		"438800000" + "431200000" + // RX, TX
		"50" + "01" + // power, color code
		"0.000000" + "00.000000" + "000" + // latitude, longitude, height
		strings.Repeat(" ", 20) + strings.Repeat(" ", 19) + // location, description
		"4" + strings.Repeat(" ", 124) + // slots, URL
		"20261129_nodespot" + strings.Repeat(" ", 23) + // software
		"MMDVM_nodespot" + strings.Repeat(" ", 26) // package
	if string(got) != want {
		t.Fatalf("RPTC\n got %q\nwant %q", got, want)
	}
	if len(got) != 302 {
		t.Fatalf("length %d", len(got))
	}
}
