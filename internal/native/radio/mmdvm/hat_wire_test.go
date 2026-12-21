package mmdvm_test

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"os"
	"strings"
	"testing"

	"github.com/w1jar/nodespot/internal/dv/network"
	air "github.com/w1jar/nodespot/internal/dv/nxdn"
	"github.com/w1jar/nodespot/internal/dv/ysf"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm/fake"
)

// These tests put literal serial bytes on the fake modem's wire, laid out
// as MMDVM_HS sends them (CYSFRX, CNXDNRX, CP25RX): E0, length, command, a
// byte that is 1 on the frame the sync was found in and 0 after, the air
// frame, and the two RSSI bytes when the firmware is built with
// SEND_RSSI_DATA. Nothing here goes through the fake modem's own framing.

var rssi = []byte{0x01, 0x5E}

func wire(head []byte, frame []byte, tail []byte) []byte {
	return append(append(append([]byte(nil), head...), frame...), tail...)
}

// mmdvmhostVector reads one frame of internal/dv/p25air/testdata/mmdvmhost.txt,
// which MMDVMHost's own P25 code wrote (see the README there).
func mmdvmhostVector(t *testing.T, name string) []byte {
	t.Helper()
	f, err := os.Open("../../../dv/p25air/testdata/mmdvmhost.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		if v := strings.Fields(sc.Text()); len(v) == 2 && v[0] == name {
			b, err := hex.DecodeString(v[1])
			if err != nil {
				t.Fatal(err)
			}
			return b
		}
	}
	t.Fatalf("no %s vector", name)
	return nil
}

func TestHatRXWireYSF(t *testing.T) {
	for _, withRSSI := range []bool{false, true} {
		t.Run(map[bool]string{false: "plain", true: "rssi"}[withRSSI], func(t *testing.T) {
			h, _ := hatStart(t, mmdvm.ModeYSF, true)
			head, tail := []byte{0xE0, 0x7C, 0x20}, []byte(nil)
			if withRSSI {
				head, tail = []byte{0xE0, 0x7E, 0x20}, rssi
			}
			for i, fr := range [][]byte{ysfHeader(ysf.FIHeader, "N0CALL    "), ysfDN(0, 0), ysfDN(1, 5)} {
				lead := byte(0)
				if i == 0 {
					lead = 1
				}
				if err := h.m.Inject(wire(append(head, lead), fr, tail)); err != nil {
					t.Fatal(err)
				}
			}
			if err := h.m.Inject([]byte{0xE0, 0x03, 0x21}); err != nil { // YSF lost
				t.Fatal(err)
			}
			if hd := h.s.expect(t, h.ctx, "header"); hd.h.Src != "N0CALL" {
				t.Errorf("source %q", hd.h.Src)
			}
			for i := 0; i < 10; i++ {
				if e := h.s.expect(t, h.ctx, "voice"); !bytes.Equal(e.f.Data, ambeN(i)) {
					t.Fatalf("voice %d: % X", i, e.f.Data)
				}
			}
			h.s.expect(t, h.ctx, "end")
		})
	}
}

func TestHatRXWireNXDN(t *testing.T) {
	l3 := air.NewVCall(1997, 2002, true)
	var f [4][7]byte
	for i := range f {
		copy(f[i][:], ambeN(i))
	}
	for _, withRSSI := range []bool{false, true} {
		t.Run(map[bool]string{false: "plain", true: "rssi"}[withRSSI], func(t *testing.T) {
			h, _ := hatStart(t, mmdvm.ModeNXDN, true)
			head, tail := []byte{0xE0, 0x34, 0x40}, []byte(nil)
			if withRSSI {
				head, tail = []byte{0xE0, 0x36, 0x40}, rssi
			}
			for i, p := range [][air.PayloadLen]byte{air.BuildHeader(l3, 0), air.BuildVoice(l3, 0, 0, f)} {
				lead := byte(0)
				if i == 0 {
					lead = 1
				}
				if err := h.m.Inject(wire(append(head, lead), mmdvm.PayloadToRF(p), tail)); err != nil {
					t.Fatal(err)
				}
			}
			if err := h.m.Inject([]byte{0xE0, 0x03, 0x41}); err != nil { // NXDN lost
				t.Fatal(err)
			}
			if hd := h.s.expect(t, h.ctx, "header"); hd.h.SrcID != 1997 || hd.h.TG != 2002 {
				t.Errorf("header %+v", hd.h)
			}
			for i := 0; i < 4; i++ {
				if e := h.s.expect(t, h.ctx, "voice"); !bytes.Equal(e.f.Data, f[i][:]) {
					t.Fatalf("voice %d: % X", i, e.f.Data)
				}
			}
			h.s.expect(t, h.ctx, "end")
		})
	}
}

// The P25 frames are MMDVMHost's own (NAC 0x293, unit 1234567 to talkgroup
// 2002, IMBE frames imbeN(0) to imbeN(17)), not NodeSpot's encoder output.
func TestHatRXWireP25(t *testing.T) {
	ldu1, ldu2 := mmdvmhostVector(t, "ldu1"), mmdvmhostVector(t, "ldu2")
	if len(ldu1) != 216 || len(ldu2) != 216 {
		t.Fatalf("vector lengths %d %d", len(ldu1), len(ldu2))
	}
	for _, withRSSI := range []bool{false, true} {
		t.Run(map[bool]string{false: "plain", true: "rssi"}[withRSSI], func(t *testing.T) {
			h, _ := hatStart(t, mmdvm.ModeP25, true)
			head, tail := []byte{0xE0, 0xDC, 0x31}, []byte(nil)
			if withRSSI {
				head, tail = []byte{0xE0, 0xDE, 0x31}, rssi
			}
			if err := h.m.Inject(wire(append(head, 1), ldu1, tail)); err != nil {
				t.Fatal(err)
			}
			if err := h.m.Inject(wire(append(head, 0), ldu2, tail)); err != nil {
				t.Fatal(err)
			}
			if err := h.m.Inject([]byte{0xE0, 0x03, 0x32}); err != nil { // P25 lost
				t.Fatal(err)
			}
			hd := h.s.expect(t, h.ctx, "header")
			if hd.h.SrcID != 1234567 || hd.h.TG != 2002 || hd.h.Private {
				t.Errorf("header %+v", hd.h)
			}
			for i := 0; i < 18; i++ {
				e := h.s.expect(t, h.ctx, "voice")
				if e.f.Codec != network.CodecIMBE || !bytes.Equal(e.f.Data, imbeN(i)) {
					t.Fatalf("voice %d: % X", i, e.f.Data)
				}
			}
			h.s.expect(t, h.ctx, "end")
		})
	}
}

// What the hats send carries MMDVMHost's leading 0 in front of the air
// frame, and the length MMDVM_HS checks.
func TestHatTXWire(t *testing.T) {
	h, _ := hatStart(t, mmdvm.ModeYSF, false)
	if err := h.d.StartTX(network.CallHeader{Call: 1, Slot: 2, Src: "N0CALL"}); err != nil {
		t.Fatal(err)
	}
	if err := h.d.EndTX(2); err != nil {
		t.Fatal(err)
	}
	h.waitModem(func(fake.State) bool { return len(h.m.HatSent(mmdvm.CmdYSFData)) >= 2 })
	n := 0
	for _, c := range h.m.Commands() {
		if c.Cmd != 0x20 {
			continue
		}
		n++
		if len(c.Payload) != 121 || c.Payload[0] != 0 || !bytes.Equal(c.Payload[1:6], ysf.Sync[:]) {
			t.Errorf("YSF frame: %d bytes, starting % X", len(c.Payload), c.Payload[:min(6, len(c.Payload))])
		}
	}
	if n < 2 {
		t.Errorf("%d YSF frames on the wire", n)
	}
}
