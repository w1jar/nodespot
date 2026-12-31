package node

import (
	"fmt"

	"github.com/w1jar/nodespot/internal/dv/dstar"
	"github.com/w1jar/nodespot/internal/dv/ysf/wiresx"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// dstarCommand is the RF endpoint's hook (see rf.Endpoint.SetDStarCommand):
// a D-Star radio on the hat asks to link to a reflector or to unlink. Only
// the station's own callsign, or that of a DMR ID the dial plan allows to
// switch, may do this. The work is done on another goroutine.
func (e *Engine) dstarCommand(from string, c dstar.Command) {
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		if !e.wxMaySwitch(from) {
			e.log.Info("rf: D-Star "+c.String()+" refused: this callsign may not link", "from", from)
			return
		}
		if c.Unlink {
			e.dstarUnlink(from)
		} else {
			e.dstarLink(from, c.Target)
		}
	}()
}

// dstarLink makes D-Star the active mode, linked to t, as Connect in the web
// app does. A link that is up already is left as it is.
func (e *Engine) dstarLink(from string, t dstar.Target) {
	e.opMu.Lock()
	defer e.opMu.Unlock()
	id := t.String()
	if in := e.activeInstance(); in != nil && in.name == mode.DStar && wxLinkState(in.m.Status(), id) == wiresx.Linked {
		e.log.Info("rf: D-Star is linked to "+id+" already", "from", from)
		return
	}
	mt := mode.Target{ID: id}
	if e.o.Reflectors != nil {
		if r, ok := e.o.Reflectors(mode.DStar, id); ok {
			mt = r
			mt.ID = id
		}
	}
	if err := e.selectLocked(e.ctx, mode.DStar, &mt, true); err != nil {
		e.log.Warn(fmt.Sprintf("rf: D-Star link to %s from the radio failed: %v", id, err), "from", from)
		return
	}
	e.log.Info("rf: D-Star tuned to "+id+" from the radio", "from", from)
}

// dstarUnlink drops the D-Star link.
func (e *Engine) dstarUnlink(from string) {
	in := e.activeInstance()
	if in == nil || in.name != mode.DStar || in.m.Status().Target == nil {
		e.log.Info("rf: D-Star unlink from the radio: nothing is linked", "from", from)
		return
	}
	if err := e.Disconnect(e.ctx); err != nil {
		e.log.Warn(fmt.Sprintf("rf: D-Star unlink from the radio failed: %v", err), "from", from)
		return
	}
	e.log.Info("rf: D-Star unlinked from the radio", "from", from)
}
