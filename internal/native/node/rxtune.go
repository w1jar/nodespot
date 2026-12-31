package node

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/w1jar/nodespot/internal/native/radio"
)

// The receive tuner finds the MMDVM hat's receive offset, for the mode it runs,
// from the web app. The modem belongs to the driver the node opened at start, so
// tuning restarts the node into a tuning mode: StartRXTune leaves a marker
// in the state directory and restarts; the next start finds the marker,
// opens the hat receive-only (RF power 0, never transmits) for the tuner
// instead of the normal driver, and passes the tuner in Options.RXTuner.
// Saving the offset, discarding it or the time limit restarts the node
// again, back to normal.

// RXTuneMarker is the marker file's name in the state directory.
const RXTuneMarker = "rxtune"

// RXTuneMarkerAge is how old a marker may be and still start the tuner: a
// marker left behind by a crash is ignored.
const RXTuneMarkerAge = 2 * time.Minute

// RXTuneLimit is how long the tuning mode lasts before it is discarded.
const RXTuneLimit = 15 * time.Minute

// RXTuner is the running tuner, set in Options.RXTuner in the tuning mode.
type RXTuner interface {
	// Status is the tuner's state; the engine fills in what the config
	// says (the saved offset, the frequency, color code and NAC).
	Status() RXTune
	// Again starts the search over.
	Again()
	// Close stops the search and closes the modem.
	Close()
}

// RXTune is the receive tuner as the app shows it.
type RXTune struct {
	// Active is true in the tuning mode.
	Active bool `json:"active"`
	// Unavailable says why tuning cannot start; "" when it can.
	Unavailable string `json:"unavailable,omitempty"`
	// State is "opening", "listening" (key up the handheld), "measuring",
	// "waiting" (key up again), "done" or "failed".
	State string `json:"state,omitempty"`
	// Mode is the hat mode being tuned (HatDMR and so on), or the one the
	// tuner would tune. The offset is saved for this mode only.
	Mode string `json:"mode,omitempty"`
	// SpanHz is the range: the tuner measures offsets from -SpanHz to
	// SpanHz.
	SpanHz int `json:"spanHz,omitempty"`
	// OffsetHz is the offset the hat is tuned to now; SavedHz the mode's in
	// the config.
	OffsetHz int `json:"offsetHz"`
	SavedHz  int `json:"savedHz"`
	// RXFreqHz is the frequency the handheld transmits on (the hat's
	// receive frequency, without the offset), ColorCode its color code in
	// DMR, P25NAC its network access code in P25.
	RXFreqHz  uint32 `json:"rxFreqHz,omitempty"`
	ColorCode int    `json:"colorCode"`
	P25NAC    int    `json:"p25Nac"`
	// Measured of Planned offsets are scored.
	Measured int           `json:"measured"`
	Planned  int           `json:"planned"`
	Points   []RXTunePoint `json:"points,omitempty"`
	// LiveBER is the bit error rate of the last second, while heard.
	LiveBER *float64 `json:"liveBer,omitempty"`
	// UndecodedHz is set while the tuner checks, back on an offset that
	// heard, whether the handheld is still keyed, after nothing was
	// decoded at this offset (too far off, as a rule).
	UndecodedHz *int `json:"undecodedHz,omitempty"`
	// Keyed is true while the handheld is heard.
	Keyed bool `json:"keyed"`
	// Result is the suggestion once State is "done".
	Result *RXTuneResult `json:"result,omitempty"`
	Error  string        `json:"error,omitempty"`
	// Until is when the tuning mode ends by itself.
	Until time.Time `json:"until,omitzero"`
}

// RXTunePoint is one scored offset.
type RXTunePoint struct {
	OffsetHz int     `json:"offsetHz"`
	BER      float64 `json:"ber"`
	Bursts   int     `json:"bursts"`
	// Deaf is true when the hat heard nothing there while the handheld was
	// keyed.
	Deaf bool `json:"deaf,omitempty"`
}

// RXTuneResult is the suggestion: OffsetHz, the middle of the good range
// LoHz..HiHz; BestHz had the fewest errors, BestBER. Edge is true when the
// good range reaches the end of the search (the result may be off: tune
// again from it), Flat when every offset was as good.
type RXTuneResult struct {
	OffsetHz int     `json:"offsetHz"`
	LoHz     int     `json:"loHz"`
	HiHz     int     `json:"hiHz"`
	BestHz   int     `json:"bestHz"`
	BestBER  float64 `json:"bestBer"`
	Edge     bool    `json:"edge,omitempty"`
	Flat     bool    `json:"flat,omitempty"`
}

// RXTuneNoDStar says why D-Star has no tuner: the search scores offsets by the
// bit errors of voice frames, which are not counted for D-Star.
const RXTuneNoDStar = "The receive tuner does not work in D-Star. Set the receive offset by hand."

// ErrRXTuneOff is the answer to save, discard or again outside the tuning mode.
var ErrRXTuneOff = errors.New("the receive tuner is not running")

// TakeRXTuneMarker reports whether the node should start in the tuning mode:
// a marker no older than RXTuneMarkerAge is in dir. The marker is removed
// either way, so a crash in the tuning mode comes back normal.
func TakeRXTuneMarker(dir string, now time.Time) bool {
	if dir == "" {
		return false
	}
	p := filepath.Join(dir, RXTuneMarker)
	b, err := os.ReadFile(p)
	if err != nil {
		return false
	}
	_ = os.Remove(p)
	t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(string(b)))
	if err != nil {
		return false
	}
	age := now.Sub(t)
	return age >= -time.Minute && age <= RXTuneMarkerAge
}

// rxTuneUnavailable says why the tuner cannot start with st, or "".
func (e *Engine) rxTuneUnavailable(st Station) string {
	switch {
	case radio.Preset(st.Radio.Preset) != radio.PresetMMDVM:
		return "The receive tuner is for an MMDVM hat: pick the MMDVM preset first."
	case st.Radio.MMDVM == nil || st.Radio.MMDVM.RXFreqHz == 0:
		return "Set the receive frequency first."
	case st.Radio.MMDVM.Resolved().HatMode == HatDStar:
		return RXTuneNoDStar
	case e.o.StateDir == "" || e.o.RadioChanged == nil:
		return "This node cannot restart itself for tuning (it does not run as the system service)."
	}
	return ""
}

// RXTune reports the receive tuner.
func (e *Engine) RXTune() RXTune {
	e.mu.Lock()
	st := e.cfg.Station
	until := e.rxTuneUntil
	e.mu.Unlock()
	var t RXTune
	if e.o.RXTuner != nil {
		t = e.o.RXTuner.Status()
		t.Active, t.Until = true, until
	} else {
		t.Unavailable = e.rxTuneUnavailable(st)
	}
	if m := st.Radio.MMDVM; m != nil {
		r := m.ResolvedFor(st)
		if t.Mode == "" {
			t.Mode = r.HatMode
		}
		r.HatMode = t.Mode // the one being tuned, whatever the config says now
		t.SavedHz, t.RXFreqHz, t.ColorCode, t.P25NAC = r.RXOffset(), r.RXFreqHz, r.ColorCode, r.P25NAC
	}
	return t
}

// StartRXTune restarts the node into the tuning mode. The reply goes out
// before the restart.
func (e *Engine) StartRXTune() error {
	e.mu.Lock()
	st := e.cfg.Station
	e.mu.Unlock()
	if e.o.RXTuner != nil {
		return errors.New("the receive tuner is already running")
	}
	if why := e.rxTuneUnavailable(st); why != "" {
		return errors.New(why)
	}
	p := filepath.Join(e.o.StateDir, RXTuneMarker)
	if err := os.WriteFile(p, []byte(e.now().UTC().Format(time.RFC3339Nano)+"\n"), 0o600); err != nil {
		return fmt.Errorf("cannot start the tuner: %w", err)
	}
	e.logf(e.now(), "receive tuner: restarting into the tuning mode")
	go e.o.RadioChanged()
	return nil
}

// SaveRXTune saves off as the receive offset of the mode that was tuned and
// restarts the node back to normal.
func (e *Engine) SaveRXTune(off int) error {
	if e.o.RXTuner == nil {
		return ErrRXTuneOff
	}
	if off < -MaxMMDVMOffsetHz || off > MaxMMDVMOffsetHz {
		return fmt.Errorf("the offset must be within +-%d Hz", MaxMMDVMOffsetHz)
	}
	e.opMu.Lock()
	e.mu.Lock()
	c := e.cfg.Clone()
	e.mu.Unlock()
	if c.Station.Radio.MMDVM == nil {
		e.opMu.Unlock()
		return errors.New("no MMDVM settings to save the offset in")
	}
	m := c.Station.Radio.MMDVM
	hat := e.o.RXTuner.Status().Mode
	if hat == "" {
		hat = m.Resolved().HatMode
	}
	_, err := m.SetRXOffset(hat, off)
	if err == nil {
		c.Normalize()
		err = c.Validate()
	}
	if err == nil {
		err = e.commit(c, true)
	}
	e.opMu.Unlock()
	if err != nil {
		return err
	}
	e.logf(e.now(), "receive tuner: saved %s receive offset %d Hz", strings.ToUpper(hat), off)
	e.endRXTune()
	return nil
}

// EndRXTune leaves the tuning mode without saving.
func (e *Engine) EndRXTune() error {
	if e.o.RXTuner == nil {
		return ErrRXTuneOff
	}
	e.logf(e.now(), "receive tuner: closed without saving")
	e.endRXTune()
	return nil
}

// AgainRXTune starts the search over.
func (e *Engine) AgainRXTune() error {
	if e.o.RXTuner == nil {
		return ErrRXTuneOff
	}
	e.o.RXTuner.Again()
	return nil
}

func (e *Engine) endRXTune() {
	e.rxTuneOnce.Do(func() {
		e.o.RXTuner.Close()
		if e.o.RadioChanged != nil {
			go e.o.RadioChanged()
		}
	})
}

// startRXTuneLimit ends the tuning mode after RXTuneLimit.
func (e *Engine) startRXTuneLimit() {
	if e.o.RXTuner == nil {
		return
	}
	e.mu.Lock()
	e.rxTuneUntil = e.now().Add(RXTuneLimit)
	e.mu.Unlock()
	e.rxTuneTimer = time.AfterFunc(RXTuneLimit, func() {
		e.logf(e.now(), "receive tuner: "+strconv.Itoa(int(RXTuneLimit/time.Minute))+" minutes are up; closing without saving")
		e.endRXTune()
	})
}
