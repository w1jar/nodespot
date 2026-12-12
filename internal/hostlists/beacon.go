package hostlists

import (
	"context"
	"errors"
	"html"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The QSO One Beacon room list is scraped from the network's guide page. Its
// developer allows one request a day at a random time per node, so unlike the
// other lists it has its own schedule (see beaconNext) and is left alone by the
// normal refresh loop and the manual refresh, unless it is missing.
//
// These terms were agreed with QSO One's developer (2026-12): fetch only while
// a Beacon connection is added, the first time when it is added, then once a
// day at a random per-node time, and never twice within BeaconMinGap. Do not
// loosen them (more often, more pages, other triggers) without asking the
// owner, who asks the developer.
const (
	// minBeaconRooms is the least rooms a page must list to be accepted
	// (the real one has several hundred); a page with fewer is some other page.
	minBeaconRooms = 10
	// BeaconMinGap is the least time between two requests for the Beacon
	// list, successful or not. It is enforced in fetch itself, so no caller
	// (the schedule, the refresh buttons, a missing file, a URL override) can
	// go around it. A failed attempt is therefore retried after this long too.
	BeaconMinGap = 24 * time.Hour
	// beaconAttemptFile holds the time of the last attempt, apart from
	// meta.json so a damaged meta.json does not lift the block.
	beaconAttemptFile = ".beacon_attempt"
	// beaconPoll is how often the schedule is looked at.
	beaconPoll = time.Minute
	daySeconds = 86400
)

var (
	reBeaconRow  = regexp.MustCompile(`(?s)<th\s[^>]*scope="row"[^>]*>(.*?)</th>\s*<td[^>]*>(.*?)</td>`)
	reBeaconSpan = regexp.MustCompile(`(?s)<span[^>]*>(.*?)</span>`)
	reTag        = regexp.MustCompile(`(?s)<[^>]*>`)
)

// ParseBeaconRooms reads the room table of the Beacon guide page: every row
// whose first cell is a <th scope="row"> holding the room name (with the place
// in a <span>, kept as Detail) and whose next cell is the room number from 1 to
// 16777215. Other tables are ignored, the first of a repeated number wins, names
// are cleaned and cut to 64 characters. The result is ordered by number; Value
// is the number, Name the name.
func ParseBeaconRooms(data []byte) []Item {
	type room struct{ name, place string }
	seen := map[int]room{}
	for _, m := range reBeaconRow.FindAllSubmatch(data, -1) {
		num := strings.TrimSpace(html.UnescapeString(reTag.ReplaceAllString(string(m[2]), "")))
		n, err := strconv.Atoi(num)
		if err != nil || n < 1 || n > maxTGNumber || (len(num) > 1 && num[0] == '0') {
			continue
		}
		cell := string(m[1])
		place := ""
		if sp := reBeaconSpan.FindStringSubmatch(cell); sp != nil {
			place = cleanText(html.UnescapeString(reTag.ReplaceAllString(sp[1], "")), 64)
			cell = strings.Replace(cell, sp[0], "", 1)
		}
		name := cleanText(html.UnescapeString(reTag.ReplaceAllString(cell, "")), 64)
		if name == "" {
			continue
		}
		if _, dup := seen[n]; !dup {
			seen[n] = room{name, place}
		}
	}
	nums := make([]int, 0, len(seen))
	for n := range seen {
		nums = append(nums, n)
	}
	sort.Ints(nums)
	out := make([]Item, 0, len(nums))
	for _, n := range nums {
		out = append(out, Item{Value: strconv.Itoa(n), Name: seen[n].name, Detail: seen[n].place})
	}
	return out
}

func (m *Manager) beaconWanted() bool { return m.o.BeaconWanted == nil || m.o.BeaconWanted() }

// beaconSlot is this node's second of the UTC day (0..86399) for the daily
// check. It is chosen once, at random, and kept in meta.json.
func (m *Manager) beaconSlot() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	mt := m.meta[ModeBeaconTG]
	if mt.Slot == nil {
		s := rand.Intn(daySeconds)
		mt.Slot = &s
		m.meta[ModeBeaconTG] = mt
		if m.o.Dir != "" {
			m.saveMetaLocked()
		}
	}
	return *mt.Slot
}

// slotAfter is the first moment after t that falls on second slot of a UTC day.
func slotAfter(t time.Time, slot int) time.Time {
	t = t.UTC()
	c := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC).Add(time.Duration(slot) * time.Second)
	if !c.After(t) {
		c = c.AddDate(0, 0, 1)
	}
	return c
}

var errBeaconNotWanted = errors.New("no Beacon connection is set up")

var errBeaconTooSoon = errors.New("the Beacon room list was requested less than 24 hours ago")

// lastBeaconAttempt is when the Beacon list was last requested (zero: never).
// It is kept in memory and in beaconAttemptFile. When that file is missing or
// unreadable the list file's age stands in for it (an existing list means an
// earlier request); with neither, this is a fresh install and the answer is
// zero. Callers hold no lock.
func (m *Manager) lastBeaconAttempt() time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lastBeaconAttemptLocked()
}

func (m *Manager) lastBeaconAttemptLocked() time.Time {
	if !m.beaconAttempt.IsZero() {
		return m.beaconAttempt
	}
	if m.o.Dir == "" {
		return time.Time{}
	}
	if b, err := os.ReadFile(filepath.Join(m.o.Dir, beaconAttemptFile)); err == nil {
		if t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(string(b))); err == nil {
			m.beaconAttempt = t
			return t
		}
	}
	if fi, err := os.Stat(m.path(ModeBeaconTG)); err == nil {
		m.beaconAttempt = fi.ModTime()
		return m.beaconAttempt
	}
	return time.Time{}
}

// beaconReserve refuses (errBeaconTooSoon) when the last attempt was less than
// BeaconMinGap ago; otherwise it records an attempt now, before the request.
func (m *Manager) beaconReserve() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.o.Now()
	if last := m.lastBeaconAttemptLocked(); !last.IsZero() && now.Sub(last) < BeaconMinGap {
		return errBeaconTooSoon
	}
	m.beaconAttempt = now
	if m.o.Dir != "" {
		_ = os.MkdirAll(m.o.Dir, 0o755)
		p := filepath.Join(m.o.Dir, beaconAttemptFile)
		if os.WriteFile(p+".tmp", []byte(now.UTC().Format(time.RFC3339Nano)), 0o644) == nil {
			_ = os.Rename(p+".tmp", p)
		}
	}
	return nil
}

// beaconNext is when the Beacon list is next due: at once when it is missing,
// else at the first occurrence of the node's slot after the last successful
// check; never within BeaconMinGap of the last attempt (fetch enforces that).
func (m *Manager) beaconNext() time.Time {
	slot := m.beaconSlot()
	m.mu.Lock()
	mt := m.meta[ModeBeaconTG]
	missing := m.lists[ModeBeaconTG] == nil
	m.mu.Unlock()
	now := m.o.Now()
	next := now
	if !missing {
		last := mt.Checked
		if last.IsZero() {
			last = mt.Updated
		}
		next = slotAfter(last, slot)
	}
	if last := m.lastBeaconAttempt(); !last.IsZero() && last.Add(BeaconMinGap).After(next) {
		next = last.Add(BeaconMinGap)
	}
	return next
}

// beaconUsable says whether the list may be downloaded at all.
func (m *Manager) beaconUsable() bool {
	return m.enabled() && m.beaconWanted() && m.tgURL(ModeBeaconTG) != ""
}

// beaconDue reports whether the list should be fetched now.
func (m *Manager) beaconDue() bool {
	return m.beaconUsable() && !m.beaconNext().After(m.o.Now())
}

// beaconMissingDue is beaconDue for a list that is not on disk: the only case
// in which the normal refresh and the manual one fetch the Beacon list.
func (m *Manager) beaconMissingDue() bool {
	m.mu.Lock()
	missing := m.lists[ModeBeaconTG] == nil
	m.mu.Unlock()
	return missing && m.beaconDue()
}

// PokeBeacon tells the Beacon schedule to look at once (the Beacon connection
// was added or removed), instead of at its next poll. The 24 h rule still holds.
func (m *Manager) PokeBeacon() {
	select {
	case m.beaconPoke <- struct{}{}:
	default:
	}
}

// runBeacon fetches the Beacon list on its own schedule until ctx ends. It looks
// at the clock every beaconPoll, so a change of the settings, of the clock or a
// restart needs no special care.
func (m *Manager) runBeacon(ctx context.Context) {
	poll := m.o.BeaconPoll
	if poll <= 0 {
		poll = beaconPoll
	}
	t := time.NewTimer(0)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-m.beaconPoke:
		}
		if m.beaconDue() {
			if err := m.refreshModes(ctx, false, []string{ModeBeaconTG}); err != nil && !errors.Is(err, ErrBusy) {
				m.o.Logger.Printf("hostlists: beacon rooms: %v (not before %s)", err, BeaconMinGap)
			}
		}
		t.Reset(poll)
	}
}
