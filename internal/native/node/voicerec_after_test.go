package node

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/dv/vocoder/ambe3000/emu"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// shariEngine is a node with an analog radio on this machine's encoders at
// ports: it has one call at a time and uses the first.
func shariEngine(t *testing.T, ports ...int) *Engine {
	t.Helper()
	file := filepath.Join(t.TempDir(), "settings.json")
	saveLocal(t, file, ports...)
	cfg := quietConfig()
	cfg.Station.Radio = RadioConfig{Preset: string(radio.PresetSHARIUSB)}
	iface, _ := radio.Resolve(radio.PresetSHARIUSB, radio.Overrides{}, false)
	e, err := New(cfg, Options{Radio: radio.NewFake(), RadioInfo: radio.Info{Interface: iface}, Now: time.Now, AMBESettings: file,
		Build: func(string, mode.Env, mode.Settings) (mode.Mode, error) { return nil, os.ErrNotExist }})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	waitEncoders(t, e)
	return e
}

// recordCalls records n frames coded on e, and gives the frames.
func recordCalls(t *testing.T, e *Engine, n int) (frames [][vocoder.AMBEBytes]byte) {
	t.Helper()
	r := e.voiceRec
	r.mu.Lock()
	r.dir = t.TempDir()
	r.mu.Unlock()
	if err := r.start(time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	for i := range n {
		frames = append(frames, codeFrame(t, e, i))
	}
	hatWait(t, "the frames", func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		return r.talks["encode0"] != nil && r.talks["encode0"].frames == n
	})
	return frames
}

func codeFrame(t *testing.T, e *Engine, i int) [vocoder.AMBEBytes]byte {
	t.Helper()
	pcm := [vocoder.PCMSamples]int16{0: int16(100 * (i + 1)), 80: int16(-7 * i)}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	f, err := e.vocoderFor(0).Encode(ctx, &pcm)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// afterFiles is the text and the sound of the one "after" recording.
func afterFiles(t *testing.T, r *voiceRec) (txt string, wav []byte) {
	t.Helper()
	for _, n := range r.status().Files {
		if p, err := r.read(n, 0); err != nil {
			t.Fatal(err)
		} else if strings.HasSuffix(n, "-after.txt") {
			txt = string(p.Data)
		} else if strings.HasSuffix(n, "-after.wav") {
			wav = p.Data
		}
	}
	if txt == "" || wav == nil {
		t.Fatalf("no after files in %v", r.status().Files)
	}
	return txt, wav
}

func checkAfter(t *testing.T, r *voiceRec, frames [][vocoder.AMBEBytes]byte) {
	t.Helper()
	txt, wav := afterFiles(t, r)
	if !strings.Contains(txt, "decoded afterwards by a stick, AMBE3000R") || strings.Count(txt, " ok ") != len(frames) {
		t.Errorf("after.txt:\n%s", txt)
	}
	if len(wav) != 44+320*len(frames) {
		t.Fatalf("after.wav is %d bytes", len(wav))
	}
	for i, f := range frames {
		want := emu.PCMFor(dmr.AMBE(f))
		for k, s := range want {
			if got := int16(binary.LittleEndian.Uint16(wav[44+320*i+2*k:])); got != s {
				t.Fatalf("frame %d sample %d is %d, want %d", i, k, got, s)
			}
		}
	}
}

// What the node sent is decoded on the encoder the node does not use.
func TestVoiceRecorderAfterOnSpareEncoder(t *testing.T) {
	t.Parallel()
	used, p1 := serveChip(t)
	spare, p2 := serveChip(t)
	e := shariEngine(t, p1, p2)
	frames := recordCalls(t, e, 30)
	e.voiceRec.stop("")
	if n := e.voiceRec.status().Pending; n != 1 {
		t.Fatalf("%d pending", n)
	}
	hatWait(t, "the sound after coding", func() bool { return e.voiceRec.status().Pending == 0 })
	checkAfter(t, e.voiceRec, frames)
	if e.spareVocoder() == "" || used.Encodes.Load() < 30 || used.Decodes.Load() > recAfterWarm || spare.Decodes.Load() < 30+recAfterWarm {
		t.Errorf("decodes: %d on the node's encoder, %d on the spare", used.Decodes.Load(), spare.Decodes.Load())
	}

	// The next one finds the spare still open.
	resets, own := spare.Resets.Load(), used.Decodes.Load()
	frames = recordCalls(t, e, 20)
	e.voiceRec.stop("")
	hatWait(t, "the second recording", func() bool { return e.voiceRec.status().Pending == 0 })
	checkAfter(t, e.voiceRec, frames)
	if spare.Resets.Load() != resets || used.Decodes.Load() != own {
		t.Errorf("the spare was opened again (%d resets, were %d), or not used", spare.Resets.Load(), resets)
	}
}

// With no other encoder the node's own decodes it, and leaves it to a call
// that begins meanwhile.
func TestVoiceRecorderAfterYieldsToACall(t *testing.T) {
	t.Parallel()
	chip, port := serveChip(t)
	e := shariEngine(t, port)
	frames := recordCalls(t, e, 60)
	e.voiceRec.stop("")
	chip.Delay.Store(int64(10 * time.Millisecond))
	hatWait(t, "the decoding to begin", func() bool { return chip.Decodes.Load() > 10 })
	codeFrame(t, e, 0)
	time.Sleep(50 * time.Millisecond) // a frame under way
	n := chip.Decodes.Load()
	if n >= 60 {
		t.Skip("too slow a machine: all was decoded before the call")
	}
	for range 10 {
		codeFrame(t, e, 0)
		time.Sleep(20 * time.Millisecond)
	}
	if got := chip.Decodes.Load(); got != n {
		t.Errorf("%d frames decoded during a call", got-n)
	}
	hatWait(t, "the sound after coding", func() bool { return e.voiceRec.status().Pending == 0 })
	checkAfter(t, e.voiceRec, frames)
}

// A spare encoder that does not answer leaves it to the node's own; a vocoder
// that decodes nothing ends it with a note.
func TestVoiceRecorderAfterWithoutDecoder(t *testing.T) {
	t.Parallel()
	_, p1 := serveChip(t)
	dead, p2 := serveChip(t)
	e := shariEngine(t, p1, p2)
	dead.Silent.Store(true)
	frames := recordCalls(t, e, 15)
	e.voiceRec.stop("")
	hatWait(t, "the sound after coding", func() bool { return e.voiceRec.status().Pending == 0 })
	checkAfter(t, e.voiceRec, frames)

	e2, _ := hatMeterEngine(t, &toneAMBE{err: errors.New("no")}, nil)
	r := e2.voiceRec
	r.mu.Lock()
	r.todo = []*voiceRecJob{{start: time.Now(), frames: make([][vocoder.AMBEBytes]byte, 20)}}
	r.offAt = time.Now()
	r.mu.Unlock()
	hatWait(t, "the end", func() bool { return r.status().Pending == 0 })
	if st := r.status(); st.Note == "" {
		t.Errorf("no note: %+v", st)
	}
}

// What waits too long after the recorder is off is given up, and Delete
// drops it.
func TestVoiceRecorderAfterGivenUp(t *testing.T) {
	t.Parallel()
	now := time.Now()
	r := &voiceRec{todo: []*voiceRecJob{{}}, offAt: now}
	if r.job(now.Add(recAfterGiveUp/2)) == nil {
		t.Error("given up too early")
	}
	r.on.Store(true)
	if r.job(now.Add(2*recAfterGiveUp)) == nil {
		t.Error("given up while recording")
	}
	r.on.Store(false)
	if r.job(now.Add(2*recAfterGiveUp)) != nil || len(r.todo) != 0 || r.note == "" {
		t.Errorf("not given up: %+v", r.todo)
	}
	j := &voiceRecJob{}
	r.todo = []*voiceRecJob{j}
	if err := r.remove(); err != nil {
		t.Fatal(err)
	}
	r.decoded(j, &voiceRecTalk{}) // came too late: nothing is saved
	if r.wanted(j) || r.size != 0 {
		t.Error("still wanted")
	}
}
