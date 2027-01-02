package node

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/native/audio"
)

// The voice recorder saves what goes into and comes out of the AMBE+2 vocoder,
// to find out where a transmission that sounds bad went wrong. While it is on,
// every transmission makes a pair of files for each place its voice passes, in
// <StateDir>/voicerec:
//
//	<UTC time>-<ts1 or ts2>-<place>.wav  the audio there
//	<UTC time>-<ts1 or ts2>-<place>.txt  a line for each frame: when it came, how long
//	                                     the vocoder took, whether it answered, the AMBE
//	                                     frame (49 bits), the level of the audio
//
// and each start writes the settings that matter to the sound. It changes
// nothing in the audio and never holds it up. It is off when the node starts,
// and turns itself off at a limit.
const (
	voiceRecDir     = "voicerec"
	voiceRecMaxTime = 30 * time.Minute
	voiceRecMaxSize = 32 << 20        // of files: about 10 minutes of talk
	voiceRecMaxTalk = 3 * time.Minute // of audio; a longer one goes on in another pair of files
	voiceRecIdle    = time.Second     // a transmission with no frame this long has ended
	voiceRecQueue   = 1024            // events
	voiceRecChunk   = 512 << 10       // bytes of a file per read
)

// The places the recorder listens at.
const (
	recMic    = "mic"     // an analog radio's audio from the sound chip, before the node's filters
	recEncode = "encode"  // into the vocoder, and the frames it made
	recAfter  = "after"   // what those frames sound like, decoded when the transmission is over (voicerec_after.go)
	recDecode = "decode"  // the frames into the vocoder, and the audio it made
	recRadio  = "radio"   // a hat radio's frames that go on as they are, decoded only to record them
	recSent   = "to-mode" // a hat radio's audio as an analog mode gets it, after the gain and AGC
)

// VoiceRec is the state of the voice recorder.
type VoiceRec struct {
	On       bool       `json:"on"`
	Until    *time.Time `json:"until,omitempty"` // when it turns itself off
	Calls    int        `json:"calls"`           // recordings (WAV files)
	Bytes    int64      `json:"bytes"`
	MaxBytes int64      `json:"maxBytes"`
	// Note says why it turned itself off.
	Note string `json:"note,omitempty"`
	// Pending is how many recordings wait for their sound after the vocoder.
	Pending int      `json:"pending,omitempty"`
	Files   []string `json:"files"`
}

// VoiceRecPart is a part of a file of the recorder.
type VoiceRecPart struct {
	Data []byte `json:"data"`
	EOF  bool   `json:"eof"`
}

// voiceRecEvent is one frame at one place.
type voiceRecEvent struct {
	at    time.Time
	place string
	slot  int
	pcm   audio.Frame
	ambe  *[vocoder.AMBEBytes]byte // nil: audio only
	ok    bool                     // the vocoder answered
	took  time.Duration
}

// voiceRecTalk is one transmission at one place, in memory until it ends.
type voiceRecTalk struct {
	place       string
	slot        int
	start, last time.Time
	frames      int
	head        string // more lines for the top of the text file
	txt         strings.Builder
	pcm         []byte
	ambe        [][vocoder.AMBEBytes]byte // recEncode: the frames, to decode later
}

type voiceRec struct {
	dir  string // "" when the node has no state folder
	log  *slog.Logger
	ch   chan voiceRecEvent
	on   atomic.Bool // written with mu
	lost atomic.Int64

	mu    sync.Mutex
	until time.Time
	note  string
	size  int64 // of the files
	talks map[string]*voiceRecTalk
	todo  []*voiceRecJob // recordings to decode; the first is under way
	offAt time.Time      // when it was last turned off
}

func newVoiceRec(stateDir string, log *slog.Logger) *voiceRec {
	r := &voiceRec{log: log, ch: make(chan voiceRecEvent, voiceRecQueue), talks: map[string]*voiceRecTalk{}}
	if stateDir != "" {
		r.dir = filepath.Join(stateDir, voiceRecDir)
	}
	return r
}

// sound records a frame of audio. It never blocks.
func (r *voiceRec) sound(place string, slot int, f *audio.Frame) {
	if r != nil && r.on.Load() {
		r.put(voiceRecEvent{place: place, slot: slot, pcm: *f, ok: true})
	}
}

// coded records a frame the vocoder coded or decoded (ok), or did not. It
// never blocks.
func (r *voiceRec) coded(place string, slot int, f *audio.Frame, ambe [vocoder.AMBEBytes]byte, ok bool, took time.Duration) {
	if r != nil && r.on.Load() {
		r.put(voiceRecEvent{place: place, slot: slot, pcm: *f, ambe: &ambe, ok: ok, took: took})
	}
}

func (r *voiceRec) put(ev voiceRecEvent) {
	ev.at = time.Now()
	select {
	case r.ch <- ev:
	default:
		r.lost.Add(1)
	}
}

// startVoiceRec starts the recorder's writer. Called from Start.
func (e *Engine) startVoiceRec() {
	e.wg.Add(2)
	go func() { defer e.wg.Done(); e.voiceRec.run(e.ctx) }()
	go func() { defer e.wg.Done(); e.decodeRecordings(e.ctx) }()
}

func (r *voiceRec) run(ctx context.Context) {
	t := time.NewTicker(voiceRecIdle / 4)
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

func (r *voiceRec) handle(ev voiceRecEvent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.on.Load() {
		return
	}
	key := fmt.Sprint(ev.place, ev.slot)
	t := r.talks[key]
	if t != nil && (ev.at.Sub(t.last) > voiceRecIdle || time.Duration(t.frames)*audio.FrameDuration >= voiceRecMaxTalk) {
		r.finish(key)
		if t = nil; !r.on.Load() {
			return // that reached the size limit
		}
	}
	if t == nil {
		t = &voiceRecTalk{place: ev.place, slot: ev.slot, start: ev.at}
		r.talks[key] = t
	}
	t.last = ev.at
	t.add(ev.at.Sub(t.start), ev.took, ev.ok, ev.ambe, &ev.pcm)
	if ev.place == recEncode && ev.ambe != nil {
		t.ambe = append(t.ambe, *ev.ambe)
	}
}

// recDb is the level of f, dBFS RMS.
func recDb(f *audio.Frame) float64 {
	var sum float64
	for _, s := range f {
		sum += float64(s) * float64(s)
	}
	return 10 * math.Log10(sum/float64(len(f))/(32768*32768)+1e-10)
}

func (r *voiceRec) tick(now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for key, t := range r.talks {
		if now.Sub(t.last) > voiceRecIdle {
			r.finish(key)
		}
	}
	if r.on.Load() && now.After(r.until) {
		r.end("Stopped: the time limit was reached.")
	}
}

// off turns the recorder off. Called with mu.
func (r *voiceRec) off(note string) {
	r.on.Store(false)
	r.note, r.offAt = note, time.Now()
}

// end turns the recorder off and saves what is under way. Called with mu.
func (r *voiceRec) end(note string) {
	r.off(note)
	for key := range r.talks {
		r.finish(key)
	}
}

// finish writes the files of a transmission and forgets it. Called with mu.
func (r *voiceRec) finish(key string) {
	t := r.talks[key]
	delete(r.talks, key)
	if t == nil {
		return
	}
	if r.save(t) && len(t.ambe) > 0 {
		r.todo = append(r.todo, &voiceRecJob{slot: t.slot, start: t.start, frames: t.ambe})
	}
}

// save writes the files of t and reports whether it did. At the size limit it
// turns the recorder off. Called with mu.
func (r *voiceRec) save(t *voiceRecTalk) bool {
	txt := fmt.Sprintf("# %s, %d frames, %d frames of all recordings lost so far\n%s# milliseconds, vocoder took (ms), answered, AMBE frame, level (dBFS)\n%s",
		t.start.UTC().Format("2006-01-02T15:04:05.000Z"), t.frames, r.lost.Load(), t.head, t.txt.String())
	wav := append(wavHeader(len(t.pcm)), t.pcm...)
	if r.size+int64(len(txt)+len(wav)) > voiceRecMaxSize {
		r.off("Stopped: the recordings are full. Download and delete them to record more.")
		return false
	}
	name := t.start.UTC().Format(dstarRecTime)
	if t.slot != 0 {
		name += fmt.Sprintf("-ts%d", t.slot)
	}
	base := r.free(name+"-"+t.place, ".txt")
	err := r.write(base+".wav", wav)
	if err == nil {
		err = r.write(base+".txt", []byte(txt))
	}
	if err != nil {
		r.log.Warn("voice recorder: not saved", "err", err)
		r.off("Stopped: a recording could not be saved.")
	}
	return err == nil
}

// free is name, or name with a number when a file of it with ext is there.
func (r *voiceRec) free(name, ext string) string {
	base := name
	for n := 2; ; n++ {
		if _, err := os.Lstat(filepath.Join(r.dir, base+ext)); err != nil {
			return base
		}
		base = fmt.Sprintf("%s-%d", name, n)
	}
}

// write saves a file. Called with mu.
func (r *voiceRec) write(name string, b []byte) error {
	r.size += int64(len(b))
	return os.WriteFile(filepath.Join(r.dir, name), b, 0o600)
}

// list gives the names and the size of the files.
func (r *voiceRec) list() (names []string, size int64) {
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

// start turns the recorder on; settings is saved with the recordings.
func (r *voiceRec) start(now time.Time, settings any) error {
	if r.dir == "" {
		return errors.New("this node has no folder to record to")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.on.Load() {
		return nil
	}
	if err := os.MkdirAll(r.dir, 0o700); err != nil {
		return fmt.Errorf("cannot record: %w", err)
	}
	if _, r.size = r.list(); r.size > voiceRecMaxSize*9/10 {
		return errors.New("the recordings are full: download and delete them first")
	}
	b, err := json.MarshalIndent(settings, "", "  ")
	if err == nil {
		err = r.write(r.free(now.UTC().Format(dstarRecTime)+"-settings", ".json")+".json", b)
	}
	if err != nil {
		return fmt.Errorf("cannot record: %w", err)
	}
	r.until, r.note = now.Add(voiceRecMaxTime), ""
	r.lost.Store(0)
	r.on.Store(true)
	return nil
}

func (r *voiceRec) stop(note string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.on.Load() {
		r.end(note)
	}
}

func (r *voiceRec) status() VoiceRec {
	r.mu.Lock()
	defer r.mu.Unlock()
	st := VoiceRec{On: r.on.Load(), MaxBytes: voiceRecMaxSize, Note: r.note, Pending: len(r.todo)}
	if st.On {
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
func (r *voiceRec) remove() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	names, _ := r.list()
	var err error
	for _, n := range names {
		err = errors.Join(err, os.Remove(filepath.Join(r.dir, n)))
	}
	_, r.size = r.list()
	r.note, r.todo = "", nil
	return err
}

func (r *voiceRec) read(name string, offset int64) (VoiceRecPart, error) {
	names, _ := r.list()
	for _, n := range names {
		if n != name { // only a file of the folder, never a path
			continue
		}
		f, err := os.Open(filepath.Join(r.dir, n))
		if err != nil {
			return VoiceRecPart{}, err
		}
		defer f.Close()
		b := make([]byte, voiceRecChunk)
		k, err := f.ReadAt(b, offset)
		if err != nil && !errors.Is(err, io.EOF) {
			return VoiceRecPart{}, err
		}
		return VoiceRecPart{Data: b[:k], EOF: err != nil}, nil
	}
	return VoiceRecPart{}, errors.New("no such recording")
}

// voiceRecSettings is what shapes the sound of a transmission, for the file
// beside the recordings: no callsign, password or key.
func (e *Engine) voiceRecSettings() any {
	e.mu.Lock()
	defer e.mu.Unlock()
	p, a := e.params, e.cfg.Station.Advanced
	out := map[string]any{
		"version":  e.o.Version,
		"preset":   e.cfg.Station.Radio.Preset,
		"vocoder":  e.vocoderStatusLocked(),
		"advanced": a,
		"inUse": map[string]any{"plFilter": p.plFilter, "softwareEmphasis": p.flatAudio, "rxGainDb": p.rxGainDb, "txGainDb": p.txGainDb,
			"rxAGC": p.radioAGC, "txAGC": p.modeAGC},
		"radio": e.o.Radio.Levels(),
	}
	switch in := e.info.Interface; { // the module's own filters
	case in.K4H818:
		k, _ := e.cfg.Station.Radio.k4h818Settings()
		out["filters"] = k.Filters
	case in.SA818:
		out["filters"] = e.cfg.Station.Radio.Filters()
	}
	if e.active != nil {
		path := e.levelPathOf(e.active.name)
		rx, tx := p.agcFor(path, e.levelCodecOf(e.active.name))
		out["mode"], out["rxAGCSettings"], out["txAGCSettings"] = e.active.name, rx, tx
		if e.o.RF != nil {
			out["bridge"] = e.bridgeLevelsLocked(path, e.levelCodecOf(e.active.name))
		}
	}
	return out
}

// voiceRecOp is the control op OpVoiceRec.
func (e *Engine) voiceRecOp(raw json.RawMessage) (any, error) {
	var a struct {
		Action string `json:"action"`
		Name   string `json:"name"`
		Offset int64  `json:"offset"`
	}
	if err := args(raw, &a); err != nil {
		return nil, err
	}
	r := e.voiceRec
	var err error
	switch a.Action {
	case "status", "":
	case "start":
		err = r.start(time.Now(), e.voiceRecSettings())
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

// VoiceRec runs an action of the voice recorder: status, start, stop or
// delete.
func (c *Client) VoiceRec(ctx context.Context, action string) (VoiceRec, error) {
	var out VoiceRec
	err := c.Call(ctx, OpVoiceRec, map[string]any{"action": action}, &out)
	return out, err
}

// VoiceRecRead reads a part of a recording from offset.
func (c *Client) VoiceRecRead(ctx context.Context, name string, offset int64) (VoiceRecPart, error) {
	var out VoiceRecPart
	err := c.Call(ctx, OpVoiceRec, map[string]any{"action": "read", "name": name, "offset": offset}, &out)
	return out, err
}
