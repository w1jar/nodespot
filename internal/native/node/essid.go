package node

import (
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
)

// essidModes are the DMR networks that had an ESSID of their own before it
// became a station setting, in the order migrateESSID looks at them.
var essidModes = []string{mode.BM, mode.TGIF, mode.DMR}

// migrateESSID moves the per-mode ESSIDs of older configs (and a saved
// Hotspot ID, DMR ID * 100 + NN) into the station ESSID. BrandMeister's
// ESSID wins, else the first of TGIF and DMR+ that has one. While the hat's
// Timeslots is Duplex the value becomes the Duplex ESSID and the station ESSID
// stays empty. A station ESSID that is set already is kept. The per-mode
// keys are removed, so a second call changes nothing. Called by Normalize,
// so a load, a restore and a backup all migrate.
func (c *Config) migrateESSID() {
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
		slog.Warn("ESSID: the DMR modes had different ESSIDs; every mode now uses one station ESSID (Settings > Radio)", "chosen", chosen, "from", from)
	}
	if chosen == "" || c.Station.ESSID != "" || c.Station.ESSIDDuplex != "" {
		return
	}
	if c.Station.Radio.duplexSet() {
		c.Station.ESSIDDuplex = chosen
		slog.Info("ESSID: the saved ESSID is now the station's ESSID (Duplex), as the hat's Timeslots is Duplex", "essid", chosen)
		return
	}
	c.Station.ESSID = chosen
	slog.Info("ESSID: the saved ESSID is now the station ESSID", "essid", chosen)
}

// duplexFor reports whether the hat's Timeslots is Duplex on this node: the
// MMDVM settings say Duplex on a DMR hat and the RF endpoint has both slots.
// It takes no lock.
func (e *Engine) duplexFor(c *Config) bool {
	return c != nil && c.Station.Radio.duplexSet() && e.o.RF != nil && len(e.o.RF.Slots()) == 2 && e.dmrHat()
}

// essidFor is the station ESSID the DMR networks log in with under c: the
// Duplex one while Timeslots is Duplex, else the plain one (Simplex, Split,
// a simplex-only hat, another hat mode or no hat).
func (e *Engine) essidFor(c *Config) string {
	if e.duplexFor(c) {
		return c.Station.ESSIDDuplex
	}
	return c.Station.ESSID
}

// errDuplexESSID is the refusal to save Duplex with the same ESSID as
// Simplex and Split.
var errDuplexESSID = errors.New("Use different ESSIDs for Duplex and Simplex/Split: the network sees them as different hotspots, and mixing them on one ID gives unpredictable results")

// checkESSIDs refuses a save that leaves the hat on Duplex with the same
// ESSID (empty counts as a value) for Duplex and for Simplex/Split, when the
// save moves a hat to Duplex or changes either ESSID. It lets through a
// station already saved that way when it saves its other settings, and a
// radio that was no MMDVM hat before: nothing was ever logged in with the
// other ID.
func checkESSIDs(old, st Station) error {
	if !st.Radio.duplexSet() || st.ESSID != st.ESSIDDuplex {
		return nil
	}
	if !old.Radio.isMMDVM() || old.Radio.duplexSet() && old.ESSID == st.ESSID && old.ESSIDDuplex == st.ESSIDDuplex {
		return nil
	}
	return fmt.Errorf("%w (both are %s)", errDuplexESSID, essidText(st.ESSID))
}

func essidText(v string) string {
	if v == "" {
		return "empty, the plain DMR ID"
	}
	return v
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
		return sameNetworkError{dv.SameLoginNetworkMessage(other.name, 3-slot, in.name, network)}
	}
	return nil
}

// sameNetworkError is ErrSameNetwork with the operator's message as its text.
type sameNetworkError struct{ msg string }

func (e sameNetworkError) Error() string        { return e.msg }
func (e sameNetworkError) Is(target error) bool { return target == ErrSameNetwork }
