package statpost

import (
	"context"
	"errors"
	"github.com/w1jar/nodespot/internal/useragent"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Defaults and limits, as in app_rpt.
const (
	DefaultURL      = "https://stats.allstarlink.org/uhandler"
	DefaultInterval = 60 * time.Second
	MinInterval     = 30 * time.Second
	MaxInterval     = 600 * time.Second
	DefaultTimeout  = 10 * time.Second
	maxDrain        = 64 << 10
)

// Link modes, the letter in front of a node in the nodes list.
const (
	ModeTransceive = 'T'
	ModeMonitor    = 'R'
	ModeConnecting = 'C'
)

// Link is one adjacent link.
type Link struct {
	Node string
	Mode rune // ModeTransceive, ModeMonitor or ModeConnecting
}

// Clock abstracts time for tests.
type Clock interface {
	Now() time.Time
	After(d time.Duration) <-chan time.Time
}

type realClock struct{}

func (realClock) Now() time.Time                         { return time.Now() }
func (realClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

// ClampInterval limits an interval to MinInterval..MaxInterval; zero or
// less gives DefaultInterval.
func ClampInterval(d time.Duration) time.Duration {
	switch {
	case d <= 0:
		return DefaultInterval
	case d < MinInterval:
		return MinInterval
	case d > MaxInterval:
		return MaxInterval
	}
	return d
}

// Config configures a Reporter.
type Config struct {
	Node     string        // node number
	URL      string        // default DefaultURL
	Interval time.Duration // clamped to 30..600 s; default 60 s
	// Version is sent as apprptvers (nodespot's own version).
	Version string
	// Links returns the current adjacent links. Nil: none.
	Links func() []Link
	// Running reports whether the node is running. A node that is not
	// sends no reports, like a stopped app_rpt, so that it does not
	// overwrite the reports of another machine with the same node number.
	// Nil: always running.
	Running func() bool

	HTTPClient *http.Client // default: 10 s timeout, default transport
	Clock      Clock
	Logger     *slog.Logger
}

// Reporter sends the reports.
type Reporter struct {
	cfg Config
	cl  Clock
	hc  *http.Client
	log *slog.Logger

	seq      uint64 // guarded by mu
	inflight bool

	mu      sync.Mutex
	cancel  context.CancelFunc
	ctx     context.Context
	wg      sync.WaitGroup
	started time.Time
	keyed   bool
	changed time.Time // last key change; zero if never
	keyups  int
	txTotal time.Duration
	failing bool // the last report failed (a failure streak)

	kick chan struct{} // LinksChanged: link post soon
}

// LinkPostDelay is how soon after LinksChanged the link post goes out, as
// app_rpt's LINKPOSTSHORTTIME: short enough that the stats page follows a
// link at once, long enough to fold a burst of changes into one post.
const LinkPostDelay = 200 * time.Millisecond

// New validates cfg and returns a stopped Reporter.
func New(cfg Config) (*Reporter, error) {
	if strings.TrimSpace(cfg.Node) == "" {
		return nil, errors.New("statpost: node is required")
	}
	if cfg.URL == "" {
		cfg.URL = DefaultURL
	}
	if _, err := url.Parse(cfg.URL); err != nil {
		return nil, errors.New("statpost: bad URL")
	}
	cfg.Interval = ClampInterval(cfg.Interval)
	if cfg.Version == "" {
		cfg.Version = "dev"
	}
	r := &Reporter{cfg: cfg, cl: cfg.Clock, hc: cfg.HTTPClient, log: cfg.Logger, kick: make(chan struct{}, 1)}
	if r.cl == nil {
		r.cl = realClock{}
	}
	if r.hc == nil {
		r.hc = &http.Client{Timeout: DefaultTimeout}
	}
	if r.log == nil {
		r.log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return r, nil
}

// Start sends a link post at once and then one every interval. Calling
// Start twice is an error.
func (r *Reporter) Start(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cancel != nil {
		return errors.New("statpost: already started")
	}
	ctx, r.cancel = context.WithCancel(ctx)
	r.ctx = ctx
	r.started = r.cl.Now()
	r.wg.Add(1)
	go r.loop(ctx)
	return nil
}

// Stop ends the reports and waits for a request in flight. Safe to call
// repeatedly.
func (r *Reporter) Stop() {
	r.mu.Lock()
	cancel := r.cancel
	if cancel != nil {
		cancel() // under mu, so Keyed cannot add to wg after this
	}
	r.mu.Unlock()
	if cancel == nil {
		return
	}
	r.wg.Wait()
}

func (r *Reporter) loop(ctx context.Context) {
	defer r.wg.Done()
	for {
		if r.running() {
			r.send(ctx, r.linkPairs())
		}
		select {
		case <-ctx.Done():
			return
		case <-r.cl.After(r.cfg.Interval):
		case <-r.kick:
			select {
			case <-ctx.Done():
				return
			case <-time.After(LinkPostDelay):
			}
			select { // changes during the wait are in this post
			case <-r.kick:
			default:
			}
		}
	}
}

func (r *Reporter) running() bool {
	return r.cfg.Running == nil || r.cfg.Running()
}

// LinksChanged tells the reporter that the links changed. Like app_rpt, it
// sends the link post LinkPostDelay later instead of at the next interval,
// and the interval restarts from there. It never blocks.
func (r *Reporter) LinksChanged() {
	select {
	case r.kick <- struct{}{}:
	default:
	}
}

// Keyed records that the local node started or stopped sending to the
// network and, like app_rpt, sends a key post at once in the background.
// It never blocks. Before Start and after Stop it does nothing.
func (r *Reporter) Keyed(on bool) {
	r.mu.Lock()
	if r.ctx == nil || r.ctx.Err() != nil || on == r.keyed {
		r.mu.Unlock()
		return
	}
	now := r.cl.Now()
	if on {
		r.keyups++
	} else {
		r.txTotal += now.Sub(r.changed)
	}
	r.keyed, r.changed = on, now
	ctx := r.ctx
	r.wg.Add(1)
	r.mu.Unlock()
	go func() {
		defer r.wg.Done()
		r.send(ctx, r.keyPairs(now))
	}()
}

func secs(d time.Duration) int64 {
	if d < 0 {
		return 0
	}
	return int64(d / time.Second)
}

func b2i(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// keyPairs is the key post's query tail.
func (r *Reporter) keyPairs(now time.Time) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return "&keyed=" + b2i(r.keyed) + "&keytime=" + strconv.FormatInt(r.keytime(now), 10)
}

// keytime is the seconds since the last key change. Called with mu.
func (r *Reporter) keytime(now time.Time) int64 {
	if r.changed.IsZero() {
		return 0
	}
	return secs(now.Sub(r.changed))
}

// linkPairs is the link post's query tail.
func (r *Reporter) linkPairs() string {
	var links []Link
	if r.cfg.Links != nil {
		links = r.cfg.Links()
	}
	now := r.cl.Now()
	r.mu.Lock()
	defer r.mu.Unlock()
	tx := r.txTotal
	if r.keyed {
		tx += now.Sub(r.changed)
	}
	var b strings.Builder
	b.WriteString("&nodes=")
	b.WriteString(NodesList(links))
	b.WriteString("&apprptvers=" + url.QueryEscape(r.cfg.Version))
	b.WriteString("&apprptuptime=" + strconv.FormatInt(secs(now.Sub(r.started)), 10))
	b.WriteString("&totalkerchunks=0")
	b.WriteString("&totalkeyups=" + strconv.Itoa(r.keyups))
	b.WriteString("&totaltxtime=" + strconv.FormatInt(secs(tx), 10))
	b.WriteString("&timeouts=0&totalexecdcommands=0")
	b.WriteString("&keyed=" + b2i(r.keyed))
	b.WriteString("&keytime=" + strconv.FormatInt(r.keytime(now), 10))
	return b.String()
}

// NodesList formats links as app_rpt does: comma separated, each the mode
// letter and the node. Empty for no links.
func NodesList(links []Link) string {
	parts := make([]string, 0, len(links))
	for _, l := range links {
		if l.Node == "" {
			continue
		}
		m := l.Mode
		if m == 0 {
			m = ModeTransceive
		}
		parts = append(parts, url.QueryEscape(string(m)+l.Node))
	}
	return strings.Join(parts, ",")
}

// send makes one request with the given query tail, unless one is still in
// flight. Failures are logged once per streak.
func (r *Reporter) send(ctx context.Context, pairs string) {
	r.mu.Lock()
	if r.inflight || ctx.Err() != nil {
		r.mu.Unlock()
		return
	}
	r.inflight = true
	r.seq++
	seq := r.seq
	r.mu.Unlock()

	err := r.get(ctx, seq, pairs)

	r.mu.Lock()
	r.inflight = false
	if ctx.Err() != nil {
		r.mu.Unlock()
		return
	}
	first := err != nil && !r.failing
	recovered := err == nil && r.failing
	r.failing = err != nil
	r.mu.Unlock()
	if first {
		r.log.Warn("statpost: report to AllStarLink failed (further failures are not logged until it works again)",
			"node", r.cfg.Node, "url", r.base(), "err", cleanErr(err))
	} else if recovered {
		r.log.Info("statpost: reports to AllStarLink work again", "node", r.cfg.Node)
	}
}

// base is the URL without its query, for the log.
func (r *Reporter) base() string {
	u, err := url.Parse(r.cfg.URL)
	if err != nil {
		return ""
	}
	u.RawQuery, u.User = "", nil
	return u.String()
}

// cleanErr drops the URL from a transport error.
func cleanErr(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err.Error()
	}
	return err.Error()
}

func (r *Reporter) get(ctx context.Context, seq uint64, pairs string) error {
	u := r.cfg.URL
	sep := "?"
	if strings.Contains(u, "?") {
		sep = "&"
	}
	u += sep + "node=" + url.QueryEscape(r.cfg.Node) + "&time=" + strconv.FormatInt(r.cl.Now().Unix(), 10) +
		"&seqno=" + strconv.FormatUint(seq, 10) + pairs
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return errors.New("bad request")
	}
	req.Header.Set("User-Agent", useragent.For(r.cfg.Version))
	resp, err := r.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxDrain))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return errors.New("HTTP " + strconv.Itoa(resp.StatusCode))
	}
	return nil
}
