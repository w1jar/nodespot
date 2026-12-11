// Package qsosync keeps the QSO log of two nodes on the same network in step (docs/QSO_SYNC.md).
//
// A node is a host for the clients that paired with it (it answers their requests) and the client of at most one host: as a
// client it pushes its own changes to the host and pulls the host's, every few minutes. Pairing takes a one-time code made on
// the host; the client gets a token for the sync endpoints and, over HTTPS, pins the host's certificate.
package qsosync

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/w1jar/nodespot/internal/qsolog"
	"github.com/w1jar/nodespot/internal/store"
)

// Store is what the service needs of the store.
type Store interface {
	GetSetting(k string) (string, error)
	SetSetting(k, v string) error
	SyncChanges(since int64, limit int) (store.SyncPage, error)
	ApplySync(qs []qsolog.QSO, del []store.Tombstone) (store.SyncResult, error)
	QSOSeq() (int64, error)
}

// Settings keys (nodespot.db).
const (
	keyClient  = "qsosync.client"  // this node as a client: its host (clientState)
	keyClients = "qsosync.clients" // this node as a host: its clients ([]hostClient)
)

const (
	codeTTL       = 10 * time.Minute
	codeMaxWrong  = 5
	interval      = 2 * time.Minute
	watchInterval = 15 * time.Second
	maxPages      = 1000
	// DefaultHTTPSPort is the HTTPS port assumed for an address without one (a node whose web port is not 80).
	DefaultHTTPSPort = "8443"
)

var (
	// ErrBadCode is a pairing code that is wrong, used or expired.
	ErrBadCode = errors.New("the pairing code is wrong or expired")
	// ErrNotPaired is a sync without a host.
	ErrNotPaired = errors.New("not paired with a host")
	// ErrBusy is a sync while one runs.
	ErrBusy = errors.New("a sync is running")
)

// Counts sums what a sync did on one side.
type Counts struct {
	Added   int `json:"added"`
	Updated int `json:"updated"`
	Merged  int `json:"merged"`
	Deleted int `json:"deleted"`
	Skipped int `json:"skipped"`
}

func (c *Counts) add(r store.SyncResult) {
	c.Added += r.Added
	c.Updated += r.Updated
	c.Merged += r.Merged
	c.Deleted += r.Deleted
	c.Skipped += r.Skipped
}

// LastRun is the outcome of the last successful sync.
type LastRun struct {
	Pushed Counts `json:"pushed"`
	Pulled Counts `json:"pulled"`
}

type clientState struct {
	URL         string    `json:"url"`
	Token       string    `json:"token"`
	Fingerprint string    `json:"fingerprint,omitempty"` // SHA-256 of the host's certificate (https)
	HostName    string    `json:"hostName"`
	HostEpoch   string    `json:"hostEpoch,omitempty"`
	PullCursor  int64     `json:"pullCursor"`
	PushCursor  int64     `json:"pushCursor"`
	LastSync    time.Time `json:"lastSync,omitzero"`
	LastError   string    `json:"lastError,omitempty"`
	Last        *LastRun  `json:"last,omitempty"`
	// ClockSkew is the host's clock minus this node's in seconds, measured at the last sync (Date header, to about a second).
	ClockSkew int64 `json:"clockSkew,omitempty"`
}

type hostClient struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	TokenHash string     `json:"tokenHash"`
	PairedAt  time.Time  `json:"pairedAt"`
	LastSeen  *time.Time `json:"lastSeen,omitempty"`
}

type pairCode struct {
	code    string
	expires time.Time
	wrong   int
}

// Service is the QSO log sync of this node.
type Service struct {
	Store  Store
	Logger *log.Logger
	// Name is this node's name as the other node shows it (the hostname).
	Name func() string
	// Now is the clock (tests); nil: time.Now.
	Now func() time.Time
	// Dial overrides the client's dialer (tests); nil: a plain net.Dialer.
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
	// Ports are this node's web ports: HTTP, and HTTPS (0 while HTTPS is off). They are shown with a pairing code and sent in
	// the discovery answer; nil: neither is offered.
	Ports func() (http, https int)
	// DiscoveryPort, FindTargets and Addrs override the UDP port, the broadcast addresses and the interface addresses (tests).
	DiscoveryPort int
	FindTargets   func() []string
	Addrs         func() ([]net.Addr, error)

	mu        sync.Mutex // guards code, answering, the settings keys and seen
	code      *pairCode
	answering bool                 // the discovery answerer runs
	seen      map[string]time.Time // client id to last contact (kept in memory; saved now and then)
	runMu     sync.Mutex           // one sync at a time
	syncing   atomic.Bool
	kickOnce  sync.Once
	kick      chan struct{}
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) logf(format string, a ...any) {
	if s.Logger != nil {
		s.Logger.Printf("qsosync: "+format, a...)
	}
}

func (s *Service) kickCh() chan struct{} {
	s.kickOnce.Do(func() { s.kick = make(chan struct{}, 1) })
	return s.kick
}

func (s *Service) name() string {
	n := ""
	if s.Name != nil {
		n = s.Name()
	}
	if n = cleanName(n); n == "" {
		n = "nodespot"
	}
	return n
}

// cleanName keeps a node name printable and short.
func cleanName(n string) string {
	n = strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, strings.TrimSpace(n))
	if r := []rune(n); len(r) > 64 {
		n = string(r[:64])
	}
	return n
}

func randHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

// ---------------------------------------------------------------- settings

func (s *Service) loadClient() (*clientState, error) {
	v, err := s.Store.GetSetting(keyClient)
	if errors.Is(err, store.ErrNotFound) || (err == nil && v == "") {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var c clientState
	if err := json.Unmarshal([]byte(v), &c); err != nil || c.URL == "" || c.Token == "" {
		return nil, nil
	}
	return &c, nil
}

func (s *Service) saveClient(c *clientState) error {
	if c == nil {
		return s.Store.SetSetting(keyClient, "")
	}
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return s.Store.SetSetting(keyClient, string(b))
}

func (s *Service) loadClients() ([]hostClient, error) {
	v, err := s.Store.GetSetting(keyClients)
	if errors.Is(err, store.ErrNotFound) || (err == nil && v == "") {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var cs []hostClient
	if err := json.Unmarshal([]byte(v), &cs); err != nil {
		return nil, nil
	}
	return cs, nil
}

func (s *Service) saveClients(cs []hostClient) error {
	if len(cs) == 0 {
		return s.Store.SetSetting(keyClients, "")
	}
	b, err := json.Marshal(cs)
	if err != nil {
		return err
	}
	return s.Store.SetSetting(keyClients, string(b))
}

// ---------------------------------------------------------------- status

// Code is a pairing code and when it stops working.
type Code struct {
	Code      string    `json:"code"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// ClientView is this node's host, as the UI shows it.
type ClientView struct {
	URL       string     `json:"url"`
	HostName  string     `json:"hostName"`
	Encrypted bool       `json:"encrypted"`
	LastSync  *time.Time `json:"lastSync,omitempty"`
	LastError string     `json:"lastError,omitempty"`
	Last      *LastRun   `json:"last,omitempty"`
	Syncing   bool       `json:"syncing"`
	// ClockSkew is the host's clock minus this node's (seconds); ClockWarning is set when it is large enough to matter: the
	// newer edit wins by the nodes' clocks.
	ClockSkew    int64  `json:"clockSkew"`
	ClockWarning string `json:"clockWarning,omitempty"`
}

// PairedClient is a node that syncs with this one.
type PairedClient struct {
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	PairedAt time.Time  `json:"pairedAt"`
	LastSeen *time.Time `json:"lastSeen,omitempty"`
}

// HostView is this node as a host.
type HostView struct {
	Code *Code `json:"code,omitempty"`
	// Addresses are this node's addresses for the other node to type, shown with the code.
	Addresses []string       `json:"addresses,omitempty"`
	Clients   []PairedClient `json:"clients"`
}

// Status is what GET /api/qsosync returns.
type Status struct {
	Client *ClientView `json:"client"`
	Host   HostView    `json:"host"`
}

// Status returns the sync state of this node.
func (s *Service) Status() (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := Status{Host: HostView{Clients: []PairedClient{}}}
	c, err := s.loadClient()
	if err != nil {
		return st, err
	}
	if c != nil {
		v := &ClientView{URL: c.URL, HostName: c.HostName, Encrypted: c.Fingerprint != "", LastError: c.LastError, Last: c.Last, Syncing: s.syncing.Load()}
		v.ClockSkew, v.ClockWarning = c.ClockSkew, clockWarning(c.ClockSkew)
		if !c.LastSync.IsZero() {
			t := c.LastSync
			v.LastSync = &t
		}
		st.Client = v
	}
	if s.code != nil && s.now().Before(s.code.expires) {
		st.Host.Code = &Code{Code: s.code.code, ExpiresAt: s.code.expires.UTC()}
		st.Host.Addresses = s.ownAddresses()
	}
	cs, err := s.loadClients()
	if err != nil {
		return st, err
	}
	for _, x := range cs {
		p := PairedClient{ID: x.ID, Name: x.Name, PairedAt: x.PairedAt, LastSeen: x.LastSeen}
		if t, ok := s.seen[x.ID]; ok {
			p.LastSeen = &t
		}
		st.Host.Clients = append(st.Host.Clients, p)
	}
	return st, nil
}

// maxSkew is the clock difference between the nodes that the status warns about.
const maxSkew = 10 // seconds

func clockWarning(skew int64) string {
	if skew > -maxSkew && skew < maxSkew {
		return ""
	}
	d, dir := skew, "ahead of"
	if d < 0 {
		d, dir = -d, "behind"
	}
	return fmt.Sprintf("The other node's clock is %s %s this one's. When a QSO is edited on both, the newer edit wins by these clocks: "+
		"turn on Network time (NTP) on both nodes under Settings, System, Overview.", (time.Duration(d) * time.Second).String(), dir)
}

// ---------------------------------------------------------------- host side

// codeEnc is Crockford's base32 (no I, L, O, U); NormalizeCode reads a typed O as 0 and I or L as 1.
var codeEnc = base32.NewEncoding("0123456789ABCDEFGHJKMNPQRSTVWXYZ").WithPadding(base32.NoPadding)

// NewCode makes a pairing code (20 characters, 100 bits), replacing an unused one.
func (s *Service) NewCode() (Code, error) {
	b := make([]byte, 13)
	if _, err := rand.Read(b); err != nil {
		return Code{}, err
	}
	c := codeEnc.EncodeToString(b)[:20]
	s.mu.Lock()
	defer s.mu.Unlock()
	s.code = &pairCode{code: c, expires: s.now().Add(codeTTL)}
	s.startAnswerLocked()
	return Code{Code: c, ExpiresAt: s.code.expires.UTC()}, nil
}

// NormalizeCode takes a code as typed: case, spaces and dashes do not count; O is read as 0, I and L as 1.
func NormalizeCode(c string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' {
			r = r - 'a' + 'A'
		}
		switch r {
		case ' ', '-', '\t':
			return -1
		case 'O':
			return '0'
		case 'I', 'L':
			return '1'
		}
		return r
	}, c)
}

// Pair is the host's side of pairing: a right code gives the client a token. Five wrong codes void the code.
func (s *Service) Pair(code, clientName string) (token, hostName string, err error) {
	code = NormalizeCode(code)
	s.mu.Lock()
	defer s.mu.Unlock()
	pc := s.code
	if pc == nil || !s.now().Before(pc.expires) {
		s.code = nil
		return "", "", ErrBadCode
	}
	if len(code) != len(pc.code) || subtle.ConstantTimeCompare([]byte(code), []byte(pc.code)) != 1 {
		if pc.wrong++; pc.wrong >= codeMaxWrong {
			s.code = nil
		}
		return "", "", ErrBadCode
	}
	s.code = nil
	token, err = randHex(32)
	if err != nil {
		return "", "", err
	}
	id, err := randHex(8)
	if err != nil {
		return "", "", err
	}
	cs, err := s.loadClients()
	if err != nil {
		return "", "", err
	}
	if clientName = cleanName(clientName); clientName == "" {
		clientName = "node"
	}
	cs = append(cs, hostClient{ID: id, Name: clientName, TokenHash: hashToken(token), PairedAt: s.now().UTC()})
	if err := s.saveClients(cs); err != nil {
		return "", "", err
	}
	s.logf("paired with %q", clientName)
	return token, s.name(), nil
}

// Authenticate checks a client's token (the Authorization: Bearer header value) and returns the client's id.
func (s *Service) Authenticate(token string) (string, bool) {
	if token == "" {
		return "", false
	}
	h := hashToken(token)
	s.mu.Lock()
	defer s.mu.Unlock()
	cs, err := s.loadClients()
	if err != nil {
		return "", false
	}
	id := ""
	for _, c := range cs {
		if subtle.ConstantTimeCompare([]byte(h), []byte(c.TokenHash)) == 1 {
			id = c.ID
		}
	}
	if id == "" {
		return "", false
	}
	now := s.now().UTC()
	if s.seen == nil {
		s.seen = map[string]time.Time{}
	}
	prev, had := s.seen[id]
	s.seen[id] = now
	// Save the last contact now and then, so it survives a restart without a write per request.
	if !had || now.Sub(prev) > 30*time.Minute {
		for i := range cs {
			if cs[i].ID == id {
				cs[i].LastSeen = &now
			}
		}
		_ = s.saveClients(cs)
	}
	return id, true
}

// RevokeClients unpairs every client of this host.
func (s *Service) RevokeClients() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen = nil
	return s.saveClients(nil)
}

// ---------------------------------------------------------------- client side

// NormalizeURL turns the address the user typed into the host's base URL: https:// when there is no scheme, port 8443 for
// https without one; no path, query or user.
func NormalizeURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("enter the other node's address")
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Hostname() == "" {
		return "", errors.New("the address is not valid")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", errors.New("the address must start with http:// or https://")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Trim(u.Path, "/") != "" {
		return "", errors.New("enter only the address (host and port), not a page")
	}
	host := u.Host
	if u.Port() == "" && u.Scheme == "https" {
		host = net.JoinHostPort(u.Hostname(), DefaultHTTPSPort)
	}
	return u.Scheme + "://" + host, nil
}

// Connect pairs this node with the host at rawURL using a code made there, then syncs once (in the background).
func (s *Service) Connect(ctx context.Context, rawURL, code string) error {
	base, err := NormalizeURL(rawURL)
	if err != nil {
		return err
	}
	if NormalizeCode(code) == "" {
		return errors.New("enter the pairing code")
	}
	pin := &pinState{}
	cl := s.httpClient(pin)
	var out pairResponse
	if err := cl.do(ctx, base, "POST", "/api/qsosync/pair", "", pairRequest{Code: NormalizeCode(code), Name: s.name()}, &out); err != nil {
		return err
	}
	if out.Token == "" {
		return errors.New("the other node gave no token")
	}
	c := &clientState{URL: base, Token: out.Token, HostName: cleanName(out.Name)}
	if strings.HasPrefix(base, "https://") {
		if c.Fingerprint = pin.seen(); c.Fingerprint == "" {
			return errors.New("the other node's certificate could not be read")
		}
	}
	s.runMu.Lock() // not while a sync of the old pairing runs
	s.mu.Lock()
	err = s.saveClient(c)
	s.mu.Unlock()
	s.runMu.Unlock()
	if err != nil {
		return err
	}
	s.logf("paired with host %q at %s", c.HostName, base)
	s.Kick()
	return nil
}

// ForgetHost unpairs this node from its host (the QSOs stay). The host keeps the token until it is revoked there; it is of
// no use to anyone else.
func (s *Service) ForgetHost() error {
	s.runMu.Lock()
	defer s.runMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveClient(nil)
}

// ForgetPairings removes this node's pairings, both ways: after a restore of a backup (docs/QSO_SYNC.md section 6). The
// backup's token must not let a copy of a node sync on another machine, and the cursors it holds are stale; the nodes pair again.
func ForgetPairings(st interface{ SetSetting(key, value string) error }) error {
	if err := st.SetSetting(keyClient, ""); err != nil {
		return err
	}
	return st.SetSetting(keyClients, "")
}

// Kick asks Run for a sync soon.
func (s *Service) Kick() {
	select {
	case s.kickCh() <- struct{}{}:
	default:
	}
}

// Run syncs as a client every 2 minutes, when kicked, and soon after a QSO changes here. It returns when ctx ends.
func (s *Service) Run(ctx context.Context) {
	tick := time.NewTicker(interval)
	defer tick.Stop()
	watch := time.NewTicker(watchInterval)
	defer watch.Stop()
	var watched int64 = -1
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-s.kickCh():
		case <-watch.C:
			// A change here that the host has not had: sync now rather than at the next tick.
			s.mu.Lock()
			c, _ := s.loadClient()
			s.mu.Unlock()
			if c == nil {
				continue
			}
			seq, err := s.Store.QSOSeq()
			if err != nil || seq <= c.PushCursor || seq == watched {
				continue
			}
			watched = seq
		}
		if err := s.SyncNow(ctx); err != nil && !errors.Is(err, ErrNotPaired) && !errors.Is(err, ErrBusy) && ctx.Err() == nil {
			s.logf("%v", err)
		}
	}
}

// SyncNow runs one sync with the host: pull the host's changes, then push this node's.
func (s *Service) SyncNow(ctx context.Context) error {
	if !s.runMu.TryLock() {
		return ErrBusy
	}
	defer s.runMu.Unlock()
	s.mu.Lock()
	c, err := s.loadClient()
	s.mu.Unlock()
	if err != nil {
		return err
	}
	if c == nil {
		return ErrNotPaired
	}
	s.syncing.Store(true)
	defer s.syncing.Store(false)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	run, err := s.syncOnce(ctx, c)
	s.mu.Lock()
	defer s.mu.Unlock()
	// The pairing may have changed meanwhile (Unpair, Connect): only record the outcome for the same one.
	if cur, _ := s.loadClient(); cur == nil || cur.Token != c.Token {
		return err
	}
	if err != nil {
		c.LastError = err.Error()
	} else {
		c.LastError = ""
		c.LastSync = s.now().UTC()
		c.Last = run
	}
	if serr := s.saveClient(c); serr != nil && err == nil {
		err = serr
	}
	return err
}

// syncOnce does the work of SyncNow; it saves the cursors of c after each page.
func (s *Service) syncOnce(ctx context.Context, c *clientState) (*LastRun, error) {
	run := &LastRun{}
	pin := &pinState{want: c.Fingerprint}
	cl := s.httpClient(pin)
	defer func() {
		if cl.dated {
			c.ClockSkew = int64(cl.skew.Round(time.Second) / time.Second)
		}
	}()
	save := func() error {
		s.mu.Lock()
		defer s.mu.Unlock()
		if cur, _ := s.loadClient(); cur == nil || cur.Token != c.Token {
			return ErrNotPaired
		}
		return s.saveClient(c)
	}
	// Pull.
	for i := 0; ; i++ {
		if i >= maxPages {
			return run, errors.New("too many changes in one sync")
		}
		var page store.SyncPage
		if err := cl.do(ctx, c.URL, "GET", fmt.Sprintf("/api/qsosync/changes?since=%d&limit=%d", c.PullCursor, store.SyncPageMax), c.Token, nil, &page); err != nil {
			return run, err
		}
		if page.Epoch != c.HostEpoch {
			known := c.HostEpoch != ""
			c.HostEpoch = page.Epoch
			if known {
				// The host's QSO log is a new one (reinstalled): start over both ways.
				s.logf("the host's QSO log is new: syncing everything again")
				asked := c.PullCursor
				c.PullCursor, c.PushCursor = 0, 0
				if asked != 0 {
					continue // this page started at the old cursor
				}
			}
		}
		r, err := s.Store.ApplySync(page.QSOs, page.Deleted)
		if err != nil {
			return run, err
		}
		run.Pulled.add(r)
		if page.Next > c.PullCursor {
			c.PullCursor = page.Next
		}
		if err := save(); err != nil {
			return run, err
		}
		if !page.More {
			break
		}
	}
	// Push.
	for i := 0; ; i++ {
		if i >= maxPages {
			return run, errors.New("too many changes in one sync")
		}
		page, err := s.Store.SyncChanges(c.PushCursor, store.SyncPageMax)
		if err != nil {
			return run, err
		}
		if len(page.QSOs) > 0 || len(page.Deleted) > 0 {
			var r store.SyncResult
			if err := cl.do(ctx, c.URL, "POST", "/api/qsosync/changes", c.Token, ChangesRequest{QSOs: page.QSOs, Deleted: page.Deleted}, &r); err != nil {
				return run, err
			}
			run.Pushed.add(r)
		}
		if page.Next > c.PushCursor {
			c.PushCursor = page.Next
		}
		if err := save(); err != nil {
			return run, err
		}
		if !page.More {
			break
		}
	}
	return run, nil
}
