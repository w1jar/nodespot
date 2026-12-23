package mmdvm_test

import (
	"sync"
	"testing"

	air "github.com/w1jar/nodespot/internal/dv/nxdn"
	"github.com/w1jar/nodespot/internal/dv/p25air"
	"github.com/w1jar/nodespot/internal/dv/ysf"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm"
	"github.com/w1jar/nodespot/internal/native/radio/mmdvm/fake"
)

// The RX monitor gets one RXBurst per received air frame in the hat modes,
// with the errors of its voice and the bits they are out of, whether or not
// the frame is in a call, and RXLost when the modem loses the signal.
func TestHatRXMonitor(t *testing.T) {
	flip := func(fr []byte, bits ...int) []byte {
		out := append([]byte(nil), fr...)
		for _, i := range bits {
			out[i/8] ^= 0x80 >> (i % 8)
		}
		return out
	}
	var f [4][7]byte
	for i := range f {
		copy(f[i][:], ambeN(i))
	}
	l3 := air.NewVCall(1997, 2002, true)
	nxdnVoice := mmdvm.PayloadToRF(air.BuildVoice(l3, 0, 1, f))
	nac := uint16(mmdvm.DefaultP25NAC)
	ldu1 := p25air.EncodeLDU(nac, p25air.DUIDLDU1, p25Voice(0), p25LC(1234567, 2002, false), [2]byte{})
	ldu2 := p25air.EncodeLDU(nac, p25air.DUIDLDU2, p25Voice(9), make([]byte, p25air.ESLen), [2]byte{})
	otherNAC := p25air.EncodeLDU(0x123, p25air.DUIDLDU1, p25Voice(0), p25LC(7, 8, false), [2]byte{})

	type want struct {
		voice bool
		bits  int
		errs  bool // some
	}
	for _, tc := range []struct {
		name   string
		mode   byte
		inject func(m *fake.Modem, fr []byte) error
		frames [][]byte
		want   []want
	}{
		{"YSF", mmdvm.ModeYSF, (*fake.Modem).InjectYSF,
			[][]byte{ysfHeader(ysf.FIHeader, "N0CALL"), ysfDN(0, 0), ysfFlip(ysfDN(1, 5), 37), ysfVD1(2, 10), ysfVW(3), ysfHeader(ysf.FITerminator, "N0CALL")},
			[]want{{}, {true, 405, false}, {true, 405, true}, {true, 235, false}, {true, 685, false}, {}}},
		{"NXDN", mmdvm.ModeNXDN, (*fake.Modem).InjectNXDN,
			[][]byte{
				mmdvm.PayloadToRF(air.BuildHeader(l3, 0)), nxdnVoice,
				flip(nxdnVoice, air.FACCH1Offset1, air.FACCH1Offset2),
				mmdvm.PayloadToRF(stolenVoice(l3, 0, f)),
				flip(nxdnVoice, 0), // the sync word is wrong: not decoded, not reported
				mmdvm.PayloadToRF(air.BuildHeader(l3.TxRel(), 0)),
			},
			[]want{{}, {true, 188, false}, {true, 188, true}, {true, 94, false}, {}}},
		{"P25", mmdvm.ModeP25, (*fake.Modem).InjectP25,
			// an LDU2 on its own opens no call but is counted; another
			// system's frame is not
			[][]byte{ldu2, otherNAC, ldu1, ldu2, p25air.EncodeTDU(nac)},
			[]want{{true, 1233, false}, {true, 1233, false}, {true, 1233, false}, {}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			var bursts []mmdvm.RXEvent
			lost := 0
			h, _ := hatStartWith(t, tc.mode, true, func(s *mmdvm.Settings) {
				s.P25NAC = nac
				s.RXMonitor = func(e mmdvm.RXEvent) {
					mu.Lock()
					defer mu.Unlock()
					switch e.Kind {
					case mmdvm.RXBurst:
						bursts = append(bursts, e)
					case mmdvm.RXLost:
						lost++
					}
				}
			})
			for _, fr := range tc.frames {
				if err := tc.inject(h.m, fr); err != nil {
					t.Fatal(err)
				}
			}
			if err := h.m.InjectHatLost(tc.mode); err != nil {
				t.Fatal(err)
			}
			h.waitModem(func(fake.State) bool { mu.Lock(); defer mu.Unlock(); return lost == 1 })
			mu.Lock()
			defer mu.Unlock()
			if len(bursts) != len(tc.want) {
				t.Fatalf("%d bursts, want %d: %+v", len(bursts), len(tc.want), bursts)
			}
			for i, w := range tc.want {
				b := bursts[i]
				if b.Voice != w.voice || b.FECBits != w.bits || (b.FECErrors > 0) != w.errs || b.Time.IsZero() {
					t.Errorf("burst %d: %+v, want %+v", i, b, w)
				}
			}
		})
	}
}
