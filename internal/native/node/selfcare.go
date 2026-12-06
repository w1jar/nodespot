package node

import (
	"sync/atomic"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
)

// The Selfcare password of a DMR+ connection (dv.KeySelfcarePass) is applied by a one-shot PASS-only login of the
// connection's network (see internal/dv/network/homebrew/selfcare.go), once per change of the password.
//
// "Once per change" is tracked by a flag on the connection in the config (mode.Connection.SelfcarePending, no
// copy of the password, which stays in the mode's settings only):
//   - SaveMode sets it when the saved password counts (FreeDMR format) and is a new, non-empty value, and clears
//     it when the password is removed or no longer counts. An unchanged password, and any other save, leave it
//     as it was.
//   - the mode asks Env.SelfcarePending each time its network starts (a mode logs in only while it is selected,
//     so a save while it is not running is done at its next start); it runs the update only when the flag is set.
//   - when the update completes (the PASS-only login was held for its whole time) the mode calls
//     Env.SelfcareResult(true) and the flag is cleared and saved, so a restart of the node or of the mode does
//     not do it again. A failure (the master refused the options, the login failed) leaves the flag set and
//     reports the error: the update is tried again at the next start. A mode stopped, switched or saved again in
//     the middle leaves the flag set too; a save with a new password rebuilds the mode and starts over with it.

// selfcareEnv gives env the two callbacks of connection n (a DMR+ connection). holder is the instance built with
// env, set by build once it exists.
func (e *Engine) selfcareEnv(n string, env *mode.Env, holder *atomic.Pointer[instance]) {
	if !mode.IsDMRPlus(n) {
		return
	}
	env.SelfcarePending = func() bool {
		e.mu.Lock()
		defer e.mu.Unlock()
		cn, ok := e.cfg.Connection(n)
		return ok && cn.SelfcarePending
	}
	env.SelfcareResult = func(ok bool, _ string) {
		if ok {
			// Not here: the mode calls from its own loop, and the save waits for that loop to stop.
			go e.selfcareDone(n, holder.Load())
		}
	}
}

// selfcareDone clears the pending flag of connection n after its update completed, when in is still the
// connection's running instance (a rebuilt mode owes its own update).
func (e *Engine) selfcareDone(n string, in *instance) {
	e.opMu.Lock()
	defer e.opMu.Unlock()
	e.mu.Lock()
	cur := e.modes[n]
	c := e.cfg.Clone()
	e.mu.Unlock()
	if in == nil || cur != in {
		return
	}
	for i := range c.Connections {
		if c.Connections[i].ID == n && c.Connections[i].SelfcarePending {
			c.Connections[i].SelfcarePending = false
			if err := e.commit(c, false); err != nil {
				e.log.Warn(n+": could not save that the Selfcare password was applied", "err", err)
			}
			return
		}
	}
}

// selfcareFlag updates the pending flag of the connection of mode n in c for a save of its settings from old to
// s: set for a new non-empty password that counts, cleared when there is none that counts.
func selfcareFlag(c *Config, n string, old, s mode.Settings) {
	if !mode.IsDMRPlus(n) {
		return
	}
	for i := range c.Connections {
		if c.Connections[i].ID != n {
			continue
		}
		was, now := dv.SelfcarePassOf(old), dv.SelfcarePassOf(s)
		switch {
		case now == "":
			c.Connections[i].SelfcarePending = false
		case now != was:
			c.Connections[i].SelfcarePending = true
		}
	}
}
