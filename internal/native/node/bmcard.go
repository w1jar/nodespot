package node

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/w1jar/nodespot/internal/bmapi"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
)

// The BrandMeister card manages the talkgroups of the BrandMeister mode's own
// hotspot through the BrandMeister API v2. It lives in the node because the
// API key is a secret of the BrandMeister mode (dv.KeyBMAPIKey): the web app
// never sees it, and neither does the browser. The device is never taken from
// a request: it is the ID the Homebrew login sends (dv.BMDeviceID).

// Cache lifetimes of the BrandMeister answers. BrandMeister asks for no more
// than one profile request a minute.
const (
	bmCacheTTL    = 60 * time.Second
	bmCacheErrTTL = 10 * time.Second // a failed fetch is not retried at once
	// bmPendingTTL is how long a static change made here is shown even when
	// BrandMeister's answers do not list it yet.
	bmPendingTTL = 2 * time.Minute
)

// Actions of BMAction.
const (
	BMAddStatic     = "add_static"
	BMRemoveStatic  = "remove_static"
	BMDropDynamic   = "drop_dynamic"
	BMDropCallRoute = "drop_call_route"
)

// BMState is the BrandMeister card: what BrandMeister says of the device,
// and whether an API key is set (never the key).
type BMState struct {
	// DeviceID is the hotspot's BrandMeister ID (0 when it cannot be known).
	DeviceID uint32 `json:"deviceId,omitempty"`
	// Duplex is true for a duplex hat (slots 1 and 2); a simplex hat uses
	// SimplexSlot.
	Duplex      bool `json:"duplex"`
	SimplexSlot int  `json:"simplexSlot"`
	// Info is BrandMeister's device record (status, master, hardware, firmware).
	Info *bmapi.Info `json:"info,omitempty"`
	// Subscriptions are the static, dynamic, timed and auto-static talkgroups.
	Subscriptions []bmapi.Subscription `json:"subscriptions"`
	// KeySet tells whether an API key is saved. Without one the card is read-only.
	KeySet bool `json:"keySet"`
	// FetchedAt is when BrandMeister was last asked (the cache may serve it for a minute).
	FetchedAt time.Time `json:"fetchedAt,omitempty"`
	// Error says why BrandMeister or the setup cannot be read.
	Error string `json:"error,omitempty"`
	// StaticsNote says what the node last moved between the duplex and the
	// simplex slots when the login type changed (kept for a day).
	StaticsNote string `json:"staticsNote,omitempty"`
}

// bmCache holds the last BrandMeister answer for one device.
type bmCache struct {
	mu   sync.Mutex // also serializes the fetches
	id   uint32
	at   time.Time
	ttl  time.Duration
	info *bmapi.Info
	subs []bmapi.Subscription
	err  string
	// profileOK is true when the last fetch got the profile (the facts the
	// mode was told).
	profileOK bool
	// raw is what BrandMeister last said; subs shown are raw with pending applied.
	raw []bmapi.Subscription
	// pending are static changes made here that BrandMeister may not show yet.
	pending []bmPending
}

// bmPending is a static change BrandMeister accepted, shown until its own
// lists agree (read-your-writes).
type bmPending struct {
	id          uint32
	slot, group int
	add         bool
	at          time.Time
}

// note records a change; a newer one for the same slot and group replaces it.
func (c *bmCache) note(p bmPending) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := c.pending[:0:0]
	for _, q := range c.pending {
		if q.id != p.id || q.slot != p.slot || q.group != p.group {
			out = append(out, q)
		}
	}
	c.pending = append(out, p)
}

func hasStatic(subs []bmapi.Subscription, slot, group int) bool {
	for _, s := range subs {
		if s.Kind == bmapi.KindStatic && s.Slot == slot && s.Talkgroup == group {
			return true
		}
	}
	return false
}

// prune drops the changes of another device, the expired ones and, when
// real is true, those BrandMeister's list now agrees with. Call with mu held.
func (c *bmCache) prune(id uint32, now time.Time, raw []bmapi.Subscription, real bool) {
	out := c.pending[:0:0]
	for _, p := range c.pending {
		if p.id != id || now.Sub(p.at) >= bmPendingTTL {
			continue
		}
		if real && hasStatic(raw, p.slot, p.group) == p.add {
			continue
		}
		out = append(out, p)
	}
	c.pending = out
}

// overlay returns raw with the pending changes of id applied. Call with mu held.
func (c *bmCache) overlay(id uint32, now time.Time, raw []bmapi.Subscription) []bmapi.Subscription {
	if raw == nil {
		return nil
	}
	out := append([]bmapi.Subscription{}, raw...)
	changed := false
	for _, p := range c.pending {
		if p.id != id || now.Sub(p.at) >= bmPendingTTL {
			continue
		}
		if p.add {
			if !hasStatic(out, p.slot, p.group) {
				out = append(out, bmapi.Subscription{Slot: p.slot, Talkgroup: p.group, Kind: bmapi.KindStatic})
				changed = true
			}
			continue
		}
		kept := out[:0:0]
		for _, s := range out {
			if s.Kind == bmapi.KindStatic && s.Slot == p.slot && s.Talkgroup == p.group {
				changed = true
				continue
			}
			kept = append(kept, s)
		}
		out = kept
	}
	if changed {
		out = bmapi.Sort(out)
	}
	return out
}

func (c *bmCache) invalidate() {
	c.mu.Lock()
	c.at = time.Time{}
	c.mu.Unlock()
}

// bmTarget is the BrandMeister mode's device, with the API key.
type bmTarget struct {
	id     uint32
	key    string
	duplex bool
}

func (e *Engine) bmTarget() (bmTarget, error) {
	e.mu.Lock()
	c := e.cfg
	env := e.env(c)
	s, saved := c.Modes[mode.BM]
	e.mu.Unlock()
	if !saved || mode.BMConnection(env, s) != mode.ConnHomebrew {
		return bmTarget{}, errors.New("BrandMeister is not using the Homebrew connection")
	}
	id, err := dv.BMDeviceID(env, s)
	if err != nil {
		return bmTarget{}, err
	}
	return bmTarget{id: id, key: s.Get(dv.KeyBMAPIKey, ""), duplex: env.Hat.TXHz != env.Hat.RXHz}, nil
}

func (e *Engine) bmClient() *bmapi.Client {
	if e.o.BMAPI != nil {
		return e.o.BMAPI
	}
	return bmapi.New("dev")
}

// BMCard returns the card. BrandMeister's answers are cached for a minute;
// a change made through BMAction drops the cache. A failure is reported in
// the state's Error, with what is known.
func (e *Engine) BMCard(ctx context.Context) BMState {
	return e.bmState(ctx, false)
}

func (e *Engine) bmState(ctx context.Context, fresh bool) BMState {
	t, err := e.bmTarget()
	st := BMState{Subscriptions: []bmapi.Subscription{}, SimplexSlot: bmapi.SimplexSlot, DeviceID: t.id, Duplex: t.duplex, KeySet: t.key != ""}
	if err != nil {
		st.Error = err.Error()
		return st
	}
	c := &e.bm
	c.mu.Lock()
	defer c.mu.Unlock()
	now := e.o.Now()
	if c.id != t.id || c.at.IsZero() || now.Sub(c.at) >= c.ttl {
		c.id, c.at, c.ttl, c.err = t.id, now, bmCacheTTL, ""
		cl := e.bmClient()
		info, ierr := cl.Info(ctx, t.id)
		subs, perr := cl.Profile(ctx, t.id)
		c.info, c.raw, c.subs, c.profileOK = nil, nil, nil, perr == nil
		if ierr == nil {
			c.info = &info
		}
		if perr == nil {
			c.raw = subs
			// The profile lags behind a change; the static list lags less.
			if statics, serr := cl.Statics(ctx, t.id); serr == nil {
				c.raw = mergeStatics(subs, statics)
			}
			c.prune(t.id, now, c.raw, true)
			c.subs = c.overlay(t.id, now, c.raw)
		}
		switch {
		case perr != nil:
			c.err = perr.Error()
		case ierr != nil:
			c.err = ierr.Error()
		}
		if c.err != "" {
			c.ttl = bmCacheErrTTL
		}
		if perr == nil {
			if t.duplex {
				e.bmMemLearn(t.id, c.subs)
			}
			e.bmTell(func(h bmHooks) { h.BMFacts(c.subs, c.at) })
		}
	}
	st.Info, st.FetchedAt, st.Error = c.info, c.at, c.err
	if c.raw != nil {
		c.prune(t.id, now, c.raw, false)
		c.subs = c.overlay(t.id, now, c.raw)
		st.Subscriptions = append([]bmapi.Subscription{}, c.subs...)
		for i, s := range st.Subscriptions {
			st.Subscriptions[i].WrongSlot = s.Kind == bmapi.KindStatic && bmWrongSlot(t.duplex, s.Slot)
		}
	}
	st.StaticsNote = e.bmStaticsNote()
	return st
}

// bmHooks is what the BrandMeister mode (dv.Mode) accepts of the card: what
// BrandMeister says of the subscriptions, and that a drop succeeded.
type bmHooks interface {
	BMFacts(subs []bmapi.Subscription, fetched time.Time)
	BMDropped(slot int)
}

// bmTell calls f on the BrandMeister mode when it is built and takes the
// hooks.
func (e *Engine) bmTell(f func(bmHooks)) {
	e.mu.Lock()
	in := e.modes[mode.BM]
	e.mu.Unlock()
	if in == nil {
		return
	}
	if h, ok := in.m.(bmHooks); ok {
		f(h)
	}
}

// mergeStatics replaces the static entries of the profile by the real-time list.
func mergeStatics(profile, statics []bmapi.Subscription) []bmapi.Subscription {
	out := append([]bmapi.Subscription{}, statics...)
	for _, s := range profile {
		if s.Kind != bmapi.KindStatic {
			out = append(out, s)
		}
	}
	return bmapi.Sort(out)
}

// BMAction changes the device through BrandMeister and returns the new card.
// group is used by the static actions only. It needs the API key.
func (e *Engine) BMAction(ctx context.Context, action string, slot, group int) (BMState, error) {
	t, err := e.bmTarget()
	if err != nil {
		return BMState{}, err
	}
	switch action {
	case BMAddStatic, BMRemoveStatic:
		if err := bmapi.CheckSlot(slot, t.duplex); err != nil {
			return BMState{}, err
		}
		if action == BMAddStatic {
			if err := bmapi.CheckGroup(group); err != nil {
				return BMState{}, err
			}
		} else if group < 1 || group > bmapi.MaxGroup {
			return BMState{}, fmt.Errorf("a talkgroup is a number from 1 to %d", bmapi.MaxGroup)
		}
	case BMDropDynamic, BMDropCallRoute:
		if err := bmapi.CheckDropSlot(slot); err != nil {
			return BMState{}, err
		}
	default:
		return BMState{}, fmt.Errorf("unknown BrandMeister action %q", action)
	}
	if t.key == "" {
		return BMState{}, errors.New("add a BrandMeister API key first")
	}
	cl := e.bmClient()
	if action == BMAddStatic || action == BMRemoveStatic {
		e.bmm.syncMu.Lock() // not while a move is under way
	}
	switch action {
	case BMAddStatic:
		err = cl.AddStatic(ctx, t.key, t.id, slot, group)
	case BMRemoveStatic:
		err = cl.RemoveStatic(ctx, t.key, t.id, slot, group)
	case BMDropDynamic:
		err = cl.DropDynamicGroups(ctx, t.key, t.id, slot)
	case BMDropCallRoute:
		err = cl.DropCallRoute(ctx, t.key, t.id, slot)
	}
	if action == BMAddStatic || action == BMRemoveStatic {
		if err == nil {
			e.bmMemChange(t.id, t.duplex, action == BMAddStatic, slot, group)
			e.bm.note(bmPending{id: t.id, slot: slot, group: group, add: action == BMAddStatic, at: e.o.Now()})
		}
		e.bmm.syncMu.Unlock()
	}
	e.bm.invalidate()
	if err != nil {
		if action == BMAddStatic {
			err = bmStaticRefusal(group, err)
		}
		return BMState{}, err
	}
	if action == BMDropDynamic {
		e.bmTell(func(h bmHooks) { h.BMDropped(slot) })
		e.bmUnlinkDropped(ctx, slot)
	}
	return e.bmState(ctx, true), nil
}

// bmStaticRefusal words a refused add-static with BrandMeister's own message
// ("BrandMeister refused TG 8951 as static: <message>"). A refused key and
// failures that are not BrandMeister's answer (no network) keep their text.
func bmStaticRefusal(group int, err error) error {
	var be *bmapi.Error
	if !errors.As(err, &be) || be.Detail == "" {
		return err
	}
	return fmt.Errorf("BrandMeister refused TG %d as static: %s", group, be.Detail)
}

// bmUnlinkDropped disconnects the BrandMeister mode quietly when the user's
// drop of slot cleared the talkgroup it is linked to: BrandMeister no longer
// routes it, so the mode would only show a link that is gone. The tune stays
// for Last and Reconnect. Another slot, or no linked group talkgroup, changes
// nothing; with a talkgroup per slot only the dropped slot is unlinked.
// Called without opMu (it takes it).
func (e *Engine) bmUnlinkDropped(ctx context.Context, slot int) {
	e.opMu.Lock()
	defer e.opMu.Unlock()
	if e.ctx.Err() != nil {
		return
	}
	e.mu.Lock()
	in := e.modes[mode.BM]
	e.mu.Unlock()
	_, cur, linked, ok := e.bmGroupOn(in, slot)
	if !ok || linked != slot {
		return
	}
	var err error
	if _, per := perSlot(in); per {
		err = e.bmUnlinkSlotLocked(ctx, in, slot)
	} else {
		err = e.bmUnlinkLocked(ctx, in)
	}
	if err != nil {
		if err != errNoQuiet {
			e.log.Warn("BrandMeister: could not disconnect after dropping dynamics", "err", err)
		}
		return
	}
	e.log.Info("BrandMeister: dynamics dropped on " + bmSlotName(slot) + "; disconnected from TG " + cur.ID)
}

// CheckBMKey checks the shape of an API key (a JWT: three dot-separated
// parts of letters, digits, "-", "_" and "="). BrandMeister decides whether
// it is accepted.
func CheckBMKey(k string) error {
	if k == "" || len(k) > 4096 {
		return errors.New("the API key is empty or too long")
	}
	for _, r := range k {
		if r > unicode.MaxASCII || unicode.IsSpace(r) || unicode.IsControl(r) {
			return errors.New("the API key has a space or an unexpected character: paste it as it is")
		}
	}
	if strings.Count(k, ".") != 2 {
		return errors.New("that does not look like a BrandMeister API key (it has three parts separated by dots)")
	}
	return nil
}

// BMSetKey saves the BrandMeister API key as a secret of the BrandMeister
// mode, or with clear removes it. Changing it does not restart the mode.
// The key is never logged and never returned.
func (e *Engine) BMSetKey(ctx context.Context, key string, clear bool) (BMState, error) {
	key = strings.TrimSpace(key)
	if !clear {
		if err := CheckBMKey(key); err != nil {
			return BMState{}, err
		}
	}
	e.opMu.Lock()
	e.mu.Lock()
	c := e.cfg.Clone()
	e.mu.Unlock()
	s, saved := c.Modes[mode.BM]
	if !saved {
		e.opMu.Unlock()
		return BMState{}, errors.New("save the BrandMeister settings first")
	}
	if s.Values == nil {
		s.Values = map[string]string{}
	}
	if clear {
		delete(s.Values, dv.KeyBMAPIKey)
	} else {
		s.Values[dv.KeyBMAPIKey] = key
	}
	c.Modes[mode.BM] = s
	err := e.commit(c, true)
	e.opMu.Unlock()
	if err != nil {
		return BMState{}, err
	}
	return e.bmState(ctx, false), nil
}
