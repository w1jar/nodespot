package prompts

import (
	"encoding/binary"
	"strings"
	"time"

	"github.com/w1jar/nodespot/internal/native/audio"
)

// Spoken words: the pieces the node strings together to say where it is
// linked ("linked to talkgroup 9 1"). A word is a clip in words/ (see
// words/README.md); Compose joins a sequence of them with short gaps.

// The words besides the 26 letters and 10 digits (each named by its
// character: "a", "7").
const (
	WordLinkedTo  = "linked_to"
	WordUnlinked  = "unlinked"
	WordTalkgroup = "talkgroup"
	WordReflector = "reflector"
	WordNode      = "node"
	WordModule    = "module"
	// WordNotLinked is a whole sentence: "Not linked, transmission was not
	// sent".
	WordNotLinked = "not_linked"
	// WordNotLinkedLast is "Not linked, last", said before "node 2 0 0 1" or
	// "talkgroup 9 1".
	WordNotLinkedLast = "not_linked_last"
	// WordM17 is the M17 mode clip ("M17"), the one the mode name uses, with
	// its leading silence trimmed.
	WordM17 = "m17"
	// ModePrefix starts the token of a mode's own clip ("mode:ysf"), which
	// Compose follows with a longer pause.
	ModePrefix = "mode:"
)

// Gaps, as the time between the end of one word's speech and the start of the
// next. Every clip carries about 20 ms of silence at each end; Compose adds
// only what is missing.
const (
	GapAfterLinkedTo = 150 * time.Millisecond // after "linked to"
	GapAfterKind     = 60 * time.Millisecond  // "talkgroup" to its digits, digit to digit
	GapModule        = 100 * time.Millisecond // before "module" and before the module letter
	GapAfterMode     = 300 * time.Millisecond // after a mode's name
	// ClipPad is the silence at each end of a clip.
	ClipPad = 20 * time.Millisecond
)

// Word returns the samples of word name, nil if there is none. A file
// words/<name>.pcm in Dir replaces the built-in clip (a file that cannot be
// used is logged and ignored). WordM17 is the M17 mode clip.
func Word(name string) []int16 {
	if name == WordM17 {
		return samples(read("m17.pcm"))
	}
	if name == "" || strings.ContainsAny(name, `/\.`) {
		return nil
	}
	return samples(read("words/" + name + ".pcm"))
}

func samples(b []byte) []int16 {
	if len(b) < 2 {
		return nil
	}
	out := make([]int16, len(b)/2)
	for i := range out {
		out[i] = int16(binary.LittleEndian.Uint16(b[2*i:]))
	}
	return out
}

// trimLead drops the leading silence of s (samples at or under a small
// threshold).
func trimLead(s []int16) []int16 {
	for i, v := range s {
		if v > 200 || v < -200 {
			return s[i:]
		}
	}
	return s
}

func isChar(w string) bool {
	return len(w) == 1 && (w[0] >= '0' && w[0] <= '9' || w[0] >= 'a' && w[0] <= 'z')
}

// gapBetween is the pause wanted between the speech of token prev and cur,
// and the silence each already carries: trail after prev, lead before cur.
func gapBetween(prev, cur string) time.Duration {
	switch {
	case strings.HasPrefix(prev, ModePrefix):
		return GapAfterMode
	case prev == WordLinkedTo:
		return GapAfterLinkedTo
	case cur == WordModule || prev == WordModule:
		return GapModule
	case prev == WordM17:
		return 0 // "M17" runs into the designator
	case prev == WordNotLinkedLast || prev == WordTalkgroup || prev == WordReflector || prev == WordNode || isChar(prev):
		return GapAfterKind
	}
	return 0
}

// Compose joins the tokens into one clip of whole frames: words by name
// (Word*, a digit or a letter) and a mode's clip as ModePrefix+mode. A token
// with no clip is skipped. The pause between two tokens is gapBetween, less
// the ClipPad the clips already carry (none at the start of WordM17, whose
// leading silence is trimmed). Nil when nothing is left.
func Compose(tokens ...string) []audio.Frame {
	var out []int16
	prev := ""
	for _, t := range tokens {
		var s []int16
		leadPad := ClipPad
		if m, ok := strings.CutPrefix(t, ModePrefix); ok {
			s = samples(read(names[m] + ".pcm"))
			if names[m] == "" {
				s = nil
			}
		} else {
			s = Word(t)
			if t == WordM17 {
				s, leadPad = trimLead(s), 0
			}
		}
		if len(s) == 0 {
			continue
		}
		if prev != "" {
			if gap := gapBetween(prev, t) - ClipPad - leadPad; gap > 0 {
				out = append(out, make([]int16, int(gap*audio.SampleRate/time.Second))...)
			}
		}
		out = append(out, s...)
		prev = t
	}
	if len(out) == 0 {
		return nil
	}
	return toFramesS(out)
}

func toFramesS(s []int16) []audio.Frame {
	out := make([]audio.Frame, (len(s)+audio.FrameSamples-1)/audio.FrameSamples)
	for i, v := range s {
		out[i/audio.FrameSamples][i%audio.FrameSamples] = v
	}
	return out
}
