package node

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/bmapi"
)

// BrandMeister statics follow the hotspot's login type. BrandMeister stores
// a duplex hotspot's statics per slot (1 and 2) and a simplex hotspot's on
// bmapi.SimplexSlot, and it does not deliver statics stored on the other
// kind's slots. The login is simplex on a simplex hat and on a duplex hat in
// Split timeslots (each network then sees a simplex hotspot), duplex
// otherwise (bmTarget.duplex).
//
// So the node remembers the duplex timeslot of each static (bmMem, kept in
// BMStaticsFile). It learns the list whenever it reads the statics while the
// login is duplex, and when the user adds or removes one through the node.
// When a login does not match the slots BrandMeister has (checked after each
// login, bmStaticsStep), and an API key is set, bmStaticsSync moves them:
//
//   - to simplex: every static on slot 1 or 2 is added on slot 0 (once, even
//     when it is on both slots) and removed from 1 and 2. The remembered
//     slots stay.
//   - to duplex: every static on slot 0 is added on its remembered slot or
//     slots (TS2 when none is remembered) and removed from slot 0.
//
// A static added while simplex has no remembered slot; one removed while
// simplex is forgotten. A move adds before it removes and each step is
// idempotent, so running it twice, or after a failure half way, changes
// nothing it should not and never loses a static. Without a key nothing is
// moved; the card flags the statics on the wrong slot (bmapi.Subscription.WrongSlot).

// BMStaticsFile is the name of the file, next to the node config, that holds
// the remembered timeslots of the BrandMeister statics.
const BMStaticsFile = "bmstatics.json"

const bmStaticsVersion = 1

// bmStaticsRetry is how soon a failed sync is tried again while the mode
// stays logged in (it is also tried at every login).
const bmStaticsRetry = 5 * time.Minute

// bmNoteTTL is how long the card keeps the note of what a sync moved.
const bmNoteTTL = 24 * time.Hour

// slotBits is a set of duplex timeslots: bit 1 is TS1, bit 2 is TS2.
type slotBits uint8

const (
	bitTS1 slotBits = 1 << 1
	bitTS2 slotBits = 1 << 2
)

func bitOf(slot int) slotBits {
	if slot == 1 || slot == 2 {
		return 1 << uint(slot)
	}
	return 0
}

func (b slotBits) has(slot int) bool { return b&bitOf(slot) != 0 }

// list is the slots in b, ascending.
func (b slotBits) list() []int {
	var out []int
	for _, s := range []int{1, 2} {
		if b.has(s) {
			out = append(out, s)
		}
	}
	return out
}

// bmMemory is the remembered duplex timeslots: device ID, then talkgroup.
type bmMemory map[uint32]map[int]slotBits

type bmMemEntry struct {
	TG    int   `json:"tg"`
	Slots []int `json:"slots"`
}

type bmMemFile struct {
	Version int                     `json:"version"`
	Devices map[string][]bmMemEntry `json:"devices,omitempty"`
}

func loadBMMemory(path string) (bmMemory, error) {
	out := bmMemory{}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) || (err == nil && len(strings.TrimSpace(string(b))) == 0) {
		return out, nil
	}
	if err != nil {
		return out, fmt.Errorf("read %s: %w", path, err)
	}
	var f bmMemFile
	if err := json.Unmarshal(b, &f); err != nil {
		return out, fmt.Errorf("%s: %w", path, err)
	}
	for id, list := range f.Devices {
		n, err := strconv.ParseUint(id, 10, 32)
		if err != nil {
			continue
		}
		for _, en := range list {
			var bits slotBits
			for _, s := range en.Slots {
				bits |= bitOf(s)
			}
			if en.TG < 1 || bits == 0 {
				continue
			}
			if out[uint32(n)] == nil {
				out[uint32(n)] = map[int]slotBits{}
			}
			out[uint32(n)][en.TG] |= bits
		}
	}
	return out, nil
}

func saveBMMemory(path string, m bmMemory) error {
	f := bmMemFile{Version: bmStaticsVersion, Devices: map[string][]bmMemEntry{}}
	for id, tgs := range m {
		var list []bmMemEntry
		for tg, bits := range tgs {
			if bits != 0 {
				list = append(list, bmMemEntry{TG: tg, Slots: bits.list()})
			}
		}
		sort.Slice(list, func(i, j int) bool { return list[i].TG < list[j].TG })
		if len(list) > 0 {
			f.Devices[strconv.FormatUint(uint64(id), 10)] = list
		}
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", BMStaticsFile, err)
	}
	return writeFileAtomic(path, append(b, '\n'))
}

// bmStaticsPath is where the memory is kept: BMStaticsPath, else next to the
// config file; "" keeps it in memory only.
func (o Options) bmStaticsPath() string {
	if o.BMStaticsPath != "" {
		return o.BMStaticsPath
	}
	if o.ConfigPath != "" {
		return filepath.Join(filepath.Dir(o.ConfigPath), BMStaticsFile)
	}
	return ""
}

// bmMemState is the engine's memory and what its last sync did.
type bmMemState struct {
	mu       sync.Mutex // guards mem, note, noteAt, syncedAt
	mem      bmMemory
	note     string
	noteAt   time.Time
	syncedAt time.Time
	// syncMu serializes the moves with the card's static changes.
	syncMu sync.Mutex
}

// saveLocked writes the memory; a failure is logged, the memory in RAM stays.
func (e *Engine) bmMemSaveLocked() {
	p := e.o.bmStaticsPath()
	if p == "" {
		return
	}
	if err := saveBMMemory(p, e.bmm.mem); err != nil {
		e.log.Warn("BrandMeister: could not save the remembered timeslots of the statics", "err", err)
	}
}

// bmMemLearn makes the memory of device id the statics on slot 1 and 2 of
// subs (a read while the login is duplex). It does nothing while slot 0
// statics are listed (a move back to duplex is pending, and the list is not
// the duplex one yet) or within two minutes of a move (a profile can lag).
func (e *Engine) bmMemLearn(id uint32, subs []bmapi.Subscription) {
	m := &e.bmm
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.syncedAt.IsZero() && e.o.Now().Sub(m.syncedAt) < 2*time.Minute {
		return
	}
	learned := map[int]slotBits{}
	for _, s := range subs {
		if s.Kind != bmapi.KindStatic {
			continue
		}
		if s.Slot == bmapi.SimplexSlot {
			return
		}
		learned[s.Talkgroup] |= bitOf(s.Slot)
	}
	if sameMem(m.mem[id], learned) {
		return
	}
	if m.mem == nil {
		m.mem = bmMemory{}
	}
	m.mem[id] = learned
	e.bmMemSaveLocked()
}

func sameMem(a, b map[int]slotBits) bool {
	n := 0
	for tg, bits := range a {
		if bits == 0 {
			continue
		}
		n++
		if b[tg] != bits {
			return false
		}
	}
	for _, bits := range b {
		if bits != 0 {
			n--
		}
	}
	return n == 0
}

// bmMemChange applies a static change the user made through the node (after
// BrandMeister accepted it). duplex tells the login type it was made in.
func (e *Engine) bmMemChange(id uint32, duplex, add bool, slot, group int) {
	m := &e.bmm
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.mem == nil {
		m.mem = bmMemory{}
	}
	cur := m.mem[id]
	if cur == nil {
		cur = map[int]slotBits{}
		m.mem[id] = cur
	}
	before := cur[group]
	switch {
	case duplex && add:
		cur[group] |= bitOf(slot)
	case duplex:
		cur[group] &^= bitOf(slot)
	case !add:
		delete(cur, group) // removed while simplex: forgotten
	}
	if cur[group] == 0 {
		delete(cur, group)
	}
	if cur[group] != before {
		e.bmMemSaveLocked()
	}
}

// bmMemOf is a copy of the remembered slots of device id.
func (e *Engine) bmMemOf(id uint32) map[int]slotBits {
	m := &e.bmm
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[int]slotBits{}
	for tg, b := range m.mem[id] {
		out[tg] = b
	}
	return out
}

// bmStaticsNote is the note of the last sync for the card ("" once old).
func (e *Engine) bmStaticsNote() string {
	m := &e.bmm
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.note == "" || e.o.Now().Sub(m.noteAt) > bmNoteTTL {
		return ""
	}
	return m.note
}

func (e *Engine) bmSetNote(text string) {
	m := &e.bmm
	m.mu.Lock()
	m.note, m.noteAt = text, e.o.Now()
	m.mu.Unlock()
}

// bmWrongSlot is true when a static on slot is one BrandMeister does not
// deliver for the login type.
func bmWrongSlot(duplex bool, slot int) bool {
	if duplex {
		return slot == bmapi.SimplexSlot
	}
	return slot != bmapi.SimplexSlot
}

// bmSlotsText is "TS1", "TS1, TS2".
func bmSlotsText(b slotBits) string {
	var p []string
	for _, s := range b.list() {
		p = append(p, "TS"+strconv.Itoa(s))
	}
	return strings.Join(p, ", ")
}

// bmMove is one talkgroup moved by a sync, with its duplex timeslots.
type bmMove struct {
	tg    int
	slots slotBits
}

func bmMovesText(moves []bmMove) string {
	p := make([]string, 0, len(moves))
	for _, m := range moves {
		p = append(p, fmt.Sprintf("TG %d (%s)", m.tg, bmSlotsText(m.slots)))
	}
	return strings.Join(p, ", ")
}

func bmStaticsCount(n int) string {
	if n == 1 {
		return "1 static"
	}
	return strconv.Itoa(n) + " statics"
}

// bmStaticsSync makes the statics BrandMeister has match the login type (see
// the top of this file). It needs the API key and does nothing without one.
// A failure leaves what was done in place (and in the memory) and returns the
// error; the next call goes on from there.
func (e *Engine) bmStaticsSync(ctx context.Context) error {
	t, err := e.bmTarget()
	if err != nil || t.key == "" {
		return nil
	}
	m := &e.bmm
	m.syncMu.Lock()
	defer m.syncMu.Unlock()
	cl := e.bmClient()
	statics, err := cl.Statics(ctx, t.id)
	if err != nil {
		return fmt.Errorf("read the statics: %w", err)
	}
	on := map[int]slotBits{} // talkgroup -> the duplex slots it is on
	zero := map[int]bool{}   // talkgroup -> on slot 0
	for _, s := range statics {
		if s.Kind != bmapi.KindStatic {
			continue
		}
		if s.Slot == bmapi.SimplexSlot {
			zero[s.Talkgroup] = true
		} else {
			on[s.Talkgroup] |= bitOf(s.Slot)
		}
	}
	if t.duplex {
		return e.bmToDuplex(ctx, t, on, zero)
	}
	return e.bmToSimplex(ctx, t, on, zero)
}

func sortedTGs[V any](m map[int]V) []int {
	out := make([]int, 0, len(m))
	for tg := range m {
		out = append(out, tg)
	}
	sort.Ints(out)
	return out
}

// bmToSimplex moves the statics of slot 1 and 2 to slot 0.
func (e *Engine) bmToSimplex(ctx context.Context, t bmTarget, on map[int]slotBits, zero map[int]bool) error {
	if len(on) == 0 {
		return nil
	}
	// Remember where they were before touching BrandMeister (the memory may
	// never have seen them: the first read can be a simplex login).
	m := &e.bmm
	m.mu.Lock()
	if m.mem == nil {
		m.mem = bmMemory{}
	}
	if m.mem[t.id] == nil {
		m.mem[t.id] = map[int]slotBits{}
	}
	for tg, b := range on {
		m.mem[t.id][tg] |= b
	}
	e.bmMemSaveLocked()
	m.mu.Unlock()

	cl := e.bmClient()
	var moved []bmMove
	var ferr error
loop:
	for _, tg := range sortedTGs(on) {
		if !zero[tg] {
			if err := cl.AddStatic(ctx, t.key, t.id, bmapi.SimplexSlot, tg); err != nil {
				ferr = bmStaticRefusal(tg, err)
				break loop
			}
		}
		for _, s := range on[tg].list() {
			if err := cl.RemoveStatic(ctx, t.key, t.id, s, tg); err != nil {
				ferr = fmt.Errorf("remove TG %d from TS%d: %w", tg, s, err)
				break loop
			}
		}
		moved = append(moved, bmMove{tg, on[tg]})
	}
	e.bmSynced(ctx, t, moved, "to the simplex slot")
	return ferr
}

// bmToDuplex moves the statics of slot 0 back to their remembered slots.
func (e *Engine) bmToDuplex(ctx context.Context, t bmTarget, on map[int]slotBits, zero map[int]bool) error {
	if len(zero) == 0 {
		// Nothing to move: the list is the duplex one, learn it.
		subs := make([]bmapi.Subscription, 0, len(on))
		for tg, b := range on {
			for _, s := range b.list() {
				subs = append(subs, bmapi.Subscription{Slot: s, Talkgroup: tg, Kind: bmapi.KindStatic})
			}
		}
		e.bmMemLearn(t.id, subs)
		return nil
	}
	remembered := e.bmMemOf(t.id)
	cl := e.bmClient()
	final := map[int]slotBits{}
	for tg, b := range on {
		final[tg] = b
	}
	var moved []bmMove
	var ferr error
loop:
	for _, tg := range sortedTGs(zero) {
		want := remembered[tg]
		if want == 0 {
			want = bitTS2 // added while simplex: TS2
		}
		for _, s := range want.list() {
			if on[tg].has(s) {
				continue
			}
			if err := cl.AddStatic(ctx, t.key, t.id, s, tg); err != nil {
				ferr = bmStaticRefusal(tg, err)
				break loop
			}
			final[tg] |= bitOf(s)
		}
		if err := cl.RemoveStatic(ctx, t.key, t.id, bmapi.SimplexSlot, tg); err != nil {
			ferr = fmt.Errorf("remove TG %d from the simplex slot: %w", tg, err)
			break loop
		}
		moved = append(moved, bmMove{tg, want})
	}
	m := &e.bmm
	m.mu.Lock()
	if m.mem == nil {
		m.mem = bmMemory{}
	}
	if ferr == nil {
		m.mem[t.id] = final // the duplex list as it is now: what is gone from BrandMeister is forgotten
	} else {
		if m.mem[t.id] == nil {
			m.mem[t.id] = map[int]slotBits{}
		}
		for _, mv := range moved {
			m.mem[t.id][mv.tg] |= mv.slots
		}
	}
	e.bmMemSaveLocked()
	m.mu.Unlock()
	e.bmSynced(ctx, t, moved, "back to the duplex timeslots")
	return ferr
}

// bmSynced logs and notes a (partial) move and refreshes the card and the mode.
func (e *Engine) bmSynced(ctx context.Context, t bmTarget, moved []bmMove, where string) {
	if len(moved) == 0 {
		return
	}
	text := "moved " + bmStaticsCount(len(moved)) + " " + where + ": " + bmMovesText(moved)
	e.log.Info("BrandMeister: " + text)
	m := &e.bmm
	m.mu.Lock()
	m.syncedAt = e.o.Now()
	m.mu.Unlock()
	e.bmSetNote("BrandMeister " + text + ".")
	e.bm.invalidate()
	e.bmState(ctx, true)
}

// bmStaticsStep runs the sync on the keep loop: after a login, when an API
// key appears while logged in, and again bmStaticsRetry after a failure.
func (e *Engine) bmStaticsStep(ctx context.Context, k *bmKeeper, login bool) {
	now := e.o.Now()
	t, err := e.bmTarget()
	if err != nil {
		k.syncDue = time.Time{}
		return
	}
	hasKey := t.key != ""
	if login {
		k.syncDue, k.syncWarned = now, false
	} else if hasKey && !k.hadKey && k.syncDue.IsZero() {
		k.syncDue = now
	}
	k.hadKey = hasKey
	if k.syncDue.IsZero() || now.Before(k.syncDue) {
		return
	}
	if !hasKey {
		k.syncDue = time.Time{}
		return
	}
	if err := e.bmStaticsSync(ctx); err != nil {
		if !k.syncWarned {
			e.log.Warn("BrandMeister: could not move the statics to the slots of the login; will retry", "err", err)
			k.syncWarned = true
		}
		k.syncDue = e.o.Now().Add(bmStaticsRetry)
		return
	}
	k.syncDue = time.Time{}
}
