package dv

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// The Selfcare password of a FreeDMR / SystemX master (KeySelfcarePass) is applied by the Homebrew client in a
// one-shot update at the start of the network (see internal/dv/network/homebrew/selfcare.go): a login with the
// options "PASS=<password>" only, held for a minute, then the normal login. This file is the mode's side: it asks
// the node whether an update is owed (Env.SelfcarePending), tells the client, shows the progress in the status
// (Status.Selfcare, EventSelfcare) and reports the end to the node (Env.SelfcareResult).

// scState is the update of the current run of the network (guarded by Mode.mu).
type scState struct {
	phase string
}

// startConfig is the network config of this start: m.cfg, plus the Selfcare password when the node says an
// update is owed. The password goes through the config's options and never into the OPTIONS string of a normal
// login.
func (m *Mode) startConfig() ctl.NetConfig {
	cfg := m.cfg
	pass := SelfcarePassOf(m.s)
	if !m.d.hasStatics() || pass == "" || m.env.SelfcarePending == nil || !m.env.SelfcarePending() {
		return cfg
	}
	opts := make(map[string]string, len(cfg.Options)+2)
	for k, v := range cfg.Options {
		opts[k] = v
	}
	opts["selfcare_pass"] = pass
	if m.opt.SelfcareHold > 0 {
		opts["selfcare_hold_ms"] = strconv.FormatInt(m.opt.SelfcareHold.Milliseconds(), 10)
	}
	cfg.Options = opts
	return cfg
}

// onSelfcare folds a report of the network's Selfcare password update.
func (m *Mode) onSelfcare(ev network.SelfcareEvent) {
	title := m.Base.Status().Title
	log := m.env.Logger()
	switch ev.Phase {
	case network.SelfcareUpdating:
		if ev.Until.IsZero() {
			log.Info(title + ": selfcare: logging in with PASS only")
		}
		m.mu.Lock()
		m.sc.phase = mode.SelfcareUpdating
		m.mu.Unlock()
		m.SetSelfcare(&mode.SelfcareStatus{Phase: mode.SelfcareUpdating, Until: ev.Until}, mode.Event{})
	case network.SelfcareDone:
		log.Info(title + ": selfcare password updated")
		m.mu.Lock()
		m.sc.phase = mode.SelfcareDone
		m.mu.Unlock()
		m.SetSelfcare(&mode.SelfcareStatus{Phase: mode.SelfcareDone}, mode.Event{Text: title + ": Selfcare password updated"})
		if f := m.env.SelfcareResult; f != nil {
			f(true, "")
		}
	case network.SelfcareFailed:
		msg := "Selfcare password not updated: " + ev.Err
		log.Warn(title + ": selfcare: " + msg)
		m.mu.Lock()
		m.sc.phase = mode.SelfcareFailed
		m.mu.Unlock()
		m.SetSelfcare(&mode.SelfcareStatus{Phase: mode.SelfcareFailed, Error: msg}, mode.Event{Err: title + ": " + msg})
		if f := m.env.SelfcareResult; f != nil {
			f(false, msg)
		}
	}
}

// LoginID is the ID a DMR+ connection logs in with (and signs in to Selfcare with): the DMR ID times 100 plus the
// station ESSID, or the DMR ID when no ESSID is set.
func LoginID(name string, env mode.Env, s mode.Settings) (uint32, error) {
	d, ok := lookupDef(name)
	if !ok || !d.hasStatics() {
		return 0, fmt.Errorf("%q is not a DMR+ connection", name)
	}
	id, err := d.identity(env, s, false)
	if err != nil {
		return 0, err
	}
	dev := id.DMRID
	if id.RepeaterID != 0 {
		dev = id.RepeaterID
	}
	if dev == 0 {
		return 0, errors.New("set the DMR ID first")
	}
	return dev, nil
}
