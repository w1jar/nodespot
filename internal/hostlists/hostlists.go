// Package hostlists keeps the reflector and master lists the Modes page
// offers (DMR masters, YSF, M17 and D-Star reflectors, P25 and NXDN
// talkgroups): it
// downloads them once a day (sooner after a failure), serves them to the
// pickers and resolves a picked entry to a tune target.
package hostlists

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/w1jar/nodespot/internal/useragent"
	"io"
	"log"
	"math/rand"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/dstar"
	proto "github.com/w1jar/nodespot/internal/dv/m17"
	"github.com/w1jar/nodespot/internal/native/mode"
)

const (
	// DefaultBaseURL is where the files are downloaded from: <base><file>.
	DefaultBaseURL = "https://www.pistar.uk/downloads/"
	// SettingBaseURL overrides DefaultBaseURL (a mirror, a test server).
	SettingBaseURL = "hostlists.base_url"

	// MaxFile caps one download.
	MaxFile = 4 << 20
	// Interval is the period between checks, Jitter the random spread (plus
	// or minus) added to it.
	Interval = 24 * time.Hour
	Jitter   = time.Hour
	// FirstDelay is the wait before the first check after the start, when
	// every list is already on disk. A missing list is fetched at once.
	FirstDelay = 60 * time.Second
	// RetryAfter is the wait before the next check after a failed one (no
	// network yet at boot, a clock not yet set, the server down). It is also
	// the cap of the backoff used while a list is missing.
	RetryAfter = 10 * time.Minute
	// RetryMin is the first wait after a failed check while a list is
	// missing; each further failure doubles it, up to RetryAfter.
	RetryMin = 30 * time.Second
	// ManualEvery is the least time between two manual refreshes.
	ManualEvery = 10 * time.Minute
	// Timeout bounds one file's download.
	Timeout = 30 * time.Second

	metaName = "meta.json"
)

// Modes are the host lists (the host list files), in display order.
// The D-Star mode uses three of them: "dplus" (REF reflectors), "dextra"
// (XRF reflectors) and "dcs" (DCS reflectors, and XLX reflectors, which also
// take DExtra).
var Modes = []string{"dmr", "ysf", "p25", "nxdn", "m17", ModeDPlus, ModeDExtra, ModeDCS}

// The D-Star host lists, and the mode name that resolves through them.
const (
	ModeDPlus  = "dplus"
	ModeDExtra = "dextra"
	ModeDCS    = "dcs"
	ModeDStar  = "dstar"
)

// ListOf is the host list a tune to value in mode m resolves through: the
// D-Star mode's lists by the reflector's prefix, else m itself. It is ""
// when m has no list.
func ListOf(m, value string) string {
	if strings.ToLower(m) == ModeDStar {
		name := strings.ToUpper(strings.TrimSpace(value))
		if t, err := dstar.ParseTarget(name); err == nil {
			name = t.Reflector
		}
		return dstarList(name)
	}
	if ValidMode(m) {
		return m
	}
	return ""
}

// dstarList is the host list a D-Star reflector is in: REF in the DPlus
// list, XRF in the DExtra list, DCS and XLX in the DCS list.
func dstarList(reflector string) string {
	switch r := strings.ToUpper(reflector); {
	case strings.HasPrefix(r, "REF"):
		return ModeDPlus
	case strings.HasPrefix(r, "XRF"):
		return ModeDExtra
	}
	return ModeDCS
}

// Talkgroup lists: the descriptive names of the BrandMeister and TGIF
// talkgroups ("91 World-wide"). They come from the networks' own JSON APIs,
// not the base URL, are optional (a failure never fails a refresh and
// never makes the retry quicker) and keep their last good copy like the rest.
const (
	ModeBMTG   = "bmtg"
	ModeTGIFTG = "tgiftg"
	// ModeBeaconTG is the room list of the QSO One Beacon network, scraped
	// from its guide page (see beacon.go for the schedule).
	ModeBeaconTG = "beacontg"

	// BMTalkgroupsURL and TGIFTalkgroupsURL are where the lists come from.
	BMTalkgroupsURL   = "https://api.brandmeister.network/v2/talkgroup"
	TGIFTalkgroupsURL = "https://api.tgif.network/dmr/talkgroups/json"
	// BeaconRoomsURL is the QSO One Beacon room guide (HTML).
	BeaconRoomsURL = "https://qso1.net/guides/beacon-rooms"
)

// TGModes are the optional lists, after Modes in the status: the talkgroup
// lists and the names of the D-Star reflectors.
var TGModes = []string{ModeBMTG, ModeTGIFTG, ModeBeaconTG, ModeIPSC3, ModeXLX}

// allModes is Modes then TGModes.
var allModes = append(append([]string{}, Modes...), TGModes...)

func isTG(mode string) bool {
	return mode == ModeBMTG || mode == ModeTGIFTG || mode == ModeBeaconTG || mode == ModeIPSC3 || mode == ModeXLX
}

var files = map[string]string{
	"dmr":  "DMR_Hosts.txt",
	"ysf":  "YSF_Hosts.txt",
	"p25":  "P25_Hosts.txt",
	"nxdn": "NXDN_Hosts.txt",
	"m17":  "M17_Hosts.txt",
	// Pi-Star's D-Star lists: reflector and address, no port.
	ModeDPlus:  "DPlus_Hosts.txt",
	ModeDExtra: "DExtra_Hosts.txt",
	ModeDCS:    "DCS_Hosts.txt",
	// The talkgroup lists are kept as served (JSON).
	ModeBMTG:   "BM_Talkgroups.json",
	ModeTGIFTG: "TGIF_Talkgroups.json",
	// The Beacon room list is the guide page as served (HTML).
	ModeBeaconTG: "Beacon_Rooms.html",
	// The IPSC3 servers and their talkgroups: a compact JSON file made by the node.
	ModeIPSC3: "IPSC3_Servers.json",
	// The XLX directory, as served (XML).
	ModeXLX: "XLX_Reflectors.xml",
}

// ValidMode reports whether m is one of dmr, ysf, p25, nxdn, m17, dplus,
// dextra, dcs, bmtg, tgiftg, beacontg, ipsc3, xlxnames.
func ValidMode(m string) bool { _, ok := files[m]; return ok }

var (
	// ErrNoList: no list has been downloaded for the mode yet.
	ErrNoList = errors.New("no_list: the list is not available on this node yet")
	// ErrBusy: a refresh is already running.
	ErrBusy = errors.New("a refresh is already running")
	// ErrTooSoon: a manual refresh was done less than ManualEvery ago.
	ErrTooSoon = errors.New("the lists were refreshed a moment ago")
	// ErrDisabled: digital modes are off, so the lists are not kept.
	ErrDisabled = errors.New("digital modes are not enabled")
)

// Settings is the part of the store the base URL override is read from.
type Settings interface {
	GetSetting(k string) (string, error)
}

// Options configure a Manager.
type Options struct {
	// Dir is the directory the files are kept in (required).
	Dir      string
	Version  string // for the User-Agent "nodespot/<version>"
	Client   *http.Client
	Settings Settings // nil: the default base URL
	Logger   *log.Logger
	Now      func() time.Time
	// Enabled says whether digital modes are on; the lists are downloaded
	// only then. Nil: always.
	Enabled func() bool
	// FirstDelay overrides the wait before the first check.
	FirstDelay time.Duration
	// Interval overrides the period between checks (Jitter is added).
	Interval time.Duration
	// Retry overrides RetryAfter (the wait after a failure once every list
	// is on disk, and the cap of the backoff before that).
	Retry time.Duration
	// RetryMin overrides RetryMin (the first backoff step while a list is
	// missing).
	RetryMin time.Duration
	// OnChange is called after the status changed.
	OnChange func()
	// BeaconWanted says whether the Beacon room list is wanted at all (a
	// Beacon connection is set up and added to the mode row); when it returns
	// false no request for the list is made, by any route. Nil: always.
	// Call PokeBeacon when its answer may have changed.
	BeaconWanted func() bool
	// BeaconPoll is how often the Beacon schedule is looked at (default
	// one minute).
	BeaconPoll time.Duration
	// IPSC3ViewURL overrides where a server'"'"'s own API (its ipsc3view
	// document) is downloaded from, given the server's host name. Nil:
	// https://<host>/api/ipsc3view.
	IPSC3ViewURL func(host string) string
	// TGURLs overrides where the optional lists are downloaded from (keys
	// ModeBMTG, ModeTGIFTG, ModeBeaconTG, ModeIPSC3, ModeXLX). Without an entry the real URL is used, except
	// when the base URL is overridden (a mirror, a test server): then
	// the optional list is not downloaded.
	TGURLs map[string]string
}

// ListStatus is the state of one list.
type ListStatus struct {
	Entries int    `json:"entries"`
	Updated string `json:"updated,omitempty"` // RFC 3339: the file was last replaced
	Checked string `json:"checked,omitempty"` // the last successful check
	Error   string `json:"error,omitempty"`
}

// Status is what the page shows.
type Status struct {
	Busy  bool                  `json:"busy,omitempty"`
	Lists map[string]ListStatus `json:"lists"`
	// NextManual is when a manual refresh is allowed again (RFC 3339,
	// empty: now).
	NextManual string `json:"nextManual,omitempty"`
}

type fileMeta struct {
	ETag         string    `json:"etag,omitempty"`
	LastModified string    `json:"lastModified,omitempty"`
	Updated      time.Time `json:"updated,omitempty"`
	Checked      time.Time `json:"checked,omitempty"`
	// Slot is used by the Beacon room list only: the node's random second of
	// the UTC day for its daily check.
	Slot *int `json:"slot,omitempty"`
}

type loaded struct {
	items []Item
	etag  string
	once  sync.Once
	byNum map[string]string  // talkgroup lists: number to name, built on first lookup
	ipsc3 []mode.IPSC3Server // the IPSC3 list: the servers
}

// Manager downloads the lists on a schedule and serves lookups from them.
type Manager struct {
	o Options

	mu         sync.Mutex
	lists      map[string]*loaded
	meta       map[string]fileMeta
	errs       map[string]string
	busy       bool
	lastManual time.Time

	beaconAttempt time.Time // see lastBeaconAttempt
	beaconPoke    chan struct{}
}

// New returns a Manager; Run loads the files and keeps them fresh.
func New(o Options) *Manager {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Logger == nil {
		o.Logger = log.Default()
	}
	if o.Client == nil {
		o.Client = &http.Client{Timeout: Timeout}
	}
	if o.FirstDelay <= 0 {
		o.FirstDelay = FirstDelay
	}
	if o.Interval <= 0 {
		o.Interval = Interval
	}
	if o.Retry <= 0 {
		o.Retry = RetryAfter
	}
	if o.RetryMin <= 0 {
		o.RetryMin = RetryMin
	}
	if o.RetryMin > o.Retry {
		o.RetryMin = o.Retry
	}
	return &Manager{o: o, lists: map[string]*loaded{}, meta: map[string]fileMeta{}, errs: map[string]string{}, beaconPoke: make(chan struct{}, 1)}
}

func (m *Manager) path(mode string) string { return filepath.Join(m.o.Dir, files[mode]) }

func (m *Manager) changed() {
	if m.o.OnChange != nil {
		m.o.OnChange()
	}
}

func (m *Manager) enabled() bool { return m.o.Enabled == nil || m.o.Enabled() }

// baseURL is the setting when it is a valid http(s) URL, else the default,
// always with a trailing slash.
func (m *Manager) baseURL() string {
	b := DefaultBaseURL
	if m.o.Settings != nil {
		if v, err := m.o.Settings.GetSetting(SettingBaseURL); err == nil && strings.TrimSpace(v) != "" {
			if u, err := url.Parse(strings.TrimSpace(v)); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
				b = strings.TrimSpace(v)
			}
		}
	}
	if !strings.HasSuffix(b, "/") {
		b += "/"
	}
	return b
}

// tgURL is where the talkgroup list of mode is downloaded from; "" when it is
// not (the base URL is overridden and the list has no URL of its own).
func (m *Manager) tgURL(mode string) string {
	if u := m.o.TGURLs[mode]; u != "" {
		return u
	}
	if m.baseURL() != DefaultBaseURL {
		return ""
	}
	switch mode {
	case ModeBMTG:
		return BMTalkgroupsURL
	case ModeBeaconTG:
		return BeaconRoomsURL
	case ModeIPSC3:
		return IPSC3DirectoryURL
	case ModeXLX:
		return XLXDirectoryURL
	}
	return TGIFTalkgroupsURL
}

// load parses data into a list; it has to hold at least one entry.
func load(mode string, data []byte) (*loaded, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if mode == ModeIPSC3 {
		servers := ParseIPSC3Servers(data)
		if len(servers) == 0 {
			return nil, errors.New("the list has no usable entries")
		}
		sum := sha256.Sum256(data)
		return &loaded{items: ipsc3Items(servers), etag: hex.EncodeToString(sum[:8]), ipsc3: servers}, nil
	}
	items := parse(mode, data)
	if len(items) == 0 {
		return nil, errors.New("the list has no usable entries")
	}
	if mode == ModeBeaconTG && len(items) < minBeaconRooms {
		return nil, fmt.Errorf("the page lists only %d rooms (looks wrong)", len(items))
	}
	limit := Max
	if isTG(mode) {
		limit = MaxTG
	}
	if len(items) > limit {
		items = items[:limit]
	}
	sum := sha256.Sum256(data)
	return &loaded{items: items, etag: hex.EncodeToString(sum[:8])}, nil
}

// Load reads the files and the meta data from disk. A missing file is not an
// error; an unusable one is reported in the status.
func (m *Manager) Load() {
	var meta map[string]fileMeta
	if b, err := os.ReadFile(filepath.Join(m.o.Dir, metaName)); err == nil {
		_ = json.Unmarshal(b, &meta)
	}
	for _, mode := range allModes {
		data, err := readFile(m.path(mode))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		var l *loaded
		if err == nil {
			l, err = load(mode, data)
		}
		m.mu.Lock()
		if err != nil {
			m.errs[mode] = "the saved list is unusable: " + err.Error()
		} else {
			m.lists[mode] = l
			if mt, ok := meta[mode]; ok {
				m.meta[mode] = mt
			}
		}
		m.mu.Unlock()
	}
	// The Beacon schedule's slot survives even when the list is missing.
	m.mu.Lock()
	if cur := m.meta[ModeBeaconTG]; cur.Slot == nil {
		if mt, ok := meta[ModeBeaconTG]; ok && mt.Slot != nil {
			cur.Slot = mt.Slot
			m.meta[ModeBeaconTG] = cur
		}
	}
	m.mu.Unlock()
	m.changed()
}

func statRegular(p string) (os.FileInfo, error) {
	fi, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	return fi, nil
}

func readFile(p string) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxFile+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxFile {
		return nil, errors.New("file too large")
	}
	return data, nil
}

// Get returns one list; ErrNoList when none was downloaded yet.
func (m *Manager) Get(mode string) (List, error) {
	if !ValidMode(mode) {
		return List{}, errors.New("invalid mode")
	}
	m.mu.Lock()
	l, names := m.lists[mode], m.lists[ModeXLX]
	m.mu.Unlock()
	if l == nil {
		return List{}, ErrNoList
	}
	if isDStarList(mode) && names != nil {
		return List{Mode: mode, Items: nameDStar(l.items, names.items), ETag: l.etag + "-" + names.etag}, nil
	}
	return List{Mode: mode, Items: append([]Item(nil), l.items...), ETag: l.etag, Truncated: false}, nil
}

// Resolve turns a picked value into a tune target. mode is YSF, P25, NXDN,
// M17 or DSTAR (any case). For YSF the value is a reflector id, a name or
// host:port, each with an optional DG-ID ("12345#22"); for P25 and NXDN a talkgroup; for M17 "M17-XXX C" and for D-Star
// "XRF757 C" or "REF001 C" (reflector and module), whose Room is that same text (a D-Star
// target gets its protocol's port: the lists carry none). ok is false for a
// value that is not in the list (a literal YSF host:port needs no list).
func (m *Manager) Resolve(mode, value string) (ctl.Target, bool) {
	mode = strings.ToLower(mode)
	if mode == ModeDStar {
		t, err := dstar.ParseTarget(value)
		if err != nil {
			return ctl.Target{}, false
		}
		m.mu.Lock()
		l, names := m.lists[dstarList(t.Reflector)], m.lists[ModeXLX]
		m.mu.Unlock()
		if l == nil {
			return ctl.Target{}, false
		}
		for _, it := range l.items {
			if it.Value == t.Reflector {
				if names != nil {
					it = nameDStar([]Item{it}, names.items)[0]
				}
				return ctl.Target{Room: t.String(), Name: it.Name, Host: it.Address, Port: t.Proto.Port()}, true
			}
		}
		return ctl.Target{}, false
	}
	if mode == "ysf" {
		if host, port, ok := splitHostPort(value); ok {
			return ctl.Target{Host: host, Port: port}, true
		}
	}
	if mode != "ysf" && mode != "p25" && mode != "nxdn" && mode != "m17" {
		return ctl.Target{}, false
	}
	module := ""
	if mode == "m17" {
		// "M17-XXX C": look the reflector up, keep the module in the Room.
		refl, mod, err := proto.ParseTarget(value)
		if err != nil {
			return ctl.Target{}, false
		}
		value, module = refl, " "+string(mod)
	}
	m.mu.Lock()
	l := m.lists[mode]
	m.mu.Unlock()
	if l != nil {
		for _, it := range l.items {
			if it.Value == value || (mode == "ysf" && it.Name == value) {
				return ctl.Target{Room: it.Value + module, Name: it.Name, Host: it.Address, Port: it.Port}, true
			}
		}
	}
	if mode == "ysf" {
		// Only now, as a name may end like a DG-ID.
		if refl, dgid := splitDGID(value); refl != strings.TrimSpace(value) {
			t, ok := m.Resolve(mode, refl)
			if t.Room != "" {
				t.Room = joinDGID(t.Room, dgid)
			}
			return t, ok
		}
	}
	return ctl.Target{}, false
}

// The parameters called mode hide the package.
var splitDGID, joinDGID = mode.SplitDGID, mode.JoinDGID

func splitHostPort(s string) (string, int, bool) {
	i := strings.LastIndex(s, ":")
	if i < 1 || !reHost.MatchString(s[:i]) {
		return "", 0, false
	}
	p := s[i+1:]
	if len(p) > 1 && p[0] == '0' {
		return "", 0, false
	}
	n, ok := listPort(p)
	return s[:i], n, ok
}

// Status reports the state of every list.
func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := Status{Busy: m.busy, Lists: map[string]ListStatus{}}
	for _, mode := range allModes {
		ls := ListStatus{Error: m.errs[mode]}
		if l := m.lists[mode]; l != nil {
			ls.Entries = len(l.items)
		}
		if mt, ok := m.meta[mode]; ok {
			if !mt.Updated.IsZero() {
				ls.Updated = mt.Updated.UTC().Format(time.RFC3339)
			}
			if !mt.Checked.IsZero() {
				ls.Checked = mt.Checked.UTC().Format(time.RFC3339)
			}
		}
		st.Lists[mode] = ls
	}
	if !m.lastManual.IsZero() {
		if next := m.lastManual.Add(ManualEvery); next.After(m.o.Now()) {
			st.NextManual = next.UTC().Format(time.RFC3339)
		}
	}
	return st
}

// missing reports whether a list of any mode is not loaded.
func (m *Manager) missing() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, mode := range Modes {
		if m.lists[mode] == nil {
			return true
		}
	}
	return false
}

// retryWait is the wait after the nth failed check in a row (n >= 1) while a
// list is missing: RetryMin, doubled each time, capped at Retry.
func (m *Manager) retryWait(n int) time.Duration {
	d := m.o.RetryMin
	for i := 1; i < n && d < m.o.Retry; i++ {
		d *= 2
	}
	if d > m.o.Retry {
		d = m.o.Retry
	}
	return d
}

// Run loads the files, then checks for new ones and again about once a day
// (with jitter), until ctx ends. The first check comes after FirstDelay, or
// at once when a list is missing (a fresh install). While a list is missing a
// failed check is retried after RetryMin, doubling up to Retry; once every
// list is on disk a failure is retried after Retry.
func (m *Manager) Run(ctx context.Context) {
	m.Load()
	go m.runBeacon(ctx)
	d := m.o.FirstDelay
	if m.missing() {
		d = 0
	}
	t := time.NewTimer(d)
	defer t.Stop()
	fails := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		next := m.o.Interval + time.Duration(rand.Int63n(int64(2*Jitter))) - Jitter
		if m.enabled() {
			if err := m.refresh(ctx, false); err != nil && !errors.Is(err, ErrBusy) {
				fails++
				next = m.o.Retry
				if m.missing() {
					next = m.retryWait(fails)
				}
				m.o.Logger.Printf("hostlists: %v (trying again in %s)", err, next)
			} else {
				fails = 0
			}
		} else {
			next = 5 * time.Minute // look again soon: the enable may come any time
		}
		t.Reset(next)
	}
}

// RefreshIfMissing starts a background download when the list of mode is not
// loaded and reports whether the list is missing. It is not a manual refresh
// (it does not count against ManualEvery) and does nothing when a download is
// already running or digital modes are off.
func (m *Manager) RefreshIfMissing(mode string) bool {
	if !ValidMode(mode) {
		return false
	}
	m.mu.Lock()
	missing := m.lists[mode] == nil
	busy := m.busy
	m.mu.Unlock()
	if mode == ModeBeaconTG {
		// Only this list, and not within BeaconRetry of a failed attempt.
		if missing && !busy && m.beaconDue() {
			go func() { _ = m.refreshModes(context.Background(), false, []string{ModeBeaconTG}) }()
		}
		return missing
	}
	if missing && !busy && m.enabled() {
		go func() { _ = m.refresh(context.Background(), false) }()
	}
	return missing
}

// Refresh downloads the lists now (the button on the page). It waits, is
// refused while another refresh runs (ErrBusy) or when the last manual one
// was less than ManualEvery ago (ErrTooSoon), and while digital modes are off.
func (m *Manager) Refresh(ctx context.Context) error {
	if !m.enabled() {
		return ErrDisabled
	}
	m.mu.Lock()
	if !m.lastManual.IsZero() && m.o.Now().Sub(m.lastManual) < ManualEvery {
		m.mu.Unlock()
		return ErrTooSoon
	}
	if m.busy {
		m.mu.Unlock()
		return ErrBusy
	}
	m.lastManual = m.o.Now()
	m.mu.Unlock()
	err := m.refresh(ctx, true)
	if err != nil && !errors.Is(err, ErrBusy) {
		// A refresh that got nothing does not count: the user may try again
		// at once (the network was down, say).
		m.mu.Lock()
		n := 0
		for _, mode := range Modes { // the optional talkgroup lists do not count
			if m.errs[mode] != "" {
				n++
			}
		}
		if n >= len(Modes) {
			m.lastManual = time.Time{}
		}
		m.mu.Unlock()
	}
	return err
}

// refresh downloads every list; the first error is returned, the others are
// kept in the status. force skips the conditional headers.
func (m *Manager) refresh(ctx context.Context, force bool) error {
	modes := make([]string, 0, len(allModes))
	for _, mode := range allModes {
		// The Beacon list has its own schedule: only a missing one is fetched here.
		if mode == ModeBeaconTG && !m.beaconMissingDue() {
			continue
		}
		modes = append(modes, mode)
	}
	return m.refreshModes(ctx, force, modes)
}

// refreshModes downloads the given lists (see refresh).
func (m *Manager) refreshModes(ctx context.Context, force bool, modes []string) error {
	m.mu.Lock()
	if m.busy {
		m.mu.Unlock()
		return ErrBusy
	}
	m.busy = true
	m.mu.Unlock()
	m.changed()
	defer func() {
		m.mu.Lock()
		m.busy = false
		m.mu.Unlock()
		m.changed()
	}()
	if m.o.Dir == "" {
		return errors.New("no data directory")
	}
	if err := os.MkdirAll(m.o.Dir, 0o755); err != nil {
		return err
	}
	// The node daemon runs as another user and reads the lists. MkdirAll's
	// mode is cut by the umask (0027 under systemd gives 0750), so set it
	// explicitly, on every refresh, to repair a folder made earlier.
	if err := os.Chmod(m.o.Dir, 0o755); err != nil {
		return err
	}
	var first error
	for _, mode := range modes {
		if isTG(mode) && m.tgURL(mode) == "" {
			continue
		}
		err := m.fetch(ctx, mode, force)
		m.mu.Lock()
		if err != nil {
			if !errors.Is(err, errBeaconTooSoon) && !errors.Is(err, errBeaconNotWanted) { // a refusal is not a failure of the list
				m.errs[mode] = err.Error()
			}
		} else {
			delete(m.errs, mode)
		}
		m.mu.Unlock()
		if err != nil && first == nil && !isTG(mode) {
			first = fmt.Errorf("%s: %w", mode, err)
		}
		if ctx.Err() != nil {
			break
		}
	}
	m.mu.Lock()
	m.saveMetaLocked()
	m.mu.Unlock()
	return first
}

// fetch downloads one file. On any failure the last good copy stays.
func (m *Manager) fetch(ctx context.Context, mode string, force bool) error {
	m.mu.Lock()
	mt := m.meta[mode]
	have := m.lists[mode] != nil
	m.mu.Unlock()
	if mode == ModeBeaconTG {
		// The hard rule: never more than one request per BeaconMinGap, whoever
		// asks. The attempt is recorded before the request goes out.
		if !m.beaconWanted() {
			return errBeaconNotWanted
		}
		if err := m.beaconReserve(); err != nil {
			return err
		}
	}

	if mode == ModeIPSC3 {
		return m.fetchIPSC3(ctx)
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	u := m.baseURL() + files[mode]
	if isTG(mode) {
		u = m.tgURL(mode)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", useragent.For(m.o.Version))
	if !force && have {
		if mt.ETag != "" {
			req.Header.Set("If-None-Match", mt.ETag)
		}
		if mt.LastModified != "" {
			req.Header.Set("If-Modified-Since", mt.LastModified)
		}
	}
	resp, err := m.o.Client.Do(req)
	if err != nil {
		return fmt.Errorf("download failed: %w", err)
	}
	defer resp.Body.Close()
	now := m.o.Now()
	switch {
	case resp.StatusCode == http.StatusNotModified && have:
		m.mu.Lock()
		mt.Checked = now
		m.meta[mode] = mt
		m.mu.Unlock()
		return nil
	case resp.StatusCode != http.StatusOK:
		return fmt.Errorf("download failed: HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > MaxFile {
		return fmt.Errorf("the list is larger than %d MiB", MaxFile>>20)
	}
	tmp, err := os.CreateTemp(m.o.Dir, ".dl-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() {
		tmp.Close()
		os.Remove(tmpName) // gone after a successful rename
	}()
	n, err := io.Copy(tmp, io.LimitReader(resp.Body, MaxFile+1))
	if err != nil {
		return fmt.Errorf("download failed: %w", err)
	}
	if n > MaxFile {
		return fmt.Errorf("the list is larger than %d MiB", MaxFile>>20)
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		return err
	}
	data, err := readFile(tmpName)
	if err != nil {
		return err
	}
	l, err := load(mode, data)
	if err != nil {
		return fmt.Errorf("the downloaded list was rejected: %w", err)
	}
	if err := os.Rename(tmpName, m.path(mode)); err != nil {
		return err
	}
	m.mu.Lock()
	m.lists[mode] = l
	m.meta[mode] = fileMeta{ETag: resp.Header.Get("ETag"), LastModified: resp.Header.Get("Last-Modified"), Updated: now, Checked: now, Slot: mt.Slot}
	m.mu.Unlock()
	return nil
}

func (m *Manager) saveMetaLocked() {
	b, err := json.Marshal(m.meta)
	if err != nil {
		return
	}
	p := filepath.Join(m.o.Dir, metaName)
	tmp := p + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		_ = os.Rename(tmp, p)
	}
}
