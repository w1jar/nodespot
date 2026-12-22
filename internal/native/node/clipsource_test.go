package node

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/prompts"
)

// sourceFrames renders a source.
func sourceFrames(s audio.Source) (out []audio.Frame) {
	var f audio.Frame
	for s.Next(&f) {
		out = append(out, f)
	}
	return out
}

func activeLevel(t *testing.T, fr []audio.Frame) float64 {
	t.Helper()
	db, _, ok := audio.P56Of(fr)
	if !ok {
		t.Fatal("no speech to measure")
	}
	return db
}

func framePeak(fr []audio.Frame) (p int) {
	for i := range fr {
		for _, v := range fr[i] {
			p = max(p, int(v), -int(v))
		}
	}
	return p
}

// treble is the ratio of the first difference's energy to the signal's: it
// grows with the share of high frequencies and does not depend on the level.
func treble(fr []audio.Frame) float64 {
	var d, e, last float64
	for i := range fr {
		for _, s := range fr[i] {
			v := float64(s)
			d += (v - last) * (v - last)
			e += v * v
			last = v
		}
	}
	return d / e
}

// A clip is as loud as the same speech in a long call through the network's
// chain, whatever level it was recorded at, and does not clip.
func TestClipAsLoudAsACall(t *testing.T) {
	clips := map[string][]audio.Frame{
		"not linked": prompts.Compose(prompts.WordNotLinked),
		"unlinked":   prompts.Compose(prompts.WordUnlinked),
		"mode name":  prompts.Compose(prompts.ModePrefix + mode.TGIF),
	}
	for name, fr := range clips {
		for _, flat := range []bool{true, false} {
			for _, recordedDb := range []float64{-6, 0, 10} {
				p := stepParams{flatAudio: flat, modeAGC: true, txAGC: audio.DefaultAGCParams()}
				var call []audio.Frame
				for range 8 {
					call = append(call, fr...)
				}
				chain := &chainSource{src: call, p: p.txAGC, agc: audio.NewAGC()}
				if flat {
					chain.pre = audio.NewPreemphasisNode()
				}
				heard := sourceFrames(chain)
				want := activeLevel(t, heard[len(heard)-3*len(fr):]) // once the AGC has settled

				rec := append([]audio.Frame(nil), fr...)
				for i := range rec {
					audio.ApplyGain(&rec[i], recordedDb)
				}
				out := sourceFrames(newClipSource(&frameSource{f: rec}, p))
				if len(out) != len(fr) {
					t.Fatalf("%s: %d frames in, %d out", name, len(fr), len(out))
				}
				if got := activeLevel(t, out); math.Abs(got-want) > 2 {
					t.Errorf("%s flat=%v recorded %+.0f dB: level %.1f, a call is at %.1f", name, flat, recordedDb, got, want)
				}
				if pk := framePeak(out); pk > 27000 {
					t.Errorf("%s flat=%v recorded %+.0f dB: peak %d", name, flat, recordedDb, pk)
				}
			}
		}
	}
}

func TestClipLevelFollowsTheSettings(t *testing.T) {
	fr := prompts.Compose(prompts.WordNotLinked)
	level := func(p stepParams) float64 {
		return activeLevel(t, sourceFrames(newClipSource(&frameSource{f: fr}, p)))
	}
	agc := func(target, most float64) stepParams {
		return stepParams{modeAGC: true, txAGC: audio.AGCParams{TargetDb: target, MaxGainDb: most}}
	}
	base := level(agc(-22, 18))
	if d := level(agc(-28, 18)) - base; math.Abs(d+6) > 0.5 {
		t.Errorf("a 6 dB lower target changed the level by %.1f dB", d)
	}
	if d := level(agc(-22, 0)) - activeLevel(t, fr); math.Abs(d) > 0.1 {
		t.Errorf("with no gain allowed the level changed by %.1f dB", d)
	}
	if d := level(stepParams{txGainDb: 3}) - level(stepParams{}); math.Abs(d-3) > 0.3 {
		t.Errorf("AGC off: 3 dB of transmit gain changed the level by %.1f dB", d)
	}
	// Silence has no level: it stays silent and does not fail.
	if out := sourceFrames(newClipSource(&frameSource{f: make([]audio.Frame, 5)}, agc(-22, 18))); len(out) != 5 || framePeak(out) != 0 {
		t.Errorf("silence came out as %d frames, peak %d", len(out), framePeak(out))
	}
	// Longer than what is measured: nothing is lost.
	long := make([]audio.Frame, clipMeasure+37)
	for i := range long {
		long[i] = fr[i%len(fr)]
	}
	if out := sourceFrames(newClipSource(&frameSource{f: long}, agc(-22, 18))); len(out) != len(long) {
		t.Errorf("%d frames in, %d out", len(long), len(out))
	}
}

// played runs the rig for d and returns what went to the radio.
func played(g *rig, d time.Duration) []audio.Frame {
	n := len(g.r.Played())
	g.run(d)
	return g.r.Played()[n:]
}

// onAir is the active speech level of a call on the radio with the default levels.
const onAir = float64(TargetToRadioDb - clipBelowTargetDb)

func TestAnnouncementPreemphasis(t *testing.T) {
	air := func(flat bool) []audio.Frame {
		cfg := quietConfig()
		cfg.DialPlan = mode.DialPlan{}
		cfg.Station.Advanced.FlatAudio = bp(flat)
		cfg.Station.Advanced.ModeAGC = nil // on, the default
		cfg.Station.Active = &Selection{Mode: mode.AllStar}
		g := newRig(t, cfg)
		g.run(time.Second)
		if err := g.e.SelectAnnounced(context.Background(), mode.BM, nil); err != nil {
			t.Fatal(err)
		}
		return played(g, 3*time.Second)
	}
	flat, own := air(true), air(false)
	if a, b := treble(flat), treble(own); a < 2*b {
		t.Errorf("treble %.3f with the software pre-emphasis, %.3f without", a, b)
	}
	for _, fr := range [][]audio.Frame{flat, own} {
		if db := activeLevel(t, fr); math.Abs(db-onAir) > 1.5 {
			t.Errorf("announcement at %.1f dBFS, want about %.0f", db, onAir)
		}
	}
}

// The recorded voice ID goes out like the announcements. The Morse ID stays
// at its own level.
func TestVoiceIDLevel(t *testing.T) {
	var pcm []int16
	for _, f := range prompts.Compose(prompts.WordNotLinked) {
		pcm = append(pcm, f[:]...)
	}
	wav := filepath.Join(t.TempDir(), "id.wav")
	if err := os.WriteFile(wav, audio.EncodeWAV(pcm), 0o600); err != nil {
		t.Fatal(err)
	}
	air := func(file string, flat bool) []audio.Frame {
		cfg := quietConfig()
		cfg.Station.ID = IDConfig{VoiceFile: file}
		cfg.Station.Advanced.FlatAudio = bp(flat)
		cfg.Station.Advanced.ModeAGC = nil
		g := newRig(t, cfg)
		g.e.mu.Lock()
		g.e.sx.idT.transmitted(g.now, g.e.params.id) // an ID is owed
		g.e.mu.Unlock()
		return played(g, 75*time.Second) // past the quiet time of the final ID
	}
	flat, own := air(wav, true), air(wav, false)
	if a, b := treble(flat), treble(own); a < 2*b {
		t.Errorf("voice ID: treble %.3f with the software pre-emphasis, %.3f without", a, b)
	}
	for _, fr := range [][]audio.Frame{flat, own} {
		if db := activeLevel(t, fr); math.Abs(db-onAir) > 1.5 {
			t.Errorf("voice ID at %.1f dBFS, want about %.0f", db, onAir)
		}
	}
	if a, b := framePeak(air("", true)), framePeak(air("", false)); a != b || a == 0 {
		t.Errorf("the Morse ID's peak is %d with the software pre-emphasis, %d without", a, b)
	}
}
