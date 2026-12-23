package node

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

func recOp(t *testing.T, e *Engine, action string) DStarRec {
	t.Helper()
	v, err := e.dstarRecOp(json.RawMessage(`{"action":"` + action + `"}`))
	if err != nil {
		t.Fatal(action, err)
	}
	return v.(DStarRec)
}

// A call from the reflector is saved with nobody listening and no chip, the
// frames and their decode, only while the recorder is on.
func TestDStarRecorder(t *testing.T) {
	g, r, _ := dplusRig(t, "OKRW", false)
	if _, err := g.e.dstarRecOp(json.RawMessage(`{"action":"start"}`)); err == nil {
		t.Fatal("recording with no state folder")
	}
	g.e.dstarRec.dir = filepath.Join(t.TempDir(), dstarRecDir)

	r.call('C', 0x0C01, 260)
	time.Sleep(200 * time.Millisecond)
	if st := recOp(t, g.e, "status"); st.On || st.Calls != 0 {
		t.Fatalf("off: %+v", st)
	}
	if st := recOp(t, g.e, "start"); !st.On || st.Until == nil {
		t.Fatalf("start: %+v", st)
	}
	r.call('B', 0x0B01, 260) // another module: not ours
	r.call('C', 0x0C02, 260)
	waitFor(t, func() bool { return recOp(t, g.e, "status").Calls == 1 })
	r.call('C', 0x0C03, 260)
	waitFor(t, func() bool { return recOp(t, g.e, "status").Calls == 2 })
	st := recOp(t, g.e, "stop")
	if st.On || st.Note != "" || len(st.Files) != 4 {
		t.Fatalf("stop: %+v", st)
	}
	var txt, wav string
	for _, n := range st.Files {
		if !strings.Contains(n, "-N0ABC-REF050C") {
			t.Fatalf("name %q", n)
		}
		if strings.HasSuffix(n, ".txt") {
			txt = n
		} else {
			wav = n
		}
	}
	b, err := os.ReadFile(filepath.Join(g.e.dstarRec.dir, txt))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 2+260 || !strings.Contains(lines[0], "N0ABC on REF050 C, 260 frames") {
		t.Fatalf("%d lines, %q", len(lines), lines[0])
	}
	if f := strings.Fields(lines[2]); len(f) != 3 || len(f[2]) != 2*network.DStarFrameLen || !strings.HasPrefix(f[2], "5a") {
		t.Fatalf("frame line %q", lines[2])
	}
	p, err := g.e.dstarRec.read(wav, 0)
	if err != nil || !p.EOF || len(p.Data) != 44+260*320 || binary.LittleEndian.Uint32(p.Data[40:]) != 260*320 {
		t.Fatalf("wav: %v eof %v, %d bytes", err, p.EOF, len(p.Data))
	}
	for _, n := range []string{"../tunes.json", "/etc/passwd", "", dstarRecDir} {
		if _, err := g.e.dstarRec.read(n, 0); err == nil {
			t.Fatalf("read %q", n)
		}
	}
	if st := recOp(t, g.e, "delete"); st.Calls != 0 || st.Bytes != 0 {
		t.Fatalf("delete: %+v", st)
	}
	if dstarStatus(g.e).State != mode.StateConnected {
		t.Fatal("the link was touched")
	}
}

// recFeed gives the recorder n frames of call id from at on.
func recFeed(r *dstarRec, id uint64, at time.Time, n int) time.Time {
	f := make([]byte, network.DStarFrameLen)
	for i := 0; i < n; i++ {
		r.handle(dstarRecEvent{at: at, frame: &network.VoiceFrame{Call: id, Seq: uint32(i), Codec: network.CodecDStar, Data: f}})
		at = at.Add(20 * time.Millisecond)
	}
	return at
}

// A recording of less than 5 seconds is not kept.
func TestDStarRecorderShortCall(t *testing.T) {
	at := time.Now()
	r := newDStarRec(t.TempDir(), slog.New(slog.DiscardHandler))
	if err := r.start(at); err != nil {
		t.Fatal(err)
	}
	for id, want := range []int{0, 1} { // calls of 249 and 250 frames
		at = recFeed(r, uint64(id+1), at, 249+id)
		r.handle(dstarRecEvent{at: at, end: uint64(id + 1)})
		if st := r.status(); st.Calls != want || !st.On || st.Note != "" {
			t.Fatalf("%d frames: %+v", 249+id, st)
		}
	}
}

// The recorder turns itself off at its limits; a call it joined late, one
// whose end never came and an overlong one are saved too.
func TestDStarRecorderLimits(t *testing.T) {
	at := time.Now()
	r := newDStarRec(t.TempDir(), slog.New(slog.DiscardHandler))
	if err := r.start(at); err != nil {
		t.Fatal(err)
	}
	r.handle(dstarRecEvent{at: at, hdr: &network.CallHeader{Call: 1, Src: "N0/../X", Room: "REF050 C"}})
	at = recFeed(r, 1, at, 250)
	r.tick(at.Add(dstarRecIdle + time.Second))
	recFeed(r, 1, at, 5) // late frames of the call that ended: no new call
	if st := r.status(); st.Calls != 1 || !strings.Contains(st.Files[0], "-N0X-REF050C.") {
		t.Fatalf("no end: %+v", st)
	}
	at = recFeed(r, 2, at, int(dstarRecMaxCall/(20*time.Millisecond))+250)
	r.handle(dstarRecEvent{at: at, end: 2})
	if st := r.status(); st.Calls != 3 || !st.On {
		t.Fatalf("overlong: %+v", st)
	}
	r.tick(time.Now().Add(dstarRecMaxTime + time.Minute))
	if st := r.status(); st.On || !strings.Contains(st.Note, "time limit") {
		t.Fatalf("time limit: %+v", st)
	}

	if err := os.WriteFile(filepath.Join(r.dir, "big.wav"), make([]byte, dstarRecMaxSize*8/10-int(r.status().Bytes)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := r.start(at); err != nil {
		t.Fatal(err)
	}
	recFeed(r, 3, at, 14900)
	recFeed(r, 4, at, 300)
	r.stop("")
	st := r.status()
	if st.On || !strings.Contains(st.Note, "full") || st.Bytes > dstarRecMaxSize {
		t.Fatalf("size limit: %+v", st)
	}
	if err := os.WriteFile(filepath.Join(r.dir, "big2.wav"), make([]byte, dstarRecMaxSize/5), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := r.start(at); err == nil {
		t.Fatal("started while full")
	}
}

// What is being recorded when the node stops is saved.
func TestDStarRecorderNodeStop(t *testing.T) {
	r := newDStarRec(t.TempDir(), slog.New(slog.DiscardHandler))
	if err := r.start(time.Now()); err != nil {
		t.Fatal(err)
	}
	recFeed(r, 1, time.Now(), 250)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r.run(ctx)
	if st := r.status(); st.On || st.Calls != 1 {
		t.Fatalf("%+v", st)
	}
}
