// Package prompts holds the short spoken clips the node plays on the air to
// name a mode after it switches to it ("BrandMeister", "Parrot", ...).
//
// A clip is raw signed 16-bit little-endian PCM, 8000 Hz, mono: the node's
// audio format (see internal/native/audio). The clips are embedded; a file of
// the same name in Dir replaces one (see README.md).
package prompts

import (
	"embed"
	"encoding/binary"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode"
)

//go:embed *.pcm words/*.pcm
var embedded embed.FS

// Dir is where an operator's own clips are looked for: <Dir>/<name>.pcm
// replaces the embedded clip of that name. A variable so tests can point it
// elsewhere.
var Dir = "/etc/nodespot/prompts"

// Log is where an override that cannot be used is reported (default: slog's).
var Log = slog.Default()

// names maps a mode name (as the dial plan and the node know it) to the base
// name of its clip. Every DMR+ connection ("dmr", "dmr:<slug>") shares the DMR+ clip.
var names = map[string]string{
	"bm":       "brandmeister",
	"tgif":     "tgif",
	"beacon":   "beacon",
	"dmr":      "dmrplus",
	"ysf":      "ysf",
	"nxdn":     "nxdn",
	"p25":      "p25",
	"m17":      "m17",
	"allstar":  "allstar",
	"echolink": "echolink",
	"echotest": "parrot",
}

// Name is the clip's file name (without .pcm) for a mode, "" for a mode with
// no clip.
func Name(name string) string { return names[mode.BaseOf(name)] }

var warned sync.Map // override path -> true: logged once

// Frames returns the clip that names mode as 160-sample frames, or nil when
// the mode has none. An override file in Dir wins; an unreadable or empty one
// is logged (once) and the embedded clip is used. The audio is padded with
// silence or trimmed to whole frames.
func Frames(name string) []audio.Frame {
	base, ok := names[mode.BaseOf(name)]
	if !ok {
		return nil
	}
	return toFrames(read(base + ".pcm"))
}

// read returns the raw clip at rel ("ysf.pcm", "words/node.pcm"): the
// override in Dir when it is usable, else the embedded one, nil when neither
// exists. An unreadable or empty override is logged (once).
func read(rel string) []byte {
	if Dir != "" {
		p := filepath.Join(Dir, filepath.FromSlash(rel))
		if b, err := os.ReadFile(p); err == nil {
			if len(b) >= 2 {
				return b
			}
			warn(p, "the file is empty or shorter than a sample", nil)
		} else if !os.IsNotExist(err) {
			warn(p, "the file cannot be read", err)
		}
	}
	b, err := embedded.ReadFile(rel)
	if err != nil {
		return nil
	}
	return b
}

func warn(path, why string, err error) {
	if _, dup := warned.LoadOrStore(path, true); dup {
		return
	}
	args := []any{"file", path}
	if err != nil {
		args = append(args, "err", err)
	}
	Log.Warn("prompts: override ignored, using the built-in clip: "+why, args...)
}

// toFrames cuts raw s16le into frames: a trailing odd byte is dropped and the
// last frame is padded with silence. Fewer than one sample gives nil.
func toFrames(b []byte) []audio.Frame {
	n := len(b) / 2
	if n == 0 {
		return nil
	}
	out := make([]audio.Frame, (n+audio.FrameSamples-1)/audio.FrameSamples)
	for i := 0; i < n; i++ {
		out[i/audio.FrameSamples][i%audio.FrameSamples] = int16(binary.LittleEndian.Uint16(b[2*i:]))
	}
	return out
}

// LevelCheckName is the base name of the optional level check clip used by
// the guided audio test (Settings > Audio Tuning).
const LevelCheckName = "levelcheck"

// LevelCheck returns the operator's level check clip (<Dir>/levelcheck.pcm,
// the same raw format as the others) as frames, or nil when there is none.
// There is no embedded clip of this name: the node then builds the check from
// the mode name clips. An unreadable or empty file is logged (once) and counts
// as none.
func LevelCheck() []audio.Frame {
	if Dir == "" {
		return nil
	}
	p := filepath.Join(Dir, LevelCheckName+".pcm")
	b, err := os.ReadFile(p)
	switch {
	case err == nil && len(b) >= 2:
		return toFrames(b)
	case err == nil:
		warn(p, "the file is empty or shorter than a sample", nil)
	case !os.IsNotExist(err):
		warn(p, "the file cannot be read", err)
	}
	return nil
}
