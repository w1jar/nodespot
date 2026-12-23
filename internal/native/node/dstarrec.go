package node

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ambe2400"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
)

// TEST ONLY, to be removed before 1.8.0. The D-Star test recorder saves every
// call of 5 seconds or more that the D-Star mode receives, while it is on, to
// judge the software codec (internal/dv/ambe2400) on real calls. A call makes
// two files in
// <StateDir>/dstarrec:
//
//	<UTC time>-<callsign>-<reflector>.txt  the frames as they came, a line each
//	<UTC time>-<callsign>-<reflector>.wav  the same frames through the codec
//
// The WAV is decoded here from the frames, whoever listens and whether or not
// the node has an AMBE chip. Nothing the node sends is saved. It is off when
// the node starts, and turns itself off at a limit.
const (
	dstarRecDir     = "dstarrec"
	dstarRecMaxTime = 2 * time.Hour
	dstarRecMaxSize = 24 << 20          // of files: about 25 minutes of calls
	dstarRecMaxCall = 5 * time.Minute   // of audio; a longer call goes on in another pair of files
	dstarRecMinCall = 5 * time.Second   // of audio; a shorter recording is not kept
	dstarRecIdle    = 5 * time.Second   // a call with no frame this long has ended
	dstarRecQueue   = 1024              // events
	dstarRecChunk   = 512 << 10         // bytes of a file per read
	dstarRecTime    = "20060102-150405" // of the file names, UTC
)

// DStarRec is the state of the D-Star test recorder.
type DStarRec struct {
	On       bool       `json:"on"`
	Until    *time.Time `json:"until,omitempty"` // when it turns itself off
	Calls    int        `json:"calls"`
	Bytes    int64      `json:"bytes"`
	MaxBytes int64      `json:"maxBytes"`
	// Note says why it turned itself off.
	Note  string   `json:"note,omitempty"`
	Files []string `json:"files"`
}

// DStarRecPart is a part of a file of the recorder.
type DStarRecPart struct {
	Data []byte `json:"data"`
	EOF  bool   `json:"eof"`
}

type dstarRecEvent struct {
	at    time.Time
	hdr   *network.CallHeader
	frame *network.VoiceFrame
	end   uint64
}

// dstarRecCall is the call being recorded, in memory until it ends.
type dstarRecCall struct {
	id     uint64
	src    string
	room   string
	start  time.Time
	last   time.Time
	frames int
	dec    *ambe2400.Decoder
	txt    strings.Builder
	pcm    []byte
}

type dstarRec struct {
	dir string // "" when the node has no state folder
	log *slog.Logger
	ch  chan dstarRecEvent

	mu    sync.Mutex
	on    bool
	until time.Time
	note  string
	size  int64 // of the files
	call  *dstarRecCall
	ended uint64 // the last call that ended: its late frames are not a new call
}

func newDStarRec(stateDir string, log *slog.Logger) *dstarRec {
	r := &dstarRec{log: log, ch: make(chan dstarRecEvent, dstarRecQueue)}
	if stateDir != "" {
		r.dir = filepath.Join(stateDir, dstarRecDir)
	}
	return r
}

// setDStarRec gives the D-Star mode the recorder's tap. Called from build.
func (e *Engine) setDStarRec(in *instance) {
	m, ok := in.m.(interface{ SetNetTap(dv.NetTap) })
	if !ok {
		return
	}
	r := e.dstarRec
	m.SetNetTap(func(h *network.CallHeader, f *network.VoiceFrame, end uint64) {
		if f != nil && f.Codec != network.CodecDStar {
			return
		}
		select { // it must not hold up the call
		case r.ch <- dstarRecEvent{at: time.Now(), hdr: h, frame: f, end: end}:
		default:
		}
	})
}

// startDStarRec starts the recorder's writer. Called from Start.
func (e *Engine) startDStarRec() {
	e.wg.Add(1)
	go func() { defer e.wg.Done(); e.dstarRec.run(e.ctx) }()
}

func (r *dstarRec) run(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			r.stop("")
			return
		case ev := <-r.ch:
			r.handle(ev)
		case now := <-t.C:
			r.tick(now)
		}
	}
}

func (r *dstarRec) handle(ev dstarRecEvent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.on {
		return
	}
	switch {
	case ev.hdr != nil:
		if c := r.call; c != nil && c.id == ev.hdr.Call {
			if c.src == "" {
				c.src, c.room = ev.hdr.Src, ev.hdr.Room
			}
			return
		}
		r.finish()
		r.begin(ev.hdr.Call, ev.hdr.Src, ev.hdr.Room, ev.at)
	case ev.frame != nil:
		f := ev.frame
		if len(f.Data) != network.DStarFrameLen {
			return
		}
		if r.call == nil || r.call.id != f.Call {
			if f.Call == r.ended {
				return
			}
			r.finish()
			r.begin(f.Call, "", "", ev.at) // recording was turned on in the middle of it
		}
		c := r.call
		if time.Duration(c.frames)*audio.FrameDuration >= dstarRecMaxCall {
			r.finish()
			if !r.on {
				return // that reached the size limit
			}
			r.begin(f.Call, c.src, c.room, ev.at)
			c = r.call
		}
		c.last = ev.at
		c.frames++
		fmt.Fprintf(&c.txt, "%d %d %x\n", ev.at.Sub(c.start).Milliseconds(), f.Seq, f.Data)
		var v [ambe2400.FrameBytes]byte
		copy(v[:], f.Data)
		for _, s := range c.dec.Decode(&v) {
			c.pcm = binary.LittleEndian.AppendUint16(c.pcm, uint16(s))
		}
	default:
		if r.call != nil && r.call.id == ev.end {
			r.finish()
		}
	}
}

func (r *dstarRec) tick(now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.call != nil && now.Sub(r.call.last) > dstarRecIdle {
		r.finish()
	}
	if r.on && now.After(r.until) {
		r.finish()
		r.on, r.note = false, "Stopped: the time limit was reached."
	}
}

// begin starts a call. Called with mu.
func (r *dstarRec) begin(id uint64, src, room string, at time.Time) {
	r.call = &dstarRecCall{id: id, src: src, room: room, start: at, last: at, dec: ambe2400.NewDecoder()}
	if id != r.ended {
		r.ended = 0
	}
}

// finish writes the files of the call and forgets it. At the size limit it
// turns the recorder off. Called with mu.
func (r *dstarRec) finish() {
	c := r.call
	if c == nil {
		return
	}
	r.call, r.ended = nil, c.id
	if time.Duration(c.frames)*audio.FrameDuration < dstarRecMinCall {
		return
	}
	src := c.src
	if src == "" {
		src = "unknown"
	}
	txt := fmt.Sprintf("# %s from %s on %s, %d frames\n# milliseconds, sequence, frame (9 bytes of voice, 3 of slow data)\n%s",
		c.start.UTC().Format(time.RFC3339), src, c.room, c.frames, c.txt.String())
	wav := append(wavHeader(len(c.pcm)), c.pcm...)
	if r.size+int64(len(txt)+len(wav)) > dstarRecMaxSize {
		r.on, r.note = false, "Stopped: the recordings are full. Download and delete them to record more."
		return
	}
	base := c.start.UTC().Format(dstarRecTime) + "-" + fileWord(src)
	if room := fileWord(c.room); room != "" {
		base += "-" + room
	}
	path := filepath.Join(r.dir, base)
	for n := 2; ; n++ {
		if _, err := os.Lstat(path + ".txt"); err != nil {
			break
		}
		path = filepath.Join(r.dir, fmt.Sprintf("%s-%d", base, n))
	}
	err := os.WriteFile(path+".wav", wav, 0o600)
	if err == nil {
		err = os.WriteFile(path+".txt", []byte(txt), 0o600)
	}
	if err != nil {
		r.log.Warn("D-Star test recorder: not saved", "err", err)
		r.on, r.note = false, "Stopped: a recording could not be saved."
	}
	_, r.size = r.list()
}

// fileWord is s for a file name: its letters and digits.
func fileWord(s string) string {
	return strings.Map(func(c rune) rune {
		if c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' {
			return c
		}
		return -1
	}, s)
}

// list gives the names and the size of the files.
func (r *dstarRec) list() (names []string, size int64) {
	names = []string{}
	if r.dir == "" {
		return names, 0
	}
	es, _ := os.ReadDir(r.dir)
	for _, e := range es {
		if fi, err := e.Info(); err == nil && fi.Mode().IsRegular() {
			names = append(names, e.Name())
			size += fi.Size()
		}
	}
	return names, size
}

func (r *dstarRec) start(now time.Time) error {
	if r.dir == "" {
		return errors.New("this node has no folder to record to")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.on {
		return nil
	}
	if err := os.MkdirAll(r.dir, 0o700); err != nil {
		return fmt.Errorf("cannot record: %w", err)
	}
	if _, r.size = r.list(); r.size > dstarRecMaxSize*9/10 {
		return errors.New("the recordings are full: download and delete them first")
	}
	r.on, r.until, r.note = true, now.Add(dstarRecMaxTime), ""
	return nil
}

func (r *dstarRec) stop(note string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.on {
		return
	}
	r.on, r.note = false, note
	r.finish()
}

func (r *dstarRec) status() DStarRec {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := DStarRec{On: r.on, MaxBytes: dstarRecMaxSize, Note: r.note}
	if r.on {
		u := r.until
		st.Until = &u
	}
	st.Files, st.Bytes = r.list()
	for _, n := range st.Files {
		if strings.HasSuffix(n, ".wav") {
			st.Calls++
		}
	}
	return st
}

// remove deletes the recordings. Recording goes on if it is on.
func (r *dstarRec) remove() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	names, _ := r.list()
	var err error
	for _, n := range names {
		err = errors.Join(err, os.Remove(filepath.Join(r.dir, n)))
	}
	_, r.size = r.list()
	r.note = ""
	return err
}

func (r *dstarRec) read(name string, offset int64) (DStarRecPart, error) {
	names, _ := r.list()
	for _, n := range names {
		if n != name { // only a file of the folder, never a path
			continue
		}
		f, err := os.Open(filepath.Join(r.dir, n))
		if err != nil {
			return DStarRecPart{}, err
		}
		defer f.Close()
		b := make([]byte, dstarRecChunk)
		k, err := f.ReadAt(b, offset)
		if err != nil && !errors.Is(err, io.EOF) {
			return DStarRecPart{}, err
		}
		return DStarRecPart{Data: b[:k], EOF: err != nil}, nil
	}
	return DStarRecPart{}, errors.New("no such recording")
}

// dstarRecOp is the control op OpDStarRec.
func (e *Engine) dstarRecOp(raw json.RawMessage) (any, error) {
	var a struct {
		Action string `json:"action"`
		Name   string `json:"name"`
		Offset int64  `json:"offset"`
	}
	if err := args(raw, &a); err != nil {
		return nil, err
	}
	r := e.dstarRec
	var err error
	switch a.Action {
	case "status", "":
	case "start":
		err = r.start(time.Now())
	case "stop":
		r.stop("")
	case "delete":
		err = r.remove()
	case "read":
		return r.read(a.Name, a.Offset)
	default:
		err = fmt.Errorf("unknown recorder action %q", a.Action)
	}
	if err != nil {
		return nil, err
	}
	return r.status(), nil
}

// DStarRec runs an action of the D-Star test recorder: status, start, stop or
// delete.
func (c *Client) DStarRec(ctx context.Context, action string) (DStarRec, error) {
	var out DStarRec
	err := c.Call(ctx, OpDStarRec, map[string]any{"action": action}, &out)
	return out, err
}

// DStarRecRead reads a part of a recording from offset.
func (c *Client) DStarRecRead(ctx context.Context, name string, offset int64) (DStarRecPart, error) {
	var out DStarRecPart
	err := c.Call(ctx, OpDStarRec, map[string]any{"action": "read", "name": name, "offset": offset}, &out)
	return out, err
}
