package rf

import (
	"bytes"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/dstar"
	imbecodec "github.com/w1jar/nodespot/internal/dv/imbe"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/network/p25"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
)

type lockedBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func imbe(i int) []byte {
	b := make([]byte, p25.IMBELen)
	for j := range b {
		b[j] = byte(i*13 + j)
	}
	return b
}

// An IMBE endpoint (a P25 hat) takes IMBE frames both ways and refuses a
// mode that carries AMBE.
func TestIMBEEndpoint(t *testing.T) {
	h := start(t, 1, Config{Codec: network.CodecIMBE})
	m := h.m[0]
	h.sink.Header(network.CallHeader{Call: 10, Src: "1997", SrcID: 1997, TG: 2002, Slot: 1})
	recv(t, m.hdrs, "SendHeader")
	for i := range 3 {
		h.sink.Voice(network.VoiceFrame{Call: 10, Seq: uint32(i), Codec: network.CodecIMBE, Data: imbe(i)})
	}
	for i := range 3 {
		f := recv(t, m.voice, "SendFrame")
		if f.Codec != network.CodecIMBE || !bytes.Equal(f.Data, imbe(i)) {
			t.Fatalf("RF frame %d: %+v", i, f)
		}
	}
	h.sink.End(10)
	recv(t, m.ends, "EndFrames")
	h.clk.add(DefaultHang)
	h.tick()

	m.header(5, 1998) // not the RF talker: the loop guard stays out of it
	for i := range DefaultPrebuffer {
		m.recv <- mode.FrameEvent{Kind: mode.FrameVoice, Call: 5,
			Frame: network.VoiceFrame{Seq: uint32(i), Codec: network.CodecIMBE, Data: imbe(i)}}
	}
	st := recv(t, h.r.starts, "StartTX")
	for i := range DefaultPrebuffer {
		f := recv(t, h.r.writes, "WriteVoice")
		if f.Call != st.Call || f.Codec != network.CodecIMBE || !bytes.Equal(f.Data, imbe(i)) {
			t.Fatalf("TX frame %d: %+v", i, f)
		}
	}

	am := newFakeMode("AMBE mode")
	if err := h.e.Link(1, am); err == nil {
		t.Error("an AMBE mode was linked to an IMBE radio")
	}
}

func dstarVoice(i int) []byte {
	b := make([]byte, dstar.FrameLen)
	for j := range b {
		b[j] = byte(i*17 + j)
	}
	return b
}

// A D-Star endpoint passes whole D-Star frames (AMBE and slow data) both
// ways, and fills the prebuffer of a call with D-Star frames, not DMR ones.
func TestDStarEndpoint(t *testing.T) {
	h := start(t, 1, Config{Codec: network.CodecDStar})
	m := h.m[0]
	h.sink.Header(network.CallHeader{Call: 10, Src: "N0CALL", Slot: 1})
	recv(t, m.hdrs, "SendHeader")
	for i := range 3 {
		h.sink.Voice(network.VoiceFrame{Call: 10, Seq: uint32(i), Codec: network.CodecDStar, Data: dstarVoice(i)})
	}
	for i := range 3 {
		f := recv(t, m.voice, "SendFrame")
		if f.Codec != network.CodecDStar || !bytes.Equal(f.Data, dstarVoice(i)) {
			t.Fatalf("RF frame %d: %+v", i, f)
		}
	}
	h.sink.End(10)
	recv(t, m.ends, "EndFrames")
	h.clk.add(DefaultHang)
	h.tick()

	m.recv <- mode.FrameEvent{Kind: mode.FrameHeader, Call: 5, Header: network.CallHeader{Call: 5, Src: "N1CALL"}}
	for i := range DefaultPrebuffer {
		m.recv <- mode.FrameEvent{Kind: mode.FrameVoice, Call: 5,
			Frame: network.VoiceFrame{Seq: uint32(i), Codec: network.CodecDStar, Data: dstarVoice(i)}}
	}
	st := recv(t, h.r.starts, "StartTX")
	for i := range DefaultPrebuffer {
		f := recv(t, h.r.writes, "WriteVoice")
		if f.Call != st.Call || f.Codec != network.CodecDStar || !bytes.Equal(f.Data, dstarVoice(i)) {
			t.Fatalf("TX frame %d: %+v", i, f)
		}
	}
}

// A network frame of the other codec is dropped, and said so once per call.
func TestForeignCodecDropped(t *testing.T) {
	var lb lockedBuf
	log := slog.New(slog.NewTextHandler(io.Writer(&lb), nil))
	h := start(t, 1, Config{Logger: log})
	m := h.m[0]
	m.header(5, 1997)
	for i := range 4 {
		m.recv <- mode.FrameEvent{Kind: mode.FrameVoice, Call: 5,
			Frame: network.VoiceFrame{Seq: uint32(i), Codec: network.CodecIMBE, Data: imbe(i)}}
	}
	h.sync()
	none(t, h.r.starts, "StartTX for foreign frames")
	if n := strings.Count(lb.String(), "network voice frame dropped"); n != 1 {
		t.Errorf("drop logged %d times, want once:\n%s", n, lb.String())
	}
	// AMBE frames of the same call still count.
	for i := range DefaultPrebuffer {
		m.frame(5, i)
	}
	recv(t, h.r.starts, "StartTX")
}

// On a P25 hat the calls of the P25 mode are tapped and leveled as IMBE frames;
// those of a Bridge (every other mode there), which the node encoded itself
// after its AGC, are neither, whatever mode it bridges.
func TestIMBECallsTappedAndLeveled(t *testing.T) {
	h := start(t, 1, Config{Codec: network.CodecIMBE})
	m := h.m[0]
	m.name = mode.P25
	taps := make(chan NetTapEvent, 100)
	h.e.SetNetTap(func(ev NetTapEvent) { taps <- ev })
	f := &fakeHold{known: true, knownD: -13, limit: true, poll: FollowPoll{Have: true, Db: -13}}
	h.e.SetLevelFollow(f.hold())
	speech := []byte{0x31, 0xF0, 0x3C, 0x55, 0x12, 0x9A, 0x77, 0x20, 0x41, 0x0B, 0x02}
	lv, ok := imbecodec.GainLevel([p25.IMBELen]byte(speech))
	if !ok || lv <= dmr.SpeechFloorDb {
		t.Fatalf("the test frame reads %.1f dB (%v): not speech", lv, ok)
	}
	m.header(5, 1997)
	for i, d := range [][]byte{p25.IMBESilence[:], speech, speech, speech, speech} {
		m.recv <- mode.FrameEvent{Kind: mode.FrameVoice, Call: 5,
			Frame: network.VoiceFrame{Seq: uint32(i), Codec: network.CodecIMBE, Data: d}}
	}
	for range 4 { // the leading silence is dropped, as on every leveled call
		if w := recv(t, h.r.writes, "WriteVoice"); w.GainDb > -13 || !bytes.Equal(w.Data, speech) {
			t.Fatalf("frame written %+v, want the speech at -13 dB or less", w)
		}
	}
	for i := range 5 {
		ev := recv(t, taps, "tap")
		if ev.Codec != network.CodecIMBE || ev.Mode != mode.P25 || ev.SrcID != 1997 || i > 0 && !bytes.Equal(ev.IMBE[:], speech) {
			t.Fatalf("tap %d: %+v", i, ev)
		}
	}
	for _, n := range []string{mode.YSF, mode.BM, mode.P25} {
		if netTapped(NewBridge(BridgeConfig{Mode: modetest.New(n), Air: HatAir{Codec: network.CodecIMBE}, Slot: 1}), network.CallHeader{}) {
			t.Errorf("a bridged %s call is tapped", n)
		}
	}
}
