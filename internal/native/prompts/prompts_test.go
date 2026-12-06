package prompts

import (
	"encoding/binary"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
)

func useDir(t *testing.T) string {
	t.Helper()
	old := Dir
	Dir = t.TempDir()
	t.Cleanup(func() { Dir = old })
	return Dir
}

func pcm(samples ...int16) []byte {
	b := make([]byte, 2*len(samples))
	for i, s := range samples {
		binary.LittleEndian.PutUint16(b[2*i:], uint16(s))
	}
	return b
}

func TestEveryPlanModeHasAClip(t *testing.T) {
	useDir(t)
	for _, m := range mode.PlanModes {
		fr := Frames(m.Name)
		if len(fr) < 10 {
			t.Errorf("%s: %d frames", m.Name, len(fr))
		}
		if Name(m.Name) == "" {
			t.Errorf("%s: no clip name", m.Name)
		}
	}
	if len(names) != len(mode.PlanModes)+1 { // the DMR+ connections share one clip
		t.Errorf("%d clips for %d modes", len(names), len(mode.PlanModes)+1)
	}
}

func TestEmbeddedClipsAreWholeAudio(t *testing.T) {
	useDir(t)
	for mode, base := range names {
		b, err := embedded.ReadFile(base + ".pcm")
		if err != nil || len(b) == 0 {
			t.Fatalf("%s: %v", base, err)
		}
		fr := Frames(mode)
		if want := (len(b)/2 + audio.FrameSamples - 1) / audio.FrameSamples; len(fr) != want {
			t.Errorf("%s: %d frames, want %d", mode, len(fr), want)
		}
		loud := false
		for _, f := range fr {
			for _, s := range f {
				loud = loud || s > 500 || s < -500
			}
		}
		if !loud {
			t.Errorf("%s: the clip is silent", mode)
		}
	}
}

func TestUnknownModeHasNoClip(t *testing.T) {
	useDir(t)
	if Frames("nope") != nil || Frames("") != nil {
		t.Error("a mode with no clip must give nil")
	}
}

func TestOverrideIsUsedAndPadded(t *testing.T) {
	dir := useDir(t)
	samples := make([]int16, 250) // one whole frame and a part
	for i := range samples {
		samples[i] = int16(i + 1)
	}
	if err := os.WriteFile(filepath.Join(dir, "tgif.pcm"), append(pcm(samples...), 0x7f), 0o644); err != nil { // odd byte dropped
		t.Fatal(err)
	}
	fr := Frames("tgif")
	if len(fr) != 2 {
		t.Fatalf("%d frames", len(fr))
	}
	if fr[0][0] != 1 || fr[1][89] != 250 || fr[1][90] != 0 || fr[1][159] != 0 {
		t.Errorf("frames %d %d %d", fr[0][0], fr[1][89], fr[1][90])
	}
	if got := Frames("bm"); len(got) < 10 || got[0] == fr[0] && len(got) == 2 {
		t.Error("another mode must keep its own clip")
	}
}

func TestEmptyOrBadOverrideFallsBack(t *testing.T) {
	dir := useDir(t)
	old := Log
	Log = slog.New(slog.DiscardHandler)
	t.Cleanup(func() { Log = old })
	want := Frames("ysf")
	if err := os.WriteFile(filepath.Join(dir, "ysf.pcm"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := Frames("ysf"); len(got) != len(want) || len(got) < 10 {
		t.Errorf("empty override: %d frames, want %d", len(got), len(want))
	}
	// A directory where the file should be cannot be read.
	if err := os.Mkdir(filepath.Join(dir, "p25.pcm"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := Frames("p25"); len(got) < 10 {
		t.Errorf("unreadable override: %d frames", len(got))
	}
}

func TestLevelCheckIsAnOverrideOnly(t *testing.T) {
	old := Dir
	t.Cleanup(func() { Dir = old })
	Dir = t.TempDir()
	if LevelCheck() != nil {
		t.Fatal("no file, no clip: nothing is embedded under this name")
	}
	if err := os.WriteFile(filepath.Join(Dir, LevelCheckName+".pcm"), make([]byte, 2*audio.FrameSamples+4), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := LevelCheck(); len(got) != 2 {
		t.Errorf("%d frames, want 2 (the odd tail sample is padded into a second frame)", len(got))
	}
	if err := os.WriteFile(filepath.Join(Dir, LevelCheckName+".pcm"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if LevelCheck() != nil {
		t.Error("an empty file counts as none")
	}
	Dir = ""
	if LevelCheck() != nil {
		t.Error("no Dir, no clip")
	}
}
