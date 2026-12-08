package node

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"

	"github.com/w1jar/nodespot/internal/native/mode"
)

// minLogSecret is the shortest saved secret that is scrubbed from log lines: shorter values would shred
// ordinary words.
const minLogSecret = 4

const logRedacted = "<redacted>"

// noteSecrets remembers the secret values of c's modes (passwords, keys: every Secret field) for the log scrub,
// by exact value, whatever they look like. Call it whenever e.cfg changes.
func (e *Engine) noteSecrets(c *Config) {
	var list []string
	for name, s := range c.Modes {
		if sp, ok := mode.Lookup(name); ok {
			for _, v := range sp.Secrets(s) {
				if len(v) >= minLogSecret {
					list = append(list, v)
				}
			}
		}
	}
	e.secrets.Store(&list)
}

// scrub removes every saved secret value from s.
func (e *Engine) scrub(s string) string {
	p := e.secrets.Load()
	if p == nil {
		return s
	}
	return scrubWith(s, *p)
}

func scrubWith(s string, secrets []string) string {
	for _, v := range secrets {
		if strings.Contains(s, v) {
			s = strings.ReplaceAll(s, v, logRedacted)
		}
	}
	return s
}

// secretLog is a slog handler that removes the saved secrets (see noteSecrets) from the message and from
// every text attribute of a record, so a key that ends up in an error or a login line never reaches the
// journal. It hides nothing else.
type secretLog struct {
	next    slog.Handler
	secrets *atomic.Pointer[[]string]
}

func (h secretLog) list() []string {
	if p := h.secrets.Load(); p != nil {
		return *p
	}
	return nil
}

func (h secretLog) Enabled(ctx context.Context, l slog.Level) bool { return h.next.Enabled(ctx, l) }

func (h secretLog) Handle(ctx context.Context, r slog.Record) error {
	sec := h.list()
	if len(sec) == 0 {
		return h.next.Handle(ctx, r)
	}
	nr := slog.NewRecord(r.Time, r.Level, scrubWith(r.Message, sec), r.PC)
	r.Attrs(func(a slog.Attr) bool {
		nr.AddAttrs(scrubAttr(a, sec))
		return true
	})
	return h.next.Handle(ctx, nr)
}

func (h secretLog) WithAttrs(as []slog.Attr) slog.Handler {
	sec := h.list()
	out := make([]slog.Attr, len(as))
	for i, a := range as {
		out[i] = scrubAttr(a, sec)
	}
	return secretLog{next: h.next.WithAttrs(out), secrets: h.secrets}
}

func (h secretLog) WithGroup(name string) slog.Handler {
	return secretLog{next: h.next.WithGroup(name), secrets: h.secrets}
}

func scrubAttr(a slog.Attr, sec []string) slog.Attr {
	v := a.Value.Resolve()
	switch v.Kind() {
	case slog.KindString:
		return slog.String(a.Key, scrubWith(v.String(), sec))
	case slog.KindGroup:
		g := v.Group()
		out := make([]any, len(g))
		for i, ga := range g {
			out[i] = scrubAttr(ga, sec)
		}
		return slog.Group(a.Key, out...)
	case slog.KindAny:
		switch x := v.Any().(type) {
		case error, fmt.Stringer:
			s := fmt.Sprint(x)
			if t := scrubWith(s, sec); t != s {
				return slog.String(a.Key, t)
			}
		}
	}
	return a
}
