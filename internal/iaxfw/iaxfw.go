// Package iaxfw keeps the firewalld rule for incoming AllStar links in step
// with the node: the packaged nodespot-iax service (UDP 4569) is enabled
// while the native node listens for incoming links on 4569, and disabled
// otherwise. It runs in the web process, which may talk to the helper; the
// node process may not. Without firewalld the helper does nothing.
package iaxfw

import (
	"context"
	"io"
	"log"
	"time"

	"github.com/w1jar/nodespot/internal/native/iax2"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/node"
)

// DefaultInterval is how often the node's status is checked.
const DefaultInterval = 5 * time.Second

// retryAfter is how many checks a failed change waits before it is tried
// again.
const retryAfter = 12

// Sync applies the wanted rule whenever it changes.
type Sync struct {
	// Status reads the node's status (node.Client.Status).
	Status func(ctx context.Context) (node.Status, error)
	// Open and Close enable and disable the rule (the helper's
	// iax-firewall-open and iax-firewall-close).
	Open, Close func(ctx context.Context) error
	Interval    time.Duration
	Logger      *log.Logger
}

// Want reports whether st calls for the rule: AllStar is active and
// listening for incoming links on the packaged service's port. Another
// port is the user's to open.
func Want(st node.Status) bool {
	if st.Active != mode.AllStar || st.Mode == nil || st.Mode.Inbound == nil {
		return false
	}
	in := st.Mode.Inbound
	return in.Listening && in.Port == iax2.DefaultPort
}

// Run checks the node until ctx ends. The first known state is applied
// at once (clearing a rule left from before a restart), then only changes.
func (s *Sync) Run(ctx context.Context) {
	iv := s.Interval
	if iv <= 0 {
		iv = DefaultInterval
	}
	lg := s.Logger
	if lg == nil {
		lg = log.New(io.Discard, "", 0)
	}
	t := time.NewTicker(iv)
	defer t.Stop()
	var applied *bool
	wait := 0
	for {
		if wait > 0 {
			wait--
		} else if st, err := s.Status(ctx); err == nil {
			want := Want(st)
			if applied == nil || *applied != want {
				f, what := s.Close, "close"
				if want {
					f, what = s.Open, "open"
				}
				if err := f(ctx); err != nil {
					if ctx.Err() != nil {
						return
					}
					lg.Printf("iaxfw: cannot %s UDP 4569 for incoming AllStar links: %v", what, err)
					wait = retryAfter
				} else {
					lg.Printf("iaxfw: firewall rule for incoming AllStar links: open=%v", want)
					applied = &want
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
