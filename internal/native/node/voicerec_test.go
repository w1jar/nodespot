package node

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// orderAMBE is toneAMBE that notes the frames it decodes, in order.
type orderAMBE struct {
	toneAMBE
	omu  sync.Mutex
	seen []int
}

func (v *orderAMBE) Decode(ctx context.Context, b [vocoder.AMBEBytes]byte) ([vocoder.PCMSamples]int16, error) {
	if b[0] == 40 { // not the probe's silence
		v.omu.Lock()
		v.seen = append(v.seen, int(b[1])<<8|int(b[2]))
		v.omu.Unlock()
	}
	return v.toneAMBE.Decode(ctx, b)
}

// A hat radio that talks to AllStar: each frame is decoded once, in order, as
// a decoder needs it, and the check of the radio's level still has its result.
func TestHatBridgedCallDecodedOnceAndMeasured(t *testing.T) {
	t.Parallel()
	cfg := quietConfig()
	cfg.Modes[mode.AllStar] = mode.Settings{}
	mc := &MMDVMConfig{RXFreqHz: 441000000, LevelerOn: bp(false)}
	cfg.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: mc}
	iface, _ := radio.Resolve(radio.PresetMMDVM, radio.Overrides{}, false)
	r, voc := &tapRF{slotRF: slotRF{slots: []int{2}}}, &orderAMBE{}
	e, err := New(cfg, Options{Radio: radio.NewFake(), RadioInfo: radio.Info{Interface: iface},
		Modem: &testModem{st: radio.ModemStatus{Open: true}}, ModemConfig: mc.ResolvedFor(cfg.Station), RF: r, Now: time.Now, AMBE: voc,
		Build: func(n string, _ mode.Env, _ mode.Settings) (mode.Mode, error) { return modetest.New(n), nil }})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	if err := e.Select(context.Background(), mode.AllStar, &mode.Target{ID: "2000"}); err != nil {
		t.Fatal(err)
	}
	fm := r.at(2)
	fm.SetFrames(true)
	defer fm.SetFrames(false)
	if err := fm.SendHeader(network.CallHeader{Call: 1, SrcID: 1234567, TG: 2000, Slot: 2}); err != nil {
		t.Fatal(err)
	}
	const n = 130
	for i := range n {
		_ = fm.SendFrame(network.VoiceFrame{Call: 1, Codec: network.CodecAMBE, Data: []byte{40, byte(i >> 8), byte(i), 0, 0, 0, 0}})
	}
	_ = fm.EndFrames()
	hatWait(t, "a result", func() bool { return hatHistoryLen(e) == 1 })
	if h := e.HatLevelNow().History[0]; h.Verdict != HatHot {
		t.Errorf("result %+v", h)
	}
	voc.omu.Lock()
	defer voc.omu.Unlock()
	if len(voc.seen) != n {
		t.Fatalf("%d decodes of %d frames", len(voc.seen), n)
	}
	for i, k := range voc.seen {
		if i != k {
			t.Fatalf("decode %d is of frame %d", i, k)
		}
	}
}

func TestVoiceRecorder(t *testing.T) {
	t.Parallel()
	state := t.TempDir()
	r := newVoiceRec(state, slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); r.run(ctx) }()
	defer func() { cancel(); <-done }()

	f := audio.Frame{0: 1000}
	r.sound(recMic, 0, &f) // off: nothing
	if err := r.start(time.Now(), map[string]any{"plFilter": true}); err != nil {
		t.Fatal(err)
	}
	for range 10 {
		r.sound(recMic, 0, &f)
		r.coded(recEncode, 2, &f, [7]byte{1, 2, 3, 4, 5, 6, 0x80}, true, 1500*time.Microsecond)
	}
	r.coded(recEncode, 2, &f, vocoder.SilenceAMBE, false, 60*time.Millisecond)
	hatWait(t, "the recordings", func() bool { return r.status().Calls == 2 }) // after a second of quiet
	st := r.status()
	if !st.On || st.Until == nil || len(st.Files) != 5 || st.Bytes == 0 {
		t.Fatalf("status %+v", st)
	}
	read := func(part string) string {
		for _, n := range st.Files {
			if strings.HasSuffix(n, part) {
				p, err := r.read(n, 0)
				if err != nil || !p.EOF {
					t.Fatalf("%s: %v %v", n, err, p.EOF)
				}
				return string(p.Data)
			}
		}
		t.Fatalf("no %s in %v", part, st.Files)
		return ""
	}
	if s := read("-ts2-encode.txt"); strings.Count(s, " 1.5 ok 01020304050680 ") != 10 || strings.Count(s, " 60.0 FAILED ") != 1 {
		t.Errorf("encode:\n%s", s)
	}
	if got, want := len(read("-ts2-encode.wav")), 44+11*320; got != want {
		t.Errorf("encode.wav is %d bytes, want %d", got, want)
	}
	if s := read("-mic.txt"); strings.Count(s, " ok - ") != 10 {
		t.Errorf("mic:\n%s", s)
	}
	var settings map[string]any
	if err := json.Unmarshal([]byte(read("-settings.json")), &settings); err != nil || settings["plFilter"] != true {
		t.Errorf("settings %v %v", settings, err)
	}
	if _, err := r.read("../"+filepath.Base(state), 0); err == nil {
		t.Error("read a path outside the folder")
	}

	// A transmission under way is saved by Stop; the limit stops it too.
	r.sound(recMic, 0, &f)
	hatWait(t, "the frame", func() bool { r.mu.Lock(); defer r.mu.Unlock(); return len(r.talks) == 1 })
	r.stop("")
	if st = r.status(); st.On || st.Calls != 3 {
		t.Fatalf("after stop: %+v", st)
	}
	if err := r.start(time.Now().Add(-voiceRecMaxTime), nil); err != nil {
		t.Fatal(err)
	}
	hatWait(t, "the time limit", func() bool { st := r.status(); return !st.On && st.Note != "" })
	if err := r.remove(); err != nil {
		t.Fatal(err)
	}
	if es, _ := os.ReadDir(filepath.Join(state, voiceRecDir)); len(es) != 0 {
		t.Errorf("%d files left", len(es))
	}
}

// The settings beside the recordings carry what shapes the sound.
func TestVoiceRecorderSettings(t *testing.T) {
	t.Parallel()
	e, _ := hatMeterEngine(t, &toneAMBE{}, nil)
	b, err := json.Marshal(e.voiceRecSettings())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"preset":"mmdvm"`, `"plFilter"`, `"vocoder"`, `"rxAGC"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("no %s in %s", want, b)
		}
	}
}

// A K4H818's filters are its own, not those saved for an SA818.
func TestVoiceRecorderK4H818Filters(t *testing.T) {
	t.Parallel()
	e, _ := hatMeterEngine(t, &toneAMBE{}, nil)
	e.mu.Lock()
	e.info.Interface.K4H818 = true
	e.cfg.Station.Radio.K4H818 = &K4H818Config{RxMHz: 446.5, TxMHz: 446.5, Filters: &K4H818Filters{VoiceHighPass: bp(false)}}
	e.mu.Unlock()
	b, err := json.Marshal(e.voiceRecSettings())
	if err != nil || !strings.Contains(string(b), `"voiceHighPass":false`) {
		t.Errorf("%v %s", err, b)
	}
}
