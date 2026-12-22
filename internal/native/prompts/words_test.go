package prompts

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
)

func allWords() []string {
	w := []string{WordLinkedTo, WordUnlinked, WordTalkgroup, WordReflector, WordNode, WordModule, WordNotLinked}
	for c := '0'; c <= '9'; c++ {
		w = append(w, string(c))
	}
	for c := 'a'; c <= 'z'; c++ {
		w = append(w, string(c))
	}
	return w
}

func TestEveryWordIsEmbedded(t *testing.T) {
	useDir(t)
	if len(allWords()) != 43 {
		t.Fatal("word list")
	}
	for _, w := range allWords() {
		s := Word(w)
		if len(s) < 800 || len(s)%audio.FrameSamples != 0 {
			t.Errorf("%s: %d samples", w, len(s))
		}
		loud := false
		for _, v := range s {
			loud = loud || v > 500 || v < -500
		}
		if !loud {
			t.Errorf("%s: silent", w)
		}
	}
	for _, w := range []string{"", "nope", "../ysf", "a/b", WordM17 + "x"} {
		if Word(w) != nil {
			t.Errorf("Word(%q) is not nil", w)
		}
	}
	if len(Word(WordM17)) == 0 {
		t.Error("no M17 word")
	}
}

func TestWordOverride(t *testing.T) {
	dir := useDir(t)
	if err := os.MkdirAll(filepath.Join(dir, "words"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "words", "node.pcm"), pcm(1, 2, 3), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := Word("node"); len(got) != 3 || got[2] != 3 {
		t.Errorf("override: %v", got)
	}
	if len(Word("reflector")) < 800 {
		t.Error("another word lost its clip")
	}
	// An empty override falls back.
	if err := os.WriteFile(filepath.Join(dir, "words", "node.pcm"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if len(Word("node")) < 800 {
		t.Error("an empty override was used")
	}
}

func ms(n int) int { return n * audio.SampleRate / 1000 }

func TestComposeGaps(t *testing.T) {
	useDir(t)
	pad := int(ClipPad * audio.SampleRate / time.Second)
	if pad != ms(20) {
		t.Fatalf("pad %d", pad)
	}
	total := func(parts ...int) int {
		n := 0
		for _, p := range parts {
			n += p
		}
		return (n + audio.FrameSamples - 1) / audio.FrameSamples * audio.FrameSamples
	}
	l := func(w string) int { return len(Word(w)) }

	// 150 ms after "linked to", 60 ms to the digits and between them; the
	// clips' own padding counts toward the gaps.
	got := len(Compose(WordLinkedTo, WordTalkgroup, "9", "1")) * audio.FrameSamples
	want := total(l(WordLinkedTo), ms(150)-2*pad, l(WordTalkgroup), ms(60)-2*pad, l("9"), ms(60)-2*pad, l("1"))
	if got != want {
		t.Errorf("talkgroup phrase: %d samples, want %d", got, want)
	}

	// M17: "M17" loses its leading silence and runs into the designator; 100 ms
	// before "module" and before its letter.
	m := Word(WordM17)
	lead := len(m) - len(trimLead(m))
	if lead < pad/2 || lead > ms(60) {
		t.Errorf("M17 leading silence %d samples", lead)
	}
	got = len(Compose(WordReflector, WordM17, "x", "x", "x", WordModule, "b")) * audio.FrameSamples
	want = total(l(WordReflector), ms(60)-pad, l(WordM17)-lead, l("x"), ms(60)-2*pad, l("x"), ms(60)-2*pad, l("x"),
		ms(100)-2*pad, l(WordModule), ms(100)-2*pad, l("b"))
	if got != want {
		t.Errorf("M17 phrase: %d samples, want %d", got, want)
	}

	// A mode's name, 300 ms, the phrase.
	got = len(Compose(ModePrefix+"ysf", WordLinkedTo)) * audio.FrameSamples
	want = total(len(Frames("ysf"))*audio.FrameSamples, ms(300)-2*pad, l(WordLinkedTo))
	if got != want {
		t.Errorf("mode phrase: %d samples, want %d", got, want)
	}

	// A single word is the word, in whole frames; nothing known is nil.
	if got := len(Compose(WordUnlinked)); got != len(Word(WordUnlinked))/audio.FrameSamples {
		t.Errorf("unlinked: %d frames", got)
	}
	if Compose() != nil || Compose("nope", ModePrefix+"nope") != nil {
		t.Error("an empty phrase must be nil")
	}
	// A token with no clip is skipped without a gap of its own.
	if a, b := Compose("1", "nope", "2"), Compose("1", "2"); len(a) != len(b) {
		t.Errorf("skipped token: %d frames, %d", len(a), len(b))
	}
}
