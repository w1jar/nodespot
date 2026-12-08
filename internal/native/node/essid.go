package node

import (
	"errors"
	"log/slog"
	"slices"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
)

// essidModes are the DMR networks that had an ESSID of their own before it
// became a station setting, in the order migrateESSID looks at them.
var essidModes = []string{mode.BM, mode.TGIF, mode.Beacon, mode.DMR}

// migrateESSID moves the per-mode ESSIDs of older configs (and a saved
// Hotspot ID, DMR ID * 100 + NN) into the station ESSID. BrandMeister's
// ESSID wins, else the first of TGIF and DMR+ that has one. A station ESSID
// that is set already is kept. The per-mode keys are removed, so a second
// call changes nothing. It also folds in the Duplex ESSID that dev builds
// saved: it becomes the station ESSID when that is empty, else it is
// dropped. Called by Normalize, so a load, a restore and a backup all migrate.
func (c *Config) migrateESSID() {
	if d := c.Station.ESSIDDuplexLegacy; d != "" {
		c.Station.ESSIDDuplexLegacy = ""
		if c.Station.ESSID == "" {
			c.Station.ESSID = d
			slog.Info("ESSID: the saved Duplex ESSID is now the station ESSID", "essid", d)
		} else if d != c.Station.ESSID {
			slog.Warn("ESSID: dropping the saved Duplex ESSID; every mode uses the one station ESSID (Settings > Station)", "essid", c.Station.ESSID, "dropped", d)
		}
	}
	type found struct{ mode, essid string }
	var all []found
	changed := false
	for _, name := range essidModes {
		s, ok := c.Modes[name]
		if !ok {
			continue
		}
		out, essid, bad, ch := dv.TakeLegacyESSID(s, c.Station.DMRID)
		if !ch {
			continue
		}
		changed = true
		c.Modes[name] = out
		if bad != nil {
			slog.Warn("ESSID: dropping the saved ESSID of a mode", "mode", name, "err", bad)
		}
		all = append(all, found{name, essid})
	}
	if !changed {
		return
	}
	chosen, from := "", ""
	for _, f := range all { // essidModes order: BrandMeister first
		if f.essid != "" {
			chosen, from = f.essid, f.mode
			break
		}
	}
	var distinct []string
	for _, f := range all {
		if !slices.Contains(distinct, f.essid) {
			distinct = append(distinct, f.essid)
		}
	}
	if len(distinct) > 1 {
		slog.Warn("ESSID: the DMR modes had different ESSIDs; every mode now uses one station ESSID (Settings > Station)", "chosen", chosen, "from", from)
	}
	if chosen == "" || c.Station.ESSID != "" {
		return
	}
	c.Station.ESSID = chosen
	slog.Info("ESSID: the saved ESSID is now the station ESSID", "essid", chosen)
}

// essidFor is the station ESSID the DMR networks log in with under c, for
// every Timeslots choice.
func (e *Engine) essidFor(c *Config) string {
	return c.Station.ESSID
}

// ErrSameNetwork is returned when a mode would log in to a DMR network
// that the mode on the other timeslot (Split) already logs in to: both would
// use the station's one hotspot ID there.
var ErrSameNetwork = errors.New("the other timeslot logs in to the same network")

// sameNetworkLocked refuses in on slot when the mode on the other slot of
// Split logs in to the same DMR network (dv.SameLoginNetwork). Called with mu
// in Split, with a slot of 1 or 2.
func (e *Engine) sameNetworkLocked(slot int, in *instance) error {
	other := *e.hostRef(3 - slot)
	if other == nil || other == in {
		return nil
	}
	if network, same := dv.SameLoginNetwork(in.env, in.name, in.settings, other.name, other.settings); same {
		return sameNetworkError{dv.SameLoginNetworkMessage(other.name, 3-slot, in.name, network, e.cfg.ModeTitle)}
	}
	return nil
}

// sameNetworkError is ErrSameNetwork with the operator's message as its text.
type sameNetworkError struct{ msg string }

func (e sameNetworkError) Error() string        { return e.msg }
func (e sameNetworkError) Is(target error) bool { return target == ErrSameNetwork }
