// Package bmapi is a small client of the BrandMeister API v2
// (https://api.brandmeister.network/v2/): a device's info and profile
// (no key needed) and its static talkgroups (a SelfCare API key, sent as
// "Authorization: Bearer <key>").
//
// The key is only ever passed to a call; the package never stores it, and no
// error or log line it makes contains it.
package bmapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/w1jar/nodespot/internal/useragent"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// DefaultBaseURL is the API v2 root.
const DefaultBaseURL = "https://api.brandmeister.network/v2/"

// SimplexSlot is the slot BrandMeister keeps a simplex (DMO) device's
// talkgroups on (confirmed on a live simplex hotspot, 2026-12-09). A duplex
// hotspot's are on slot 1 and 2; BrandMeister does not deliver statics stored
// on the other kind's slots.
const SimplexSlot = 0

// Limits of a talkgroup number, and the groups that are never static.
const (
	MaxGroup       = 16777215
	GroupAutoClear = 4000 // BrandMeister: disconnect all dynamic groups (also clears the auto-static group)
	GroupParrot    = 9990 // the Parrot
)

// Kinds of a subscription.
const (
	KindStatic     = "static"
	KindDynamic    = "dynamic"
	KindTimed      = "timed"
	KindAutoStatic = "autostatic"
)

// Subscription is one talkgroup of a device's profile.
type Subscription struct {
	// Slot is 1 or 2, or SimplexSlot for a simplex device.
	Slot      int    `json:"slot"`
	Talkgroup int    `json:"talkgroup"`
	Kind      string `json:"kind"`
	// ExpiresAt is when BrandMeister drops the group, when it says.
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
	// WrongSlot is set by the node (never by BrandMeister) on a static that
	// is on a slot BrandMeister does not deliver for the current login type:
	// slot 1 or 2 while the hotspot logs in as simplex, or slot 0 while it
	// logs in as duplex.
	WrongSlot bool `json:"wrongSlot,omitempty"`
}

// Info is what the device endpoint says, reduced to what the UI shows.
type Info struct {
	ID       uint32 `json:"id"`
	Callsign string `json:"callsign,omitempty"`
	// Status is BrandMeister's link state of the device ("connected" or the
	// raw value).
	Status   string `json:"status,omitempty"`
	Master   string `json:"master,omitempty"`
	Hardware string `json:"hardware,omitempty"`
	Firmware string `json:"firmware,omitempty"`
}

// Error is a refusal or failure answered by BrandMeister.
type Error struct {
	HTTPStatus int
	Message    string
	// Detail is BrandMeister's own message, without the wrapping of Message
	// (empty when it gave none, or for a refused key).
	Detail string
}

func (e *Error) Error() string { return e.Message }

// ErrKeyRefused is the text of a 401.
const ErrKeyRefused = "API key refused"

// Client talks to the API. The zero value is not usable: use New.
type Client struct {
	// BaseURL is the API root with a trailing slash (tests set it).
	BaseURL string
	// HTTP is the transport (default: a client with no redirects followed).
	HTTP *http.Client
	// UserAgent is sent with every request.
	UserAgent string
	// Timeout bounds one call (default 10 s).
	Timeout time.Duration
	// Now is the clock (default time.Now), for relative expiry times.
	Now func() time.Time
}

// New returns a client whose User-Agent is "nodespot/<version>". Nothing
// else about the station is sent.
func New(version string) *Client {
	if version == "" {
		version = "dev"
	}
	return &Client{BaseURL: DefaultBaseURL, UserAgent: useragent.For(version), Timeout: 10 * time.Second}
}

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// do sends one request. key "" sends no Authorization header. The reply body
// is decoded into out (nil: ignored).
func (c *Client) do(ctx context.Context, method, path, key string, body, out any) error {
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	base := c.BaseURL
	if base == "" {
		base = DefaultBaseURL
	}
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, rd)
	if err != nil {
		return errors.New("BrandMeister: bad request")
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		// The url.Error text holds the URL, which has no secret; say what failed.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return errors.New("BrandMeister did not answer in time")
		}
		return fmt.Errorf("cannot reach BrandMeister: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("reading the BrandMeister reply: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return apiError(resp.StatusCode, raw)
	}
	if out != nil && len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return errors.New("BrandMeister sent a reply that could not be read")
		}
	}
	return nil
}

// apiError turns a failed reply into an *Error with BrandMeister's own
// message when it gave one.
func apiError(status int, raw []byte) *Error {
	if status == http.StatusUnauthorized {
		return &Error{HTTPStatus: status, Message: ErrKeyRefused}
	}
	msg := ""
	var m map[string]any
	if json.Unmarshal(raw, &m) == nil {
		for _, k := range []string{"message", "error", "detail", "description"} {
			if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
				msg = strings.TrimSpace(s)
				break
			}
		}
	} else if t := strings.TrimSpace(string(raw)); t != "" && !strings.HasPrefix(t, "<") {
		msg = t
	}
	if len(msg) > 200 {
		msg = msg[:200] + "..."
	}
	detail := ""
	if msg == "" {
		msg = fmt.Sprintf("BrandMeister answered HTTP %d", status)
	} else {
		detail = msg
		msg = fmt.Sprintf("BrandMeister: %s (HTTP %d)", msg, status)
	}
	return &Error{HTTPStatus: status, Message: msg, Detail: detail}
}

func devPath(id uint32, rest string) string {
	return "device/" + strconv.FormatUint(uint64(id), 10) + rest
}

// Info returns the device's status, master, hardware and firmware.
func (c *Client) Info(ctx context.Context, id uint32) (Info, error) {
	var d struct {
		ID        json.Number `json:"id"`
		Callsign  string      `json:"callsign"`
		Status    any         `json:"status"`
		Master    any         `json:"lastKnownMaster"`
		MasterOld any         `json:"lastKownMaster"` // the spelling of the published spec
		Hardware  string      `json:"hardware"`
		Firmware  string      `json:"firmware"`
	}
	if err := c.do(ctx, http.MethodGet, devPath(id, ""), "", nil, &d); err != nil {
		return Info{}, err
	}
	in := Info{ID: id, Callsign: d.Callsign, Hardware: d.Hardware, Firmware: d.Firmware, Status: statusText(d.Status)}
	if in.Master = scalarText(d.Master); in.Master == "" {
		in.Master = scalarText(d.MasterOld)
	}
	return in, nil
}

// statusText names BrandMeister's link state: 0 is not linked, 1 or more is
// a state of the login. Anything unexpected is shown as it came.
func statusText(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case float64:
		if t == 0 {
			return "not connected"
		}
		return "connected"
	case bool:
		if t {
			return "connected"
		}
		return "not connected"
	}
	return scalarText(v)
}

func scalarText(v any) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case float64:
		if t == 0 {
			return ""
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	}
	return ""
}

// Profile returns the device's subscriptions as BrandMeister last knew them.
// BrandMeister says this is not real-time data and must not be polled more
// than once a minute (the caller caches).
func (c *Client) Profile(ctx context.Context, id uint32) ([]Subscription, error) {
	var p map[string]json.RawMessage
	if err := c.do(ctx, http.MethodGet, devPath(id, "/profile"), "", nil, &p); err != nil {
		return nil, err
	}
	return NormalizeProfile(p, c.now()), nil
}

// Statics returns the device's static talkgroups (GET /device/{id}/talkgroup).
func (c *Client) Statics(ctx context.Context, id uint32) ([]Subscription, error) {
	var raw json.RawMessage
	if err := c.do(ctx, http.MethodGet, devPath(id, "/talkgroup"), "", nil, &raw); err != nil {
		return nil, err
	}
	return sortSubs(parseStatics(raw)), nil
}

// AddStatic makes group a static talkgroup of the device's slot.
func (c *Client) AddStatic(ctx context.Context, key string, id uint32, slot, group int) error {
	body := struct {
		Group int `json:"group"`
		Slot  int `json:"slot"`
	}{group, slot}
	return c.do(ctx, http.MethodPost, devPath(id, "/talkgroup"), key, body, nil)
}

// RemoveStatic deletes a static talkgroup.
func (c *Client) RemoveStatic(ctx context.Context, key string, id uint32, slot, group int) error {
	return c.do(ctx, http.MethodDelete, devPath(id, fmt.Sprintf("/talkgroup/%d/%d", slot, group)), key, nil, nil)
}

// DropDynamicGroups removes every dynamic subscription of a slot. On a
// simplex device it also clears the auto-static group.
func (c *Client) DropDynamicGroups(ctx context.Context, key string, id uint32, slot int) error {
	return c.do(ctx, http.MethodGet, devPath(id, fmt.Sprintf("/action/dropDynamicGroups/%d", slot)), key, nil, nil)
}

// DropCallRoute drops the call BrandMeister is routing to a slot.
func (c *Client) DropCallRoute(ctx context.Context, key string, id uint32, slot int) error {
	return c.do(ctx, http.MethodGet, devPath(id, fmt.Sprintf("/action/dropCallRoute/%d", slot)), key, nil, nil)
}

// CheckGroup validates a talkgroup to add as a static one: 1 to 16777215,
// and never 4000 (BrandMeister's "drop dynamic groups" command) or 9990 (the
// Parrot).
func CheckGroup(group int) error {
	switch {
	case group < 1 || group > MaxGroup:
		return fmt.Errorf("a talkgroup is a number from 1 to %d", MaxGroup)
	case group == GroupAutoClear:
		return errors.New("talkgroup 4000 is BrandMeister's command to drop dynamic groups and cannot be static")
	case group == GroupParrot:
		return errors.New("talkgroup 9990 is the Parrot and cannot be static")
	}
	return nil
}

// CheckSlot validates a slot for a device: 1 or 2 on a duplex hat,
// SimplexSlot on a simplex one.
func CheckSlot(slot int, duplex bool) error {
	if duplex {
		if slot != 1 && slot != 2 {
			return errors.New("the timeslot must be 1 or 2")
		}
		return nil
	}
	if slot != SimplexSlot {
		return fmt.Errorf("a simplex hat uses timeslot %d", SimplexSlot)
	}
	return nil
}

// CheckDropSlot validates a slot for the drop actions: any slot BrandMeister
// knows (0, 1 or 2).
func CheckDropSlot(slot int) error {
	if slot < 0 || slot > 2 {
		return errors.New("the timeslot must be 0, 1 or 2")
	}
	return nil
}

// ---- profile normalization ----

var kindOrder = map[string]int{KindStatic: 0, KindAutoStatic: 1, KindTimed: 2, KindDynamic: 3}

// Sort orders subscriptions by slot, then kind (static first), then talkgroup.
func Sort(s []Subscription) []Subscription { return sortSubs(s) }

func sortSubs(s []Subscription) []Subscription {
	sort.SliceStable(s, func(i, j int) bool {
		a, b := s[i], s[j]
		if a.Slot != b.Slot {
			return a.Slot < b.Slot
		}
		if kindOrder[a.Kind] != kindOrder[b.Kind] {
			return kindOrder[a.Kind] < kindOrder[b.Kind]
		}
		return a.Talkgroup < b.Talkgroup
	})
	return s
}

// NormalizeProfile turns the profile's fields into one list. The static
// subscriptions are an array of {talkgroup, slot}; the dynamic and timed
// subscriptions and the auto-static group are loosely typed objects whose
// shape BrandMeister has changed over time, so they are read by what they
// hold (see collect) and a field that cannot be read is skipped. now turns
// a "seconds left" value into a time.
func NormalizeProfile(p map[string]json.RawMessage, now time.Time) []Subscription {
	out := []Subscription{}
	out = append(out, parseStatics(p["staticSubscriptions"])...)
	for _, f := range []struct{ key, kind string }{
		{"dynamicSubscriptions", KindDynamic},
		{"timedSubscriptions", KindTimed},
		{"autoStatic", KindAutoStatic},
	} {
		var v any
		if raw := p[f.key]; len(raw) > 0 && json.Unmarshal(raw, &v) == nil {
			collect(v, f.kind, -1, 0, now, &out)
		}
	}
	return sortSubs(dedupe(out))
}

func dedupe(in []Subscription) []Subscription {
	type k struct {
		slot, tg int
		kind     string
	}
	seen := map[k]bool{}
	out := in[:0]
	for _, s := range in {
		if key := (k{s.Slot, s.Talkgroup, s.Kind}); !seen[key] {
			seen[key] = true
			out = append(out, s)
		}
	}
	return out
}

func parseStatics(raw json.RawMessage) []Subscription {
	var l []map[string]any
	if len(raw) == 0 || json.Unmarshal(raw, &l) != nil {
		return nil
	}
	var out []Subscription
	for _, m := range l {
		tg, ok := firstInt(m, "talkgroup", "group", "tg")
		if !ok || tg <= 0 {
			continue
		}
		slot, _ := firstInt(m, "slot", "timeslot", "ts")
		out = append(out, Subscription{Slot: slot, Talkgroup: tg, Kind: KindStatic})
	}
	return out
}

var (
	tgKeys     = []string{"talkgroup", "group", "tg"}
	slotKeys   = []string{"slot", "timeslot", "ts"}
	expiryKeys = []string{"expiresAt", "expires", "expire", "expiry", "timeout", "timer", "until", "time", "ttl", "remaining"}
)

// collect walks a loosely typed value and appends the subscriptions in it.
// slot is the slot learned from an enclosing key (-1: not known yet) and tg
// the talkgroup learned from an enclosing key (0: none). The shapes it
// reads:
//
//	[{"talkgroup":91,"slot":2,"timeout":1700000000}, ...]
//	{"2":{"91":1700000000}, "1":[91, 92]}      slot -> group -> expiry
//	{"91":{"slot":2,"timeout":900}}            group -> details
//	{"talkgroup":4000,"slot":0}                one group
func collect(v any, kind string, slot, tg int, now time.Time, out *[]Subscription) {
	switch t := v.(type) {
	case []any:
		for _, e := range t {
			switch n := e.(type) {
			case map[string]any, []any:
				collect(n, kind, slot, tg, now, out)
			default:
				// A bare number in a list: a group of the enclosing slot.
				if g, ok := toInt(n); ok && tg == 0 && g > 0 && slot >= 0 {
					*out = append(*out, Subscription{Slot: slot, Talkgroup: g, Kind: kind})
				}
			}
		}
	case map[string]any:
		if g, ok := firstInt(t, tgKeys...); ok && g > 0 {
			s := slot
			if v, ok := firstInt(t, slotKeys...); ok {
				s = v
			}
			if s < 0 {
				s = 0
			}
			*out = append(*out, Subscription{Slot: s, Talkgroup: g, Kind: kind, ExpiresAt: expiryOf(t, now)})
			return
		}
		if tg > 0 {
			// The enclosing key was the group: this object holds its details.
			s := slot
			if v, ok := firstInt(t, slotKeys...); ok {
				s = v
			}
			if s < 0 {
				s = 0
			}
			*out = append(*out, Subscription{Slot: s, Talkgroup: tg, Kind: kind, ExpiresAt: expiryOf(t, now)})
			return
		}
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			n, err := strconv.Atoi(k)
			if err != nil || n < 0 {
				continue
			}
			val := t[k]
			if slot < 0 && n <= 2 && isContainer(val) {
				collect(val, kind, n, 0, now, out) // the key is a slot
				continue
			}
			if n == 0 {
				continue
			}
			s := slot
			if s < 0 {
				s = 0
			}
			switch c := val.(type) {
			case map[string]any:
				collect(c, kind, slot, n, now, out)
			default:
				*out = append(*out, Subscription{Slot: s, Talkgroup: n, Kind: kind, ExpiresAt: expiryValue(c, now)})
			}
		}
	}
}

func isContainer(v any) bool {
	switch v.(type) {
	case map[string]any, []any:
		return true
	}
	return false
}

func toInt(v any) (int, bool) {
	switch t := v.(type) {
	case float64:
		if t == float64(int(t)) {
			return int(t), true
		}
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(t)); err == nil {
			return n, true
		}
	}
	return 0, false
}

func firstInt(m map[string]any, keys ...string) (int, bool) {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if n, ok := toInt(v); ok {
				return n, true
			}
		}
	}
	return 0, false
}

func expiryOf(m map[string]any, now time.Time) *time.Time {
	for _, k := range expiryKeys {
		if v, ok := m[k]; ok {
			if t := expiryValue(v, now); t != nil {
				return t
			}
		}
	}
	return nil
}

// expiryValue reads an expiry: a Unix time in seconds or milliseconds, a
// small number of seconds left, an RFC 3339 or "2006-01-02 15:04:05" text,
// or a digit string of those. Zero, true and anything else mean none.
func expiryValue(v any, now time.Time) *time.Time {
	switch t := v.(type) {
	case float64:
		switch {
		case t <= 0:
			return nil
		case t >= 1e12:
			u := time.UnixMilli(int64(t)).UTC()
			return &u
		case t >= 1e9:
			u := time.Unix(int64(t), 0).UTC()
			return &u
		}
		u := now.Add(time.Duration(t * float64(time.Second))).UTC()
		return &u
	case string:
		s := strings.TrimSpace(t)
		if s == "" {
			return nil
		}
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return expiryValue(f, now)
		}
		for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02T15:04:05"} {
			if u, err := time.Parse(layout, s); err == nil {
				u = u.UTC()
				return &u
			}
		}
	}
	return nil
}
