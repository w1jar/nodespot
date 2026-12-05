package node

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/w1jar/nodespot/internal/dv/vocoder"
)

// The call recorder of the level review. With the setting on
// (MMDVMConfig.RecordCalls) it saves every network call the hat meter sees
// (DMR, YSF and NXDN, never the Bridge): the call's raw AMBE+2 frames and a
// header with what the leveler did, so the owner can replay it at other
// settings (hatreview.go) and rate it by ear.
//
// A recording is two files in StateDir/levelreview, written atomically and
// both named by the call's id:
//
//	<id>.ambe  the frames, 7 bytes (one AMBE+2 frame, 20 ms) each, back to
//	           back with no framing: frame i is at offset 7*i and starts i*20 ms
//	           into the call. A frame that was not seen (lost) is 7 zero bytes
//	           and its index is in the header's lost list.
//	<id>.json  the header (RecHeader), written last: a call with no header
//	           is not complete and is cleaned up.
//
// The real station key (and the talkgroup) stays in the header on the node;
// every API and export path shows only an anonymous number (see recAnon).
// The recordings hold other stations' voices: they never leave the node.

const (
	// DefaultRecordMaxMB is the default size cap of the recordings, in MB,
	// with its limits, and DefaultRecordDays the default retention.
	DefaultRecordMaxMB = 200
	MinRecordMaxMB     = 10
	MaxRecordMaxMB     = 2000
	DefaultRecordDays  = 7
	MaxRecordDays      = 90

	// recDirName is the folder of the recordings under Options.StateDir.
	recDirName = "levelreview"
	// recQueue is the recorder's queue (frames and call ends). A full queue
	// drops the frame and counts it: the meter never waits on the recorder.
	recQueue = 2048
	// RecMinFrames is the least a call needs to be kept (0.5 s); RecMaxFrames
	// the most (5 minutes: a longer call is cut there).
	RecMinFrames = 25
	RecMaxFrames = 15000
	// recOpenMax bounds the calls the recorder holds in memory at once.
	recOpenMax = 8
	// recHeaderVersion is RecHeader.Version.
	recHeaderVersion = 2
	// recFrameLen is the size of one frame in the file.
	recFrameLen = vocoder.AMBEBytes
)

// recIDRe is what a recording's id looks like (also the file name stem), so an
// id from the web can never name another file.
var recIDRe = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}-[0-9a-f]{4}$`)

// ValidRecID reports whether id is the id of a recording.
func ValidRecID(id string) bool { return recIDRe.MatchString(id) }

// RecLive is what the live leveler did with a call (the numbers of its one
// log line, see hatMeter.logLevel). Recordings made before the follower carry
// the fields of the old decision stack (Decided through Early, MemoryDb and
// MemoryEstDbov); they are still read and shown, and are left out of new ones.
type RecLive struct {
	// Decided is whether the leveler followed the call; the rest is then set.
	Decided bool `json:"decided"`
	// Start is how the call began (memory, held, fallback or none), Input
	// what the follower followed (decoded or estimate), and HeldMs how long
	// the call was held at its start.
	Start  string `json:"start,omitempty"`
	Input  string `json:"input,omitempty"`
	HeldMs int64  `json:"heldMs"`
	// StartDb is the correction the call started at, AvgGainDb, MinGainDb and
	// MaxGainDb the gain over its speech (the limiter's cut included), and
	// LimitedMs and LimitMaxDb how long and how far the limiter cut.
	StartDb    float64 `json:"startDb"`
	AvgGainDb  float64 `json:"avgGainDb"`
	MinGainDb  float64 `json:"minGainDb"`
	MaxGainDb  float64 `json:"maxGainDb"`
	LimitedMs  int64   `json:"limitedMs"`
	LimitMaxDb float64 `json:"limitMaxDb"`
	// CallDbov is the whole call's decoded P.56 level before any correction
	// (absent when the call had too little speech or was not decoded), and
	// OutDbov that level plus the mean gain.
	CallDbov *float64 `json:"callDbov,omitempty"`
	OutDbov  *float64 `json:"outDbov,omitempty"`
	// LevelDbov is the level the call settled at, which the station memory
	// took, and MemoryDbov the remembered level the call started from (a
	// remembered station only).
	LevelDbov  *float64 `json:"levelDbov,omitempty"`
	MemoryDbov *float64 `json:"memoryDbov,omitempty"`

	// The old decision stack's fields (recordings before version 2).
	By            string   `json:"by,omitempty"` // "memory", "decoded", "median" or "power"
	EstimateDbov  float64  `json:"estimateDbov,omitempty"`
	TargetDb      float64  `json:"targetDb,omitempty"`
	CorrectionDb  float64  `json:"correctionDb,omitempty"`
	Refined       bool     `json:"refined,omitempty"`
	Capped        bool     `json:"capped,omitempty"`
	Early         bool     `json:"early,omitempty"`
	MemoryDb      *float64 `json:"memoryDb,omitempty"`
	MemoryEstDbov *float64 `json:"memoryEstDbov,omitempty"`
}

// RecHeader is the JSON header of a recording.
type RecHeader struct {
	ID      string    `json:"id"`
	Version int       `json:"v"`
	Start   time.Time `json:"start"`
	// Mode is the leveler's mode (dmr, ysf or nxdn), Network the mode name
	// the call came through (for example the DMR network's name).
	Mode    string `json:"mode"`
	Network string `json:"network"`
	Slot    int    `json:"slot"`
	// TG and StationKey are the real talkgroup and station: they stay on the
	// node and are never sent to the web app (recAnon).
	TG         uint32 `json:"tg"`
	StationKey string `json:"stationKey,omitempty"`
	Frames     int    `json:"frames"`
	DurationMs int    `json:"durationMs"`
	// Lost lists the frames with no data (7 zero bytes in the file): dropped
	// by the recorder's queue or by the meter's. MeterLost lists the frames
	// the live meter never saw (a subset of Lost): the live decision was made
	// without them. Truncated is set when the call ran past RecMaxFrames.
	Lost      []int `json:"lost,omitempty"`
	MeterLost []int `json:"meterLost,omitempty"`
	Truncated bool  `json:"truncated,omitempty"`
	// Decoded is the number of frames the live meter decoded, and DecodeFail
	// those that failed.
	Decoded    int `json:"decoded"`
	DecodeFail int `json:"decodeFail"`
	// GapPowDb and GapMedDb are the radio's own mean gaps the estimate used
	// at the call's end (HasMedGap: GapMedDb is set).
	GapPowDb  float64 `json:"gapPowDb"`
	GapMedDb  float64 `json:"gapMedDb"`
	HasMedGap bool    `json:"hasMedGap"`
	Live      RecLive `json:"live"`
}

// recJob is a frame or the end of a call, for the recorder's worker.
type recJob struct {
	end   bool
	slot  int
	call  uint64
	start time.Time
	// First frame of a call: who and where.
	mode, network, key string
	tg                 uint32
	frame              [vocoder.AMBEBytes]byte
	// meterMiss is how many frames the meter lost just before this one,
	// recMiss how many the recorder's queue dropped.
	meterMiss, recMiss int
	// End: what the live meter knew.
	hdr *RecHeader
}

// recCall is a call being recorded.
type recCall struct {
	call uint64
	h    RecHeader
	buf  []byte
}

// recEntry is a recording in the index.
type recEntry struct {
	h     RecHeader
	bytes int64
}

// hatRecorder saves calls; see the file's comment. Producer methods (frame,
// end) are called by the meter's worker only and never block.
type hatRecorder struct {
	log  *slog.Logger
	dir  string // "" none: not available
	jobs chan recJob
	now  func() time.Time

	on      atomic.Bool
	dropped atomic.Uint64 // frames and ends the queue could not take
	written atomic.Uint64
	maxMB   atomic.Int64
	days    atomic.Int64
	// pend is how many frames the queue dropped per slot since the last one
	// that got through (the meter's worker only).
	pend map[int]int

	mu      sync.Mutex
	index   []recEntry // oldest first
	total   int64
	lastErr string
	salt    []byte
	nums    map[string]int // anonymous numbers by salted hash
	numsErr bool

	open map[int]*recCall // the worker's
}

// newHatRecorder opens (and indexes) the recordings in stateDir/levelreview;
// with stateDir "" the recorder is not available.
func newHatRecorder(stateDir string, log *slog.Logger) *hatRecorder {
	r := &hatRecorder{log: log, jobs: make(chan recJob, recQueue), now: time.Now, pend: map[int]int{}, open: map[int]*recCall{}, nums: map[string]int{}}
	r.maxMB.Store(DefaultRecordMaxMB)
	r.days.Store(DefaultRecordDays)
	if stateDir == "" {
		return r
	}
	dir := filepath.Join(stateDir, recDirName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		r.lastErr = err.Error()
		log.Warn("level review: recordings not available", "err", err)
		return r
	}
	r.dir = dir
	r.load()
	return r
}

// available reports whether recordings can be kept at all.
func (r *hatRecorder) available() bool { return r != nil && r.dir != "" }

// set applies the settings: on or off, and the limits.
func (r *hatRecorder) set(on bool, maxMB, days int) {
	if r == nil {
		return
	}
	r.maxMB.Store(int64(min(max(maxMB, MinRecordMaxMB), MaxRecordMaxMB)))
	r.days.Store(int64(min(max(days, 1), MaxRecordDays)))
	r.on.Store(on && r.available())
	if r.available() {
		select {
		case r.jobs <- recJob{end: true, slot: -1}: // a housekeeping wake-up
		default:
		}
	}
}

func (r *hatRecorder) recording() bool { return r != nil && r.on.Load() }

// frame offers one frame of a call to the recorder. It never blocks: with a
// full queue the frame is dropped and counted, and the next one that gets
// through says how many were missed.
func (r *hatRecorder) frame(j recJob) {
	if !r.recording() {
		return
	}
	j.recMiss = r.pend[j.slot]
	select {
	case r.jobs <- j:
		r.pend[j.slot] = 0
	default:
		r.dropped.Add(1)
		r.pend[j.slot]++
	}
}

// end offers the end of a call, with what the meter knew. A full queue loses
// the call (counted).
func (r *hatRecorder) end(slot int, call uint64, h *RecHeader) {
	if !r.recording() {
		return
	}
	j := recJob{end: true, slot: slot, call: call, hdr: h, recMiss: r.pend[slot]}
	select {
	case r.jobs <- j:
	default:
		r.dropped.Add(1)
	}
	r.pend[slot] = 0
}

// run saves calls until ctx ends.
func (r *hatRecorder) run(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case j := <-r.jobs:
			switch {
			case j.slot < 0:
				r.enforce()
			case j.end:
				r.finish(j)
			default:
				r.add(j)
			}
		case <-tick.C:
			r.enforce()
		}
	}
}

// add takes one frame into its call.
func (r *hatRecorder) add(j recJob) {
	c := r.open[j.slot]
	if c != nil && c.call != j.call {
		delete(r.open, j.slot) // the end of that call never came
		c = nil
	}
	if c == nil {
		if len(r.open) >= recOpenMax {
			return
		}
		c = &recCall{call: j.call, h: RecHeader{Version: recHeaderVersion, Start: j.start, Mode: j.mode, Network: j.network, Slot: j.slot, TG: j.tg, StationKey: j.key}}
		r.open[j.slot] = c
	}
	n := len(c.buf) / recFrameLen
	if n >= RecMaxFrames {
		c.h.Truncated = true
		return
	}
	// Frames missing before this one: zero frames, marked lost.
	for i := 0; i < j.meterMiss+j.recMiss && n < RecMaxFrames; i++ {
		c.h.Lost = append(c.h.Lost, n)
		if i < j.meterMiss {
			c.h.MeterLost = append(c.h.MeterLost, n)
		}
		c.buf = append(c.buf, make([]byte, recFrameLen)...)
		n++
	}
	if n >= RecMaxFrames {
		c.h.Truncated = true
		return
	}
	c.buf = append(c.buf, j.frame[:]...)
}

// finish writes a call whose end came, when it is worth keeping.
func (r *hatRecorder) finish(j recJob) {
	c := r.open[j.slot]
	delete(r.open, j.slot)
	if c == nil || c.call != j.call || j.hdr == nil {
		return
	}
	h := *j.hdr
	h.Version, h.Start, h.Mode, h.Network, h.Slot, h.TG, h.StationKey = c.h.Version, c.h.Start, c.h.Mode, c.h.Network, c.h.Slot, c.h.TG, c.h.StationKey
	h.Lost, h.MeterLost, h.Truncated = c.h.Lost, c.h.MeterLost, c.h.Truncated
	for i := 0; i < j.recMiss && len(c.buf)/recFrameLen < RecMaxFrames; i++ { // frames lost at the very end
		h.Lost = append(h.Lost, len(c.buf)/recFrameLen)
		c.buf = append(c.buf, make([]byte, recFrameLen)...)
	}
	h.Frames = len(c.buf) / recFrameLen
	h.DurationMs = h.Frames * 20
	if h.Frames < RecMinFrames {
		return
	}
	if err := r.write(&h, c.buf); err != nil {
		r.setErr(err)
		r.log.Warn("level review: cannot save a call", "err", err)
		return
	}
	r.written.Add(1)
	r.enforce()
}

func (r *hatRecorder) setErr(err error) {
	r.mu.Lock()
	r.lastErr = ""
	if err != nil {
		r.lastErr = err.Error()
	}
	r.mu.Unlock()
}

// newID is a call's id: its start time and four random hex digits, unique among
// the recordings.
func (r *hatRecorder) newID(t time.Time) string {
	for {
		var b [2]byte
		_, _ = rand.Read(b[:])
		id := t.UTC().Format("20060102T150405") + "-" + hex.EncodeToString(b[:])
		r.mu.Lock()
		dup := false
		for _, e := range r.index {
			if e.h.ID == id {
				dup = true
				break
			}
		}
		r.mu.Unlock()
		if !dup {
			return id
		}
	}
}

// write saves one recording: the frames, then the header.
func (r *hatRecorder) write(h *RecHeader, frames []byte) error {
	h.ID = r.newID(h.Start)
	if err := writeAtomic(filepath.Join(r.dir, h.ID+".ambe"), frames); err != nil {
		return err
	}
	b, err := json.Marshal(h)
	if err != nil {
		return err
	}
	if err := writeAtomic(filepath.Join(r.dir, h.ID+".json"), b); err != nil {
		_ = os.Remove(filepath.Join(r.dir, h.ID+".ambe"))
		return err
	}
	r.mu.Lock()
	r.index = append(r.index, recEntry{h: *h, bytes: int64(len(frames) + len(b))})
	r.total += int64(len(frames) + len(b))
	sort.SliceStable(r.index, func(i, j int) bool { return r.index[i].h.Start.Before(r.index[j].h.Start) })
	r.mu.Unlock()
	return nil
}

// writeAtomic writes name through a temporary file (mode 0600).
func writeAtomic(name string, b []byte) error {
	tmp := name + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, name); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// load indexes the recordings on disk and removes what is not a complete
// recording (a frames file with no header, a temporary file).
func (r *hatRecorder) load() {
	ents, err := os.ReadDir(r.dir)
	if err != nil {
		r.lastErr = err.Error()
		return
	}
	have := map[string]bool{}
	for _, e := range ents {
		name := e.Name()
		switch {
		case strings.HasSuffix(name, ".tmp"):
			_ = os.Remove(filepath.Join(r.dir, name))
		case strings.HasSuffix(name, ".json") && ValidRecID(strings.TrimSuffix(name, ".json")):
			id := strings.TrimSuffix(name, ".json")
			b, err := os.ReadFile(filepath.Join(r.dir, name))
			var h RecHeader
			if err != nil || json.Unmarshal(b, &h) != nil || h.ID != id {
				continue
			}
			fi, err := os.Stat(filepath.Join(r.dir, id+".ambe"))
			if err != nil || fi.Size() != int64(h.Frames)*recFrameLen {
				continue
			}
			have[id] = true
			r.index = append(r.index, recEntry{h: h, bytes: fi.Size() + int64(len(b))})
			r.total += fi.Size() + int64(len(b))
		}
	}
	for _, e := range ents { // the leftovers
		name := e.Name()
		if id, ok := strings.CutSuffix(name, ".ambe"); ok && ValidRecID(id) && !have[id] {
			_ = os.Remove(filepath.Join(r.dir, name))
		}
		if id, ok := strings.CutSuffix(name, ".json"); ok && ValidRecID(id) && !have[id] {
			_ = os.Remove(filepath.Join(r.dir, name))
		}
	}
	sort.SliceStable(r.index, func(i, j int) bool { return r.index[i].h.Start.Before(r.index[j].h.Start) })
	r.loadNums()
	r.enforce()
}

// enforce deletes the calls older than the retention, then the oldest while
// the recordings are over the size cap.
func (r *hatRecorder) enforce() {
	if !r.available() {
		return
	}
	limit := r.maxMB.Load() << 20
	cut := r.now().Add(-time.Duration(r.days.Load()) * 24 * time.Hour)
	r.mu.Lock()
	var gone []string
	for len(r.index) > 0 && (r.index[0].h.Start.Before(cut) || r.total > limit) {
		e := r.index[0]
		r.index = r.index[1:]
		r.total -= e.bytes
		gone = append(gone, e.h.ID)
	}
	r.mu.Unlock()
	for _, id := range gone {
		r.removeFiles(id)
	}
}

func (r *hatRecorder) removeFiles(id string) {
	_ = os.Remove(filepath.Join(r.dir, id+".json"))
	_ = os.Remove(filepath.Join(r.dir, id+".ambe"))
}

// calls is the recordings, oldest first (a copy of the headers).
func (r *hatRecorder) calls() []RecHeader {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]RecHeader, len(r.index))
	for i, e := range r.index {
		out[i] = e.h
	}
	return out
}

// get is one recording's header.
func (r *hatRecorder) get(id string) (RecHeader, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range r.index {
		if e.h.ID == id {
			return e.h, true
		}
	}
	return RecHeader{}, false
}

// frames reads a recording's frames.
func (r *hatRecorder) frames(id string) ([][vocoder.AMBEBytes]byte, error) {
	if !ValidRecID(id) || !r.available() {
		return nil, errors.New("no such recording")
	}
	b, err := os.ReadFile(filepath.Join(r.dir, id+".ambe"))
	if err != nil {
		return nil, err
	}
	out := make([][vocoder.AMBEBytes]byte, len(b)/recFrameLen)
	for i := range out {
		copy(out[i][:], b[i*recFrameLen:])
	}
	return out, nil
}

// remove deletes one recording; false when there is none.
func (r *hatRecorder) remove(id string) bool {
	r.mu.Lock()
	found := false
	for i, e := range r.index {
		if e.h.ID == id {
			r.index = append(r.index[:i:i], r.index[i+1:]...)
			r.total -= e.bytes
			found = true
			break
		}
	}
	r.mu.Unlock()
	if found {
		r.removeFiles(id)
	}
	return found
}

// removeAll deletes every recording and returns how many.
func (r *hatRecorder) removeAll() int {
	r.mu.Lock()
	ids := make([]string, len(r.index))
	for i, e := range r.index {
		ids[i] = e.h.ID
	}
	r.index, r.total = nil, 0
	r.mu.Unlock()
	for _, id := range ids {
		r.removeFiles(id)
	}
	return len(ids)
}

// RecorderStatus is the recorder's state for the settings page.
type RecorderStatus struct {
	// Available is whether the node has a place to keep recordings.
	Available bool `json:"available"`
	// On is the setting (mmdvm.recordCalls).
	On          bool       `json:"on"`
	Calls       int        `json:"calls"`
	Bytes       int64      `json:"bytes"`
	MaxMB       int        `json:"maxMb"`
	Days        int        `json:"days"`
	Written     uint64     `json:"written"`
	Dropped     uint64     `json:"dropped"`
	QueueLen    int        `json:"queueLen"`
	Error       string     `json:"error,omitempty"`
	OldestStart *time.Time `json:"oldest,omitempty"`
}

func (r *hatRecorder) status() RecorderStatus {
	if r == nil {
		return RecorderStatus{}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	s := RecorderStatus{Available: r.available(), On: r.on.Load(), Calls: len(r.index), Bytes: r.total, MaxMB: int(r.maxMB.Load()), Days: int(r.days.Load()),
		Written: r.written.Load(), Dropped: r.dropped.Load(), QueueLen: len(r.jobs), Error: r.lastErr}
	if len(r.index) > 0 {
		t := r.index[0].h.Start
		s.OldestStart = &t
	}
	return s
}

// ---- anonymous numbers ----

// The numbers the web app shows for a station ("Station 17") and a talkgroup:
// the first time a key is seen it gets the next number, kept in
// levelreview/numbers.json under the key's salted hash (HMAC-SHA256 with a
// random salt that never leaves the node, in levelreview/salt). So the
// number is stable for as long as the salt is, and nothing the web app ever
// sees can be turned back into an ID or a callsign.

func (r *hatRecorder) loadNums() {
	sb, err := os.ReadFile(filepath.Join(r.dir, "salt"))
	if err != nil || len(sb) < 16 {
		sb = make([]byte, 32)
		_, _ = rand.Read(sb)
		if err := writeAtomic(filepath.Join(r.dir, "salt"), sb); err != nil {
			r.lastErr = err.Error()
		}
	}
	r.salt = sb
	if b, err := os.ReadFile(filepath.Join(r.dir, "numbers.json")); err == nil {
		_ = json.Unmarshal(b, &r.nums)
	}
}

// anon is the anonymous number of key in a namespace ("station" or "group"),
// 0 for an empty key.
func (r *hatRecorder) anon(space, key string) int {
	if key == "" || key == "0" {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.salt == nil {
		r.salt = make([]byte, 32)
		_, _ = rand.Read(r.salt)
	}
	m := hmac.New(sha256.New, r.salt)
	m.Write([]byte(space + "\x00" + key))
	h := space[:1] + hex.EncodeToString(m.Sum(nil)[:12])
	if n, ok := r.nums[h]; ok {
		return n
	}
	// Numbers count per namespace: the highest one in use plus one.
	next := 1
	for k, n := range r.nums {
		if k[0] == space[0] && n >= next {
			next = n + 1
		}
	}
	r.nums[h] = next
	if r.dir != "" {
		if b, err := json.Marshal(r.nums); err == nil {
			if err := writeAtomic(filepath.Join(r.dir, "numbers.json"), b); err != nil {
				r.lastErr = fmt.Sprint(err)
			}
		}
	}
	return next
}
