package rf

import (
	"bytes"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/w1jar/nodespot/internal/dv/dstar"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/network/p25"
	"github.com/w1jar/nodespot/internal/native/mode"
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
