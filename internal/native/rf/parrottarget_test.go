package rf

import (
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// tgtMode is a reflector mode linked to a target with a name.
type tgtMode struct {
	*fakeMode
	tgt *mode.Target
}

func (m *tgtMode) Status() mode.Status { return mode.Status{Mode: m.name, Target: m.tgt} }

func TestIsParrotTarget(t *testing.T) {
	cases := []struct {
		mode string
		t    *mode.Target
		want bool
	}{
		{"ysf", &mode.Target{ID: "12345", Name: "YSF Parrot"}, true},
		{"m17", &mode.Target{ID: "M17-123", Name: "the PARROT"}, true},
		{"ysf", &mode.Target{ID: "22022"}, true},
		{"ysf", &mode.Target{ID: "22022", Name: "Test"}, true},
		{"ysf", &mode.Target{ID: "22022#5"}, true},
		{"nxdn", &mode.Target{ID: "10"}, true},
		{"p25", &mode.Target{ID: "10"}, true},
		{"ysf", &mode.Target{ID: "10"}, false},
		{"nxdn", &mode.Target{ID: "100"}, false},
		{"ysf", &mode.Target{ID: "12345", Name: "America-Link"}, false},
		{"ysf", nil, false},
	}
	for _, c := range cases {
		if got := IsParrotTarget(c.mode, c.t); got != c.want {
			t.Errorf("%s %+v: %v", c.mode, c.t, got)
		}
	}
}

// A reply from a parrot target carries the radio's own ID and is passed to
// the radio right after the RF call; the same reply from a normal target
// is dropped, and the radio's next call is not taken for our own.
func TestReflectorParrotReplyPassesLoopGuard(t *testing.T) {
	cases := []struct {
		name, ref, tname string
		parrot           bool
	}{
		{"ysf", "12345", "Parrot", true},
		{"ysf", "22022", "", true},
		{"nxdn", "10", "", true},
		{"p25", "10", "", true},
		{"ysf", "12345", "America-Link", false},
		{"nxdn", "20", "", false},
	}
	for _, c := range cases {
		t.Run(c.name+"/"+c.ref+c.tname, func(t *testing.T) {
			h := start(t, 1, Config{})
			n := h.e.Slots()[0]
			m := &tgtMode{fakeMode: newFakeMode(c.name), tgt: &mode.Target{ID: c.ref, Name: c.tname}}
			r := NewReflector(ReflectorConfig{Mode: m, Slot: n,
				Link: func(string) error { return nil }, Unlink: func() error { return nil },
				IDOf: func(string) uint32 { return src }, StationID: 1})
			if err := h.e.Link(n, nil); err != nil {
				t.Fatal(err)
			}
			recv(t, h.m[0].frames, "SetFrames")
			if err := h.e.Link(n, r); err != nil {
				t.Fatal(err)
			}
			recv(t, m.frames, "SetFrames")
			h.rfHeader(10, n, src)
			recv(t, m.hdrs, "SendHeader")
			h.sink.End(10)
			recv(t, m.ends, "EndFrames")
			h.sync()
			h.clk.add(time.Second)
			h.tick()
			m.recv <- mode.FrameEvent{Kind: mode.FrameHeader, Call: 6, Header: network.CallHeader{Call: 6, Src: "N0CALL"}}
			for i := range 3 {
				m.recv <- mode.FrameEvent{Kind: mode.FrameVoice, Call: 6,
					Frame: network.VoiceFrame{Codec: network.CodecAMBE, Data: ambe(i)}}
			}
			m.end(6)
			h.sync()
			if !c.parrot {
				time.Sleep(50 * time.Millisecond)
				h.sync()
				none(t, h.r.starts, "StartTX of a looped call")
				if s := h.status(n); s.Loops != 1 {
					t.Errorf("status %+v", s)
				}
				return
			}
			recv(t, h.r.starts, "StartTX of the parrot reply")
			recv(t, h.r.ends, "EndTX")
			h.sync()
			if s := h.status(n); s.Loops != 0 {
				t.Errorf("status %+v", s)
			}
			h.clk.add(600 * time.Millisecond)
			h.tick()
			h.rfHeader(11, n, src)
			recv(t, m.hdrs, "SendHeader after the reply")
			if s := h.status(n); s.Loops != 0 {
				t.Errorf("status %+v", s)
			}
		})
	}
}
