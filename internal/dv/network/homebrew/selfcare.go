package homebrew

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"context"

	"github.com/w1jar/nodespot/internal/dv/network"
)

// A FreeDMR / SystemX master that has a Selfcare (FreeSTAR) takes the Selfcare password from the login OPTIONS,
// and only when they are exactly "PASS=<password>" (FreeSTAR: "clear other DMR options and enter PASS=your_password").
// So the password is never part of a normal login. Run applies it once, before the normal logins, when the
// network config has "selfcare_pass":
//
//  1. log in with the options "PASS=<password>" and nothing else (RPTO),
//  2. hold that login for SelfcareHold (the master applies the options on a 26 second timer; 60 seconds cover two
//     rounds), with no link and no calls,
//  3. log out (RPTCL) and go on with the normal login and its options, with no PASS.
//
// A master that refuses the PASS-only options (MSTNAK) or a login that fails ends the update at once with the
// error reported; the normal login follows in every case. A network stopped in the middle (ctx ends) reports
// nothing: the caller starts the update again at its next start.
// The plain log-out before step 1 is the end of the previous run (Stop sends RPTCL); a fresh start has no login
// to end, and a master answers RPTCL of an unknown peer with MSTNAK, which would read as a refusal of the ID.

// SelfcareHold is how long the PASS-only login is held.
const SelfcareHold = 60 * time.Second

var errSelfcareDone = errors.New("selfcare held")

// selfcare runs the Selfcare password update (see above).
func (n *Net) selfcare(ctx context.Context) {
	n.reportSelfcare(network.SelfcareEvent{Phase: network.SelfcareUpdating})
	n.logf("selfcare: logging in with PASS only")
	_, err := n.session(ctx, true)
	if ctx.Err() != nil {
		return
	}
	if errors.Is(err, errSelfcareDone) {
		n.reportSelfcare(network.SelfcareEvent{Phase: network.SelfcareDone})
		return
	}
	msg := "the login ended before the update was done"
	switch {
	case errors.Is(err, errClosed):
		msg = "closed by master"
	case err != nil:
		msg = err.Error()
	}
	n.reportSelfcare(network.SelfcareEvent{Phase: network.SelfcareFailed, Err: msg})
}

// reportSelfcare passes ev to the sink when it wants it.
func (n *Net) reportSelfcare(ev network.SelfcareEvent) {
	n.mu.Lock()
	s := n.sink
	n.mu.Unlock()
	if ss, ok := s.(network.SelfcareSink); ok {
		ss.Selfcare(ev)
	}
}

// SetLogger sets the logger of the login options line (the node's logger).
func (n *Net) SetLogger(l *slog.Logger) { n.log.Store(l) }

// SetLabel sets the prefix of that line, such as the connection's mode ID.
func (n *Net) SetLabel(s string) { n.label.Store(&s) }

func (n *Net) logf(format string, a ...any) {
	l := n.log.Load()
	if l == nil {
		return
	}
	label := n.mode
	if p := n.label.Load(); p != nil && *p != "" {
		label = *p
	}
	l.Info(label + ": " + fmt.Sprintf(format, a...))
}

// RedactOptions is the login OPTIONS string with the value of PASS hidden, for logs: "TS2=91;PASS=<redacted>".
func RedactOptions(s string) string {
	parts := strings.Split(s, ";")
	for i, f := range parts {
		if k, _, ok := strings.Cut(f, "="); ok && strings.EqualFold(strings.TrimSpace(k), "pass") {
			parts[i] = strings.TrimSpace(k) + "=<redacted>"
		}
	}
	return strings.Join(parts, ";")
}
