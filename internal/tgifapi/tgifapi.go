// Package tgifapi is a small client of the TGIF Static Talkgroups API
// (https://tgif.network/api_helper.php): a hotspot's static talkgroups, read
// with GET and changed with POST (add) and DELETE (remove), authorized with a
// token from the TGIF account, sent as "Authorization: Bearer <token>".
//
// The token is only ever passed to a call; the package never stores it, and
// no error or log line it makes contains it. Every error is worded for the
// operator, in plain words.
package tgifapi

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
	"unicode"
)

// DefaultBaseURL is the API root.
const DefaultBaseURL = "https://api.tgif.network/v1/"

// MaxGroup is the highest talkgroup number.
const MaxGroup = 16777215

// Protected are the talkgroups TGIF never takes as static.
var Protected = []int{9, 777, 4000, 9990, 31000}

// Membership is one static talkgroup of a slot.
type Membership struct {
	Slot      int `json:"slot"`
	Talkgroup int `json:"talkgroup"`
}

// Statics is what the API says of a device's static talkgroups.
type Statics struct {
	Device  uint32 `json:"device"`
	Enabled bool   `json:"enabled"`
	// Limit is the most statics per supported slot.
	Limit       int          `json:"limit"`
	SupportsTS1 bool         `json:"supportsTs1"`
	SupportsTS2 bool         `json:"supportsTs2"`
	Memberships []Membership `json:"memberships"`
}

// Supports reports whether the device has static talkgroups on slot.
func (s Statics) Supports(slot int) bool {
	switch slot {
	case 1:
		return s.SupportsTS1
	case 2:
		return s.SupportsTS2
	}
	return false
}

// Change is the answer of an add or a remove.
type Change struct {
	// Changed is false when the request was a no-op (the talkgroup was
	// already there, or already gone).
	Changed     bool
	Memberships []Membership
}

// Error is a refusal or failure of a call.
type Error struct {
	// HTTPStatus is the status of the answer; 0 when there was none (the
	// network failed).
	HTTPStatus int
	// Code is the API's error code ("" when it gave none).
	Code string
	// Message is the text to show the operator.
	Message string
	// RetryAfter is how long the API asked to wait (0: not said).
	RetryAfter time.Duration
	// Retryable is true for a rate limit, an outage or a failed network:
	// asking again later may work.
	Retryable bool
}

func (e *Error) Error() string { return e.Message }

// Client talks to the API. The zero value is not usable: use New.
type Client struct {
	// BaseURL is the API root with a trailing slash (tests set it).
	BaseURL string
	// HTTP is the transport (default: a client that follows no redirects).
	HTTP *http.Client
	// UserAgent is sent with every request.
	UserAgent string
	// Timeout bounds one call (default 10 s).
	Timeout time.Duration
}

// New returns a client whose User-Agent is "nodespot/<version>".
func New(version string) *Client {
	if version == "" {
		version = "dev"
	}
	return &Client{BaseURL: DefaultBaseURL, UserAgent: useragent.For(version), Timeout: 10 * time.Second}
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

type wireMembership struct {
	Slot      int `json:"slot"`
	Talkgroup int `json:"talkgroup"`
}

type wireReply struct {
	OK          bool             `json:"ok"`
	Device      json.Number      `json:"device"`
	Enabled     *bool            `json:"enabled"`
	Limit       int              `json:"limit"`
	SupportsTS1 bool             `json:"supports_ts1"`
	SupportsTS2 bool             `json:"supports_ts2"`
	Changed     bool             `json:"changed"`
	Memberships []wireMembership `json:"memberships"`
	Error       string           `json:"error"`
}

func (w wireReply) members() []Membership {
	out := make([]Membership, 0, len(w.Memberships))
	for _, m := range w.Memberships {
		out = append(out, Membership{Slot: m.Slot, Talkgroup: m.Talkgroup})
	}
	return SortMemberships(out)
}

// SortMemberships orders by slot, then talkgroup.
func SortMemberships(m []Membership) []Membership {
	sort.SliceStable(m, func(i, j int) bool {
		if m[i].Slot != m[j].Slot {
			return m[i].Slot < m[j].Slot
		}
		return m[i].Talkgroup < m[j].Talkgroup
	})
	return m
}

func (c *Client) do(ctx context.Context, method string, device uint32, token string, body any) (wireReply, error) {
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
			return wireReply{}, err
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
	req, err := http.NewRequestWithContext(ctx, method, base+"static-talkgroups/"+strconv.FormatUint(uint64(device), 10), rd)
	if err != nil {
		return wireReply{}, errors.New("TGIF: bad request")
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := c.httpClient().Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return wireReply{}, &Error{Message: "TGIF did not answer in time", Retryable: true}
		}
		return wireReply{}, &Error{Message: "cannot reach TGIF: " + err.Error(), Retryable: true}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return wireReply{}, &Error{Message: "reading the TGIF reply failed", Retryable: true}
	}
	var w wireReply
	parsed := json.Unmarshal(raw, &w) == nil
	if resp.StatusCode < 200 || resp.StatusCode > 299 || (parsed && !w.OK && w.Error != "") {
		code := ""
		if parsed {
			code = w.Error
		}
		return wireReply{}, apiError(resp.StatusCode, code, resp.Header.Get("Retry-After"), w.Limit)
	}
	if !parsed {
		return wireReply{}, errors.New("TGIF sent a reply that could not be read")
	}
	return w, nil
}

// apiError words a failed reply.
func apiError(status int, code, retryAfter string, limit int) *Error {
	e := &Error{HTTPStatus: status, Code: cleanCode(code)}
	if secs, err := strconv.Atoi(strings.TrimSpace(retryAfter)); err == nil && secs > 0 {
		e.RetryAfter = time.Duration(secs) * time.Second
	}
	lc := strings.ToLower(e.Code)
	has := func(subs ...string) bool {
		for _, s := range subs {
			if strings.Contains(lc, s) {
				return true
			}
		}
		return false
	}
	switch status {
	case http.StatusBadRequest:
		e.Message = "TGIF did not accept the request (bad input)"
	case http.StatusUnauthorized:
		e.Message = "TGIF refused the API token: check it in the TGIF settings"
	case http.StatusForbidden:
		e.Message = "TGIF does not let this token manage this hotspot (it is not yours, or it is a secure hotspot)"
	case http.StatusConflict:
		switch {
		case has("offline", "not_online", "not_connected", "not_logged"):
			e.Message = "The hotspot is offline on TGIF: wait until it is logged in, then try again"
		case has("disabled", "static_off"):
			e.Message = "Static talkgroups are turned off for this hotspot on TGIF"
		default:
			e.Message = "TGIF refused: the hotspot is offline, static talkgroups are turned off for it, or the change conflicts with another"
		}
	case http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType:
		e.Message = "TGIF could not read the request"
	case http.StatusUnprocessableEntity:
		switch {
		case has("limit", "too_many", "max"):
			if limit > 0 {
				e.Message = fmt.Sprintf("TGIF's limit of %d static talkgroups per timeslot is reached: remove one first", limit)
			} else {
				e.Message = "TGIF's limit of static talkgroups per timeslot is reached: remove one first"
			}
		case has("reserved", "protected", "talkgroup"):
			e.Message = "TGIF does not take that talkgroup as static (it is reserved)"
		case has("slot"):
			e.Message = "This hotspot cannot have static talkgroups on that timeslot on TGIF"
		default:
			e.Message = "TGIF would not take that: the limit is reached, the talkgroup is reserved or the timeslot is not supported"
		}
	case 426:
		e.Message = "TGIF asks for a newer client: update Nodespot"
	case http.StatusTooManyRequests:
		e.Message = "TGIF says there were too many requests: try again in a few minutes"
		e.Retryable = true
	case http.StatusServiceUnavailable:
		e.Message = "TGIF is not available right now: try again later"
		e.Retryable = true
	default:
		e.Message = fmt.Sprintf("TGIF answered HTTP %d", status)
		e.Retryable = status >= 500
	}
	return e
}

// cleanCode keeps an error code that is a short word of letters, digits,
// "_" and "-", so nothing odd is passed on.
func cleanCode(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 60 {
		return ""
	}
	for _, r := range s {
		if !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-') {
			return ""
		}
	}
	return s
}

// Get reads the static talkgroups of device.
func (c *Client) Get(ctx context.Context, token string, device uint32) (Statics, error) {
	w, err := c.do(ctx, http.MethodGet, device, token, nil)
	if err != nil {
		return Statics{}, err
	}
	s := Statics{Device: device, Enabled: w.Enabled == nil || *w.Enabled, Limit: w.Limit, SupportsTS1: w.SupportsTS1, SupportsTS2: w.SupportsTS2, Memberships: w.members()}
	return s, nil
}

func (c *Client) change(ctx context.Context, method, token string, device uint32, slot, group int) (Change, error) {
	body := struct {
		Slot      int `json:"slot"`
		Talkgroup int `json:"talkgroup"`
	}{slot, group}
	w, err := c.do(ctx, method, device, token, body)
	if err != nil {
		return Change{}, err
	}
	return Change{Changed: w.Changed, Memberships: w.members()}, nil
}

// Add makes group a static talkgroup of slot (idempotent).
func (c *Client) Add(ctx context.Context, token string, device uint32, slot, group int) (Change, error) {
	return c.change(ctx, http.MethodPost, token, device, slot, group)
}

// Remove deletes a static talkgroup of slot (idempotent).
func (c *Client) Remove(ctx context.Context, token string, device uint32, slot, group int) (Change, error) {
	return c.change(ctx, http.MethodDelete, token, device, slot, group)
}

// CheckGroup validates a talkgroup to add as static: 1 to 16777215 and not
// one of the protected ones.
func CheckGroup(group int) error {
	if group < 1 || group > MaxGroup {
		return fmt.Errorf("a talkgroup is a number from 1 to %d", MaxGroup)
	}
	for _, p := range Protected {
		if group == p {
			return fmt.Errorf("TGIF does not take talkgroup %d as static", group)
		}
	}
	return nil
}

// CheckSlot validates a slot: 1 or 2.
func CheckSlot(slot int) error {
	if slot != 1 && slot != 2 {
		return errors.New("the timeslot must be 1 or 2")
	}
	return nil
}

// CheckToken checks the shape of an API token: not empty, not long, with no
// space or control character. TGIF decides whether it is accepted.
func CheckToken(t string) error {
	if t == "" || len(t) > 4096 {
		return errors.New("the TGIF API token is empty or too long")
	}
	for _, r := range t {
		if r > unicode.MaxASCII || unicode.IsSpace(r) || unicode.IsControl(r) {
			return errors.New("the TGIF API token has a space or an unexpected character: paste it as it is")
		}
	}
	return nil
}
