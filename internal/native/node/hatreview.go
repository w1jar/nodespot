package node

import (
	"bufio"
	"bytes"
	"container/list"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/dmr"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// The level review: the owner replays the recorded network calls (hatrec.go)
// at other leveler settings, listens to the result and rates it. The replay
// itself is hatreplay.go; this file is what the control op hat_review does.

const (
	// reviewCacheBytes bounds the decoded audio kept for replays (16 KB a
	// second of call).
	reviewCacheBytes = 64 << 20
	// reviewListMax is how many calls a list or a replay covers at most.
	reviewListMax = 500
	// RatingNoteMax is the longest note of a rating, in characters.
	RatingNoteMax = 200
	// reviewRatingsMax bounds the stored ratings (the oldest are dropped).
	reviewRatingsMax = 5000
	// reviewDecodeFail is how many failed decodes in a row stop a replay.
	reviewDecodeFail = 5
)

// Rating verdicts.
const (
	RateGood  = "good"
	RateQuiet = "quiet"
	RateLoud  = "loud"
)

// Rating is one rating of a call at some settings. It keeps a short copy of
// the replayed result, so it still means something after the recording is
// deleted.
type Rating struct {
	ID      string       `json:"id"`
	CallID  string       `json:"callId"`
	At      time.Time    `json:"at"`
	Verdict string       `json:"verdict"`
	Note    string       `json:"note,omitempty"`
	Params  LevelParams  `json:"params"`
	Mode    string       `json:"mode"`
	Caller  string       `json:"caller,omitempty"`
	Result  RatingResult `json:"result"`
}

// RatingResult is the replayed result a rating was given on.
type RatingResult struct {
	Start     string   `json:"start,omitempty"`
	HeldMs    int64    `json:"heldMs"`
	AvgGainDb float64  `json:"avgGainDb"`
	CallDbov  *float64 `json:"callDbov,omitempty"`
	OutDbov   *float64 `json:"outDbov,omitempty"`
}

// ReviewCall is one recorded call as the web app sees it: the caller (the
// callsign, or the station key's name when the recording has no callsign), its
// ID where the mode has one, and the talkgroup. Never any audio.
type ReviewCall struct {
	ID         string    `json:"id"`
	Start      time.Time `json:"start"`
	Mode       string    `json:"mode"`
	Network    string    `json:"network"`
	Slot       int       `json:"slot"`
	Caller     string    `json:"caller"`             // "": unknown
	CallerID   uint32    `json:"callerId,omitempty"` // DMR or NXDN ID; 0: none
	TG         uint32    `json:"tg"`                 // 0: none
	DurationMs int       `json:"durationMs"`
	Frames     int       `json:"frames"`
	LostFrames int       `json:"lostFrames"`
	Live       RecLive   `json:"live"`
	// Replay is the call at the settings asked for (replay op only).
	Replay  *ReplayResult `json:"replay,omitempty"`
	Ratings []Rating      `json:"ratings"`
}

// ModeStats is the spread of the calls' outgoing level in one mode.
type ModeStats struct {
	Mode   string  `json:"mode"`
	Calls  int     `json:"calls"`
	MeanDb float64 `json:"meanDbov"`
	StdDb  float64 `json:"stdDb"`
	MinDb  float64 `json:"minDbov"`
	MaxDb  float64 `json:"maxDbov"`
}

// RatingCounts counts ratings by verdict.
type RatingCounts struct {
	Good  int `json:"good"`
	Quiet int `json:"quiet"`
	Loud  int `json:"loud"`
}

// ReviewSummary is the summary at the top of the page.
type ReviewSummary struct {
	Calls int `json:"calls"`
	// Replay and Live are the spread of outDbov per mode (calls with a
	// decoded level only), at the chosen settings and as the node did it.
	Replay []ModeStats `json:"replay"`
	Live   []ModeStats `json:"live"`
	// Ratings counts all the ratings, Here those given at the chosen settings.
	Ratings RatingCounts `json:"ratings"`
	Here    RatingCounts `json:"ratingsHere"`
}

// ReviewList is the answer of the list and replay actions.
type ReviewList struct {
	Recorder RecorderStatus `json:"recorder"`
	// Defaults are the live leveler's settings (the constants), Params the
	// ones the replay used (replay op).
	Defaults LevelParams   `json:"defaults"`
	Params   LevelParams   `json:"params"`
	Calls    []ReviewCall  `json:"calls"`
	Summary  ReviewSummary `json:"summary"`
	// Skipped is how many calls a replay could not decode.
	Skipped int `json:"skipped,omitempty"`
}

// ReviewArgs is the argument of the hat_review op.
type ReviewArgs struct {
	// Action is list, replay, wav, play, rate, delete or export.
	Action  string       `json:"action"`
	ID      string       `json:"id,omitempty"`
	IDs     []string     `json:"ids,omitempty"`
	All     bool         `json:"all,omitempty"`
	Params  *LevelParams `json:"params,omitempty"`
	Verdict string       `json:"verdict,omitempty"`
	Note    string       `json:"note,omitempty"`
	Limit   int          `json:"limit,omitempty"`
}

// ReviewWAV is the answer of the wav action: a call at the settings, as audio.
type ReviewWAV struct {
	ID      string  `json:"id"`
	Seconds float64 `json:"seconds"`
	WAV     []byte  `json:"wav"`
}

// ReviewPlay is the answer of the play action.
type ReviewPlay struct {
	ID      string  `json:"id"`
	Seconds float64 `json:"seconds"`
	Started bool    `json:"started"`
}

// ReviewExport is what the export button saves: the numbers, the callers and
// talkgroups, and the ratings. No audio and no AMBE data. Version 3 names the
// caller and tg; versions 1 and 2 had anonymous station and group numbers.
type ReviewExport struct {
	Format      string    `json:"format"`
	Version     int       `json:"version"`
	ExportedAt  time.Time `json:"exportedAt"`
	NodeVersion string    `json:"nodeVersion"`
	// Live are the node's own settings now.
	Live ReviewLive `json:"live"`
	// Params are the settings the replayed numbers are at.
	Params   LevelParams   `json:"params"`
	Summary  ReviewSummary `json:"summary"`
	Calls    []ExportCall  `json:"calls"`
	Orphaned []Rating      `json:"ratingsOfDeletedCalls,omitempty"`
}

// ReviewLive is the node's leveler settings in an export.
type ReviewLive struct {
	Defaults    LevelParams `json:"defaults"`
	LevelerOn   bool        `json:"levelerOn"`
	MemoryOn    bool        `json:"memoryOn"`
	OutLevelDb  float64     `json:"outLevelDb"`
	HatMode     string      `json:"hatMode"`
	RecordMaxMB int         `json:"recordMaxMb"`
	RecordDays  int         `json:"recordDays"`
}

// ExportCall is one call in an export.
type ExportCall struct {
	ReviewCall
	// Curve is the call's decoded level per half second, before and after
	// leveling at Params.
	Curve []CurvePoint `json:"curve,omitempty"`
}

// ---- decoded audio of a recording ----

// reviewAudio is a recording's decoded frames.
type reviewAudio struct {
	pcm    []audio.Frame
	ok     []bool
	frames [][vocoder.AMBEBytes]byte
}

func (a *reviewAudio) size() int { return len(a.pcm) * audio.FrameSamples * 2 }

// reviewCache keeps the decoded audio of the most recently used recordings.
type reviewCache struct {
	mu    sync.Mutex
	order *list.List
	by    map[string]*list.Element
	bytes int
}

type reviewCacheEntry struct {
	id string
	a  *reviewAudio
}

func newReviewCache() *reviewCache {
	return &reviewCache{order: list.New(), by: map[string]*list.Element{}}
}

func (c *reviewCache) get(id string) *reviewAudio {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.by[id]; ok {
		c.order.MoveToFront(el)
		return el.Value.(*reviewCacheEntry).a
	}
	return nil
}

func (c *reviewCache) put(id string, a *reviewAudio) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.by[id]; ok {
		c.bytes -= el.Value.(*reviewCacheEntry).a.size()
		c.order.Remove(el)
	}
	c.by[id] = c.order.PushFront(&reviewCacheEntry{id, a})
	c.bytes += a.size()
	for c.bytes > reviewCacheBytes && c.order.Len() > 1 {
		el := c.order.Back()
		e := el.Value.(*reviewCacheEntry)
		c.order.Remove(el)
		delete(c.by, e.id)
		c.bytes -= e.a.size()
	}
}

func (c *reviewCache) drop(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if el, ok := c.by[id]; ok {
		c.bytes -= el.Value.(*reviewCacheEntry).a.size()
		c.order.Remove(el)
		delete(c.by, id)
	}
}

func (c *reviewCache) clear() {
	c.mu.Lock()
	c.order, c.by, c.bytes = list.New(), map[string]*list.Element{}, 0
	c.mu.Unlock()
}

// reviewer is the level review's state in the meter: its audio cache and the
// ratings. The replay itself holds no state.
type reviewer struct {
	run     sync.Mutex // one replay or render at a time
	cache   *reviewCache
	mu      sync.Mutex
	ratings []Rating
	loaded  bool
	playing atomic.Bool
}

func newReviewer() *reviewer { return &reviewer{cache: newReviewCache()} }

// ErrNoRecorder is returned when the node has nowhere to keep recordings.
var ErrNoRecorder = errors.New("this node keeps no call recordings (no state directory)")

// audioOf decodes a recording's frames with the software AMBE vocoder (or
// takes them from the cache).
func (e *Engine) reviewAudio(ctx context.Context, id string) (*reviewAudio, error) {
	m := e.hatLvl
	if a := m.rev.cache.get(id); a != nil {
		return a, nil
	}
	h, ok := m.rec.get(id)
	if !ok {
		return nil, errors.New("no such recording")
	}
	frames, err := m.rec.frames(id)
	if err != nil {
		return nil, err
	}
	if len(frames) != h.Frames {
		return nil, errors.New("the recording is damaged")
	}
	voc := e.ambeVocoder()
	if voc == nil {
		return nil, errors.New("the software AMBE vocoder is not available")
	}
	a := &reviewAudio{pcm: make([]audio.Frame, len(frames)), ok: make([]bool, len(frames)), frames: frames}
	lost := recSet(h.Lost)
	fails := 0
	for i, f := range frames {
		if lost[i] {
			continue
		}
		dctx, cancel := context.WithTimeout(ctx, hatDecodeTimeout*4)
		pcm, err := voc.Decode(dctx, f)
		cancel()
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if fails++; fails >= reviewDecodeFail {
				return nil, errors.New("the software AMBE vocoder is not answering")
			}
			continue
		}
		fails = 0
		a.pcm[i], a.ok[i] = audio.Frame(pcm), true
	}
	m.rev.cache.put(id, a)
	return a, nil
}

func recSet(l []int) map[int]bool {
	m := make(map[int]bool, len(l))
	for _, i := range l {
		m[i] = true
	}
	return m
}

// mkIn builds the replay input of a recording.
func mkIn(h RecHeader, a *reviewAudio, memLevel float64, hasMem bool) replayIn {
	n := len(a.frames)
	in := replayIn{call: 1, mode: h.Mode, frames: a.frames, noData: make([]bool, n), meterLost: make([]bool, n), pcm: a.pcm, ok: a.ok,
		powGap: h.GapPowDb, memLevel: memLevel, hasMem: hasMem}
	for _, ok := range a.ok {
		in.canDecode = in.canDecode || ok
	}
	for _, i := range h.Lost {
		if i >= 0 && i < n {
			in.noData[i] = true
		}
	}
	for _, i := range h.MeterLost {
		if i >= 0 && i < n {
			in.meterLost[i] = true
		}
	}
	return in
}

// ---- the station memory over a sequence of calls ----

// replayMemory is the station memory at the start of each call of calls
// (oldest first) at p, as the live memory would have been: a station's
// level is the average over its earlier calls (hatMemory.update) of the
// level each settled at (RecLive.LevelDbov), or, for a recording of the old
// leveler, its decoded or estimated level. A station already known when the
// recording began is seeded from the level the live memory gave its first
// recorded call. The calls' own levels are the
// live ones (the replay's memory does not depend on the settings, except its
// being on).
func replayMemory(p LevelParams, calls []RecHeader) map[string]float64 {
	out := map[string]float64{}
	if !p.MemoryOn {
		return out
	}
	mem := newHatMemory(HatMemoryMax)
	for _, h := range calls {
		key := h.StationKey
		if key == "" {
			continue
		}
		if lv, ok := mem.get(key); ok {
			out[h.ID] = lv
		} else if h.Live.MemoryDbov != nil {
			mem.update(key, *h.Live.MemoryDbov)
			out[h.ID] = *h.Live.MemoryDbov
		} else if h.Live.MemoryEstDbov != nil {
			mem.update(key, *h.Live.MemoryEstDbov)
			out[h.ID] = *h.Live.MemoryEstDbov
		}
		if !h.Live.Decided || h.Live.Failed != "" {
			continue // a call the leveler stopped on is never remembered
		}
		lost := len(h.Lost)
		good := (h.DecodeFail+lost)*10 <= h.Frames+lost
		switch {
		case h.Live.LevelDbov != nil:
			mem.update(key, *h.Live.LevelDbov)
		case h.Live.CallDbov != nil && good:
			mem.update(key, *h.Live.CallDbov)
		case h.Live.Start == "" && h.Live.By != "":
			mem.update(key, h.Live.EstimateDbov)
		}
	}
	return out
}

// ---- the actions ----

func (e *Engine) reviewReady() (*hatMeter, error) {
	m := e.hatLvl
	if m == nil {
		return nil, errors.New("this node has no DMR, YSF or NXDN hat")
	}
	return m, nil
}

// HatReview does one action of the level review (the hat_review op).
func (e *Engine) HatReview(ctx context.Context, a ReviewArgs) (any, error) {
	m, err := e.reviewReady()
	if err != nil {
		return nil, err
	}
	if !m.rec.available() {
		if a.Action == "list" || a.Action == "" {
			return &ReviewList{Recorder: m.rec.status(), Defaults: DefaultLevelParams(), Params: DefaultLevelParams(), Calls: []ReviewCall{},
				Summary: ReviewSummary{Replay: []ModeStats{}, Live: []ModeStats{}}}, nil
		}
		return nil, ErrNoRecorder
	}
	p := DefaultLevelParams()
	if a.Params != nil {
		p = a.Params.Clamped()
	}
	switch a.Action {
	case "list", "":
		return e.reviewList(ctx, m, p, a, false)
	case "replay":
		return e.reviewList(ctx, m, p, a, true)
	case "wav":
		return e.reviewWAV(ctx, m, p, a.ID)
	case "play":
		return e.reviewPlay(ctx, m, p, a.ID)
	case "rate":
		return e.reviewRate(ctx, m, p, a)
	case "delete":
		return e.reviewDelete(m, a)
	case "export":
		return e.reviewExport(ctx, m, p, a)
	}
	return nil, fmt.Errorf("unknown level review action %q", a.Action)
}

// selected is the recordings an action covers: the ids named, else the
// newest limit of them, returned oldest first.
func (m *hatMeter) selected(a ReviewArgs) []RecHeader {
	all := m.rec.calls()
	if len(a.IDs) > 0 {
		want := map[string]bool{}
		for _, id := range a.IDs {
			want[id] = true
		}
		out := all[:0:0]
		for _, h := range all {
			if want[h.ID] {
				out = append(out, h)
			}
		}
		return out
	}
	limit := a.Limit
	if limit <= 0 || limit > reviewListMax {
		limit = reviewListMax
	}
	if len(all) > limit {
		all = all[len(all)-limit:]
	}
	return all
}

// reviewExportVersion is ReviewExport.Version.
const reviewExportVersion = 3

// reviewCaller is who made a recording's call, the way the live leveler's log
// names it (its "caller": the station key without the mode prefix), and the
// caller's ID where the mode has one. A recording that has the callsign the
// call carried names the DMR or NXDN caller by it; older ones have the key
// only (the ID on DMR and NXDN, the callsign on YSF).
func reviewCaller(h RecHeader) (caller string, id uint32) {
	caller = h.StationKey
	if i := strings.IndexByte(caller, ':'); i >= 0 {
		caller = caller[i+1:]
	}
	caller = cleanCall(caller)
	if h.Mode == HatModeYSF {
		return caller, 0
	}
	id = h.SrcID
	if id == 0 {
		if n, err := strconv.ParseUint(caller, 10, 32); err == nil {
			id = uint32(n)
		}
	}
	if cs := cleanCall(h.Src); cs != "" {
		caller = cs
	}
	return caller, id
}

// cleanCall keeps what a callsign can hold (letters, digits, "/" and "-"), at
// most 16 characters, in upper case.
func cleanCall(s string) string {
	var b []rune
	for _, r := range strings.ToUpper(strings.TrimSpace(s)) {
		if r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '/' || r == '-' {
			b = append(b, r)
		}
		if len(b) == 16 {
			break
		}
	}
	return string(b)
}

// csvField is a CSV text field: callers hold only what cleanCall allows, so no
// quoting is needed.
func csvField(s string) string { return cleanCall(s) }

// csvID is an ID or talkgroup for the CSV, empty for none.
func csvID(n uint32) string {
	if n == 0 {
		return ""
	}
	return strconv.FormatUint(uint64(n), 10)
}

// view is a recording as the web app sees it.
func (m *hatMeter) view(h RecHeader, ratings map[string][]Rating) ReviewCall {
	caller, id := reviewCaller(h)
	c := ReviewCall{ID: h.ID, Start: h.Start, Mode: h.Mode, Network: h.Network, Slot: h.Slot, Caller: caller, CallerID: id, TG: h.TG,
		DurationMs: h.DurationMs, Frames: h.Frames, LostFrames: len(h.Lost), Live: h.Live, Ratings: []Rating{}}
	if r := ratings[h.ID]; len(r) > 0 {
		c.Ratings = r
	}
	return c
}

// ratingsByCall are the stored ratings by call id, oldest first.
func (m *hatMeter) ratingsByCall() map[string][]Rating {
	m.rev.load(m.rec)
	m.rev.mu.Lock()
	defer m.rev.mu.Unlock()
	out := map[string][]Rating{}
	for _, r := range m.rev.ratings {
		out[r.CallID] = append(out[r.CallID], r)
	}
	return out
}

func (e *Engine) reviewList(ctx context.Context, m *hatMeter, p LevelParams, a ReviewArgs, replay bool) (*ReviewList, error) {
	rs := m.ratingsByCall()
	sel := m.selected(a)
	out := &ReviewList{Recorder: m.rec.status(), Defaults: DefaultLevelParams(), Params: p, Calls: make([]ReviewCall, 0, len(sel))}
	var mem map[string]float64
	if replay {
		m.rev.run.Lock()
		defer m.rev.run.Unlock()
		mem = replayMemory(p, m.rec.calls()) // the memory over every recorded call, not only these
	}
	for _, h := range sel {
		c := m.view(h, rs)
		if replay {
			au, err := e.reviewAudio(ctx, h.ID)
			if err != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				out.Skipped++
				continue
			}
			lv, has := mem[h.ID]
			res := e.replayOne(p, h, au, lv, has)
			c.Replay = &res
		}
		out.Calls = append(out.Calls, c)
	}
	out.Summary = summarize(out.Calls, p, m.allRatings())
	// Newest first, as the page lists them.
	sort.SliceStable(out.Calls, func(i, j int) bool { return out.Calls[i].Start.After(out.Calls[j].Start) })
	return out, nil
}

// replayOne replays a recording at p and fills in its levels.
func (e *Engine) replayOne(p LevelParams, h RecHeader, au *reviewAudio, memLevel float64, hasMem bool) ReplayResult {
	res, _ := replayCall(p, mkIn(h, au, memLevel, hasMem))
	if db, ok := callP56(au.pcm, au.ok, nil); ok {
		c := round1(db)
		res.CallDbov = &c
		out := round1(db + res.AvgGainDb)
		res.OutDbov = &out
	}
	if db, ok := callP56(au.pcm, au.ok, res.GainDb); ok {
		v := round1(db)
		res.LeveledDbov = &v
	}
	return res
}

// summarize is the summary of calls (at p when they carry a replay).
func summarize(calls []ReviewCall, p LevelParams, all []Rating) ReviewSummary {
	s := ReviewSummary{Calls: len(calls), Replay: []ModeStats{}, Live: []ModeStats{}}
	replay, live := map[string][]float64{}, map[string][]float64{}
	for _, c := range calls {
		if c.Live.OutDbov != nil {
			live[c.Mode] = append(live[c.Mode], *c.Live.OutDbov)
		}
		if c.Replay != nil && c.Replay.OutDbov != nil {
			replay[c.Mode] = append(replay[c.Mode], *c.Replay.OutDbov)
		}
	}
	s.Replay, s.Live = modeStats(replay), modeStats(live)
	for _, r := range all {
		bump(&s.Ratings, r.Verdict)
		if r.Params == p {
			bump(&s.Here, r.Verdict)
		}
	}
	return s
}

func bump(c *RatingCounts, v string) {
	switch v {
	case RateGood:
		c.Good++
	case RateQuiet:
		c.Quiet++
	case RateLoud:
		c.Loud++
	}
}

func modeStats(by map[string][]float64) []ModeStats {
	out := []ModeStats{}
	for mode, v := range by {
		st := ModeStats{Mode: mode, Calls: len(v), MinDb: v[0], MaxDb: v[0]}
		var sum float64
		for _, x := range v {
			sum += x
			st.MinDb, st.MaxDb = min(st.MinDb, x), max(st.MaxDb, x)
		}
		st.MeanDb = sum / float64(len(v))
		var q float64
		for _, x := range v {
			q += (x - st.MeanDb) * (x - st.MeanDb)
		}
		st.StdDb = math.Sqrt(q / float64(len(v)))
		st.MeanDb, st.StdDb, st.MinDb, st.MaxDb = round1(st.MeanDb), round1(st.StdDb), round1(st.MinDb), round1(st.MaxDb)
		out = append(out, st)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Mode < out[j].Mode })
	return out
}

func (m *hatMeter) allRatings() []Rating {
	m.rev.load(m.rec)
	m.rev.mu.Lock()
	defer m.rev.mu.Unlock()
	return append([]Rating(nil), m.rev.ratings...)
}

// replayOneByID replays one call by id at p, with the memory of the calls before it.
func (e *Engine) replayByID(ctx context.Context, m *hatMeter, p LevelParams, id string) (RecHeader, *reviewAudio, ReplayResult, error) {
	if !ValidRecID(id) {
		return RecHeader{}, nil, ReplayResult{}, errors.New("no such recording")
	}
	h, ok := m.rec.get(id)
	if !ok {
		return h, nil, ReplayResult{}, errors.New("no such recording")
	}
	au, err := e.reviewAudio(ctx, id)
	if err != nil {
		return h, nil, ReplayResult{}, err
	}
	mem := replayMemory(p, m.rec.calls())
	lv, has := mem[id]
	return h, au, e.replayOne(p, h, au, lv, has), nil
}

// leveledFrames is the call's frames with the replayed gains applied in the
// AMBE domain (dmr.GainAdjuster, the way the driver levels a call on its way
// to the radio), one gain per frame.
func leveledFrames(frames [][vocoder.AMBEBytes]byte, gain []float32) [][vocoder.AMBEBytes]byte {
	adj := dmr.NewGainShift(0)
	out := make([][vocoder.AMBEBytes]byte, len(frames))
	for i, f := range frames {
		adj.SetShift(float64(gain[i]))
		out[i] = [vocoder.AMBEBytes]byte(adj.Adjust(dmr.AMBE(f)))
	}
	return out
}

func (e *Engine) reviewWAV(ctx context.Context, m *hatMeter, p LevelParams, id string) (*ReviewWAV, error) {
	m.rev.run.Lock()
	defer m.rev.run.Unlock()
	h, au, res, err := e.replayByID(ctx, m, p, id)
	if err != nil {
		return nil, err
	}
	voc := e.ambeVocoder()
	lf := leveledFrames(au.frames, res.GainDb)
	lost := recSet(h.Lost)
	pcm := make([]int16, 0, len(lf)*vocoder.PCMSamples)
	for i, f := range lf {
		if lost[i] {
			pcm = append(pcm, make([]int16, vocoder.PCMSamples)...)
			continue
		}
		dctx, cancel := context.WithTimeout(ctx, hatDecodeTimeout*4)
		d, err := voc.Decode(dctx, f)
		cancel()
		if err != nil {
			return nil, fmt.Errorf("the software AMBE vocoder failed: %w", err)
		}
		pcm = append(pcm, d[:]...)
	}
	return &ReviewWAV{ID: id, Seconds: float64(len(lf)) * audio.FrameDuration.Seconds(), WAV: audio.EncodeWAV(pcm)}, nil
}

// reviewPlay keys the hat and sends the leveled call to the radio as an
// announcement: a call from the node to its own radio, never to a network.
// It refuses when the channel is busy, and returns once the call is on the
// air (it plays on).
func (e *Engine) reviewPlay(ctx context.Context, m *hatMeter, p LevelParams, id string) (*ReviewPlay, error) {
	ann, ok := e.o.RF.(announcer)
	if !ok {
		return nil, errors.New("this node has no hat to play on")
	}
	if !m.rev.playing.CompareAndSwap(false, true) {
		return nil, errors.New("a call is already playing")
	}
	started := false
	defer func() {
		if !started {
			m.rev.playing.Store(false)
		}
	}()
	m.rev.run.Lock()
	h, au, res, err := e.replayByID(ctx, m, p, id)
	m.rev.run.Unlock()
	if err != nil {
		return nil, err
	}
	call, ok := e.hatCall(nil, e.activeInstance())
	if !ok {
		return nil, errors.New("no call to play on: set the station's DMR ID or link a mode")
	}
	call.Frames = make([][]byte, 0, announceLeadIn+len(au.frames))
	for range announceLeadIn {
		s := vocoder.SilenceAMBE
		call.Frames = append(call.Frames, s[:])
	}
	lost := recSet(h.Lost)
	for i, f := range leveledFrames(au.frames, res.GainDb) {
		if lost[i] {
			f = vocoder.SilenceAMBE
		}
		b := f
		call.Frames = append(call.Frames, b[:])
	}
	secs := float64(len(call.Frames)) * audio.FrameDuration.Seconds()
	done := make(chan error, 1)
	started = true
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		defer m.rev.playing.Store(false)
		done <- ann.Announce(e.ctx, call)
	}()
	// A busy channel answers at once; anything later is the call playing.
	select {
	case err := <-done:
		if errors.Is(err, rf.ErrNoticeBusy) {
			return nil, errors.New("the channel is busy: try again when it is free")
		}
		if err != nil {
			return nil, err
		}
	case <-time.After(400 * time.Millisecond):
	case <-ctx.Done():
	}
	return &ReviewPlay{ID: id, Seconds: secs, Started: true}, nil
}

func (e *Engine) reviewRate(ctx context.Context, m *hatMeter, p LevelParams, a ReviewArgs) (*Rating, error) {
	switch a.Verdict {
	case RateGood, RateQuiet, RateLoud:
	default:
		return nil, errors.New("verdict must be good, quiet or loud")
	}
	note := strings.TrimSpace(a.Note)
	if r := []rune(note); len(r) > RatingNoteMax {
		note = string(r[:RatingNoteMax])
	}
	m.rev.run.Lock()
	h, _, res, err := e.replayByID(ctx, m, p, a.ID)
	m.rev.run.Unlock()
	if err != nil {
		return nil, err
	}
	caller, _ := reviewCaller(h)
	var idb [4]byte
	_, _ = rand.Read(idb[:])
	r := Rating{ID: fmt.Sprintf("%x", idb), CallID: h.ID, At: e.now().UTC(), Verdict: a.Verdict, Note: note, Params: p, Mode: h.Mode,
		Caller: caller,
		Result: RatingResult{Start: res.Start, HeldMs: res.HeldMs, AvgGainDb: res.AvgGainDb, CallDbov: res.CallDbov, OutDbov: res.OutDbov}}
	if err := m.rev.addRating(m.rec, r); err != nil {
		return nil, err
	}
	return &r, nil
}

func (e *Engine) reviewDelete(m *hatMeter, a ReviewArgs) (any, error) {
	switch {
	case a.All:
		n := m.rec.removeAll()
		m.rev.cache.clear()
		return map[string]int{"deleted": n}, nil
	case ValidRecID(a.ID):
		if !m.rec.remove(a.ID) {
			return nil, errors.New("no such recording")
		}
		m.rev.cache.drop(a.ID)
		return map[string]int{"deleted": 1}, nil
	}
	return nil, errors.New("name a recording or all")
}

func (e *Engine) reviewExport(ctx context.Context, m *hatMeter, p LevelParams, a ReviewArgs) (*ReviewExport, error) {
	m.rev.run.Lock()
	defer m.rev.run.Unlock()
	rs := m.ratingsByCall()
	sel := m.selected(a)
	mem := replayMemory(p, m.rec.calls())
	mc := e.cfg.Station.Radio.MMDVM.Resolved()
	exp := &ReviewExport{Format: "nodespot-level-review", Version: reviewExportVersion, ExportedAt: e.now().UTC(), NodeVersion: ctl.Version, Params: p, Calls: []ExportCall{},
		Live: ReviewLive{Defaults: DefaultLevelParams(), LevelerOn: mc.LevelerOn, MemoryOn: mc.LevelerMemoryOn, OutLevelDb: mc.OutLevelDb, HatMode: mc.HatMode,
			RecordMaxMB: mc.RecordMaxMB, RecordDays: mc.RecordDays}}
	var calls []ReviewCall
	seen := map[string]bool{}
	for _, h := range sel {
		au, err := e.reviewAudio(ctx, h.ID)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			continue
		}
		est, has := mem[h.ID]
		res := e.replayOne(p, h, au, est, has)
		c := m.view(h, rs)
		c.Replay = &res
		calls = append(calls, c)
		seen[h.ID] = true
		exp.Calls = append(exp.Calls, ExportCall{ReviewCall: c, Curve: levelCurve(au.pcm, au.ok, res.GainDb)})
	}
	all := m.allRatings()
	for _, r := range all {
		if _, live := m.rec.get(r.CallID); !live {
			exp.Orphaned = append(exp.Orphaned, r)
		}
	}
	exp.Summary = summarize(calls, p, all)
	return exp, nil
}

// ---- ratings on disk ----

// load reads the ratings file once.
func (r *reviewer) load(rec *hatRecorder) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.loaded || !rec.available() {
		return
	}
	r.loaded = true
	f, err := os.Open(filepath.Join(rec.dir, "ratings.jsonl"))
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var x Rating
		if json.Unmarshal(sc.Bytes(), &x) == nil && x.CallID != "" {
			r.ratings = append(r.ratings, x)
		}
	}
}

func (r *reviewer) addRating(rec *hatRecorder, x Rating) error {
	r.load(rec)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ratings = append(r.ratings, x)
	if len(r.ratings) > reviewRatingsMax {
		r.ratings = r.ratings[len(r.ratings)-reviewRatingsMax:]
	}
	var buf bytes.Buffer
	for _, y := range r.ratings {
		b, _ := json.Marshal(y)
		buf.Write(b)
		buf.WriteByte('\n')
	}
	return writeAtomic(filepath.Join(rec.dir, "ratings.jsonl"), buf.Bytes())
}

// ReviewCSV is the export as CSV: one row per call.
func ReviewCSV(x *ReviewExport) []byte {
	var b bytes.Buffer
	b.WriteString("id,start,mode,network,caller,caller_id,tg,duration_ms,lost_frames," +
		"live_start,live_held_ms,live_avg_gain_db,live_min_gain_db,live_max_gain_db,live_limited_ms,live_call_dbov,live_out_dbov," +
		"replay_start,replay_held_ms,replay_avg_gain_db,replay_min_gain_db,replay_max_gain_db,replay_limited_ms,replay_hold,replay_call_dbov,replay_out_dbov,replay_leveled_dbov,ratings\n")
	f := func(p *float64) string {
		if p == nil {
			return ""
		}
		return fmt.Sprint(*p)
	}
	for _, c := range x.Calls {
		var rr []string
		for _, r := range c.Ratings {
			rr = append(rr, r.Verdict)
		}
		rp := c.Replay
		if rp == nil {
			rp = &ReplayResult{}
		}
		fmt.Fprintf(&b, "%s,%s,%s,%s,%s,%s,%s,%d,%d,%s,%d,%v,%v,%v,%d,%s,%s,%s,%d,%v,%v,%v,%d,%s,%s,%s,%s,%s\n", c.ID, c.Start.UTC().Format(time.RFC3339), c.Mode, c.Network, csvField(c.Caller), csvID(c.CallerID), csvID(c.TG),
			c.DurationMs, c.LostFrames, liveStart(c.Live), c.Live.HeldMs, c.Live.AvgGainDb, c.Live.MinGainDb, c.Live.MaxGainDb, c.Live.LimitedMs, f(c.Live.CallDbov), f(c.Live.OutDbov),
			rp.Start, rp.HeldMs, rp.AvgGainDb, rp.MinGainDb, rp.MaxGainDb, rp.LimitedMs, rp.Hold, f(rp.CallDbov), f(rp.OutDbov), f(rp.LeveledDbov), strings.Join(rr, " "))
	}
	return b.Bytes()
}

// liveStart is how a recorded call began: its start, or, for a recording of
// the old leveler, the estimator that decided it (by).
func liveStart(l RecLive) string {
	if l.Start != "" {
		return l.Start
	}
	return l.By
}
