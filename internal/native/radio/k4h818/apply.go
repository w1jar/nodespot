package k4h818

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// Result is what one session found.
type Result struct {
	// Firmware is the version AT+98 returned.
	Firmware string `json:"firmware"`
	// ReadBack is the configuration AT+93 returned at the end of the
	// session (after programming, when the session programmed), and
	// Settings the same decoded.
	ReadBack Registers `json:"readBack"`
	Settings Settings  `json:"settings"`
	// Programmed is true when the session wrote settings.
	Programmed bool `json:"programmed"`
	// Mismatch lists the fields the read-back disagrees with what was sent.
	// It is a warning: the session still counts as programmed (see
	// docs/K4H818.md, questions).
	Mismatch []string  `json:"mismatch,omitempty"`
	At       time.Time `json:"at"`
}

// Run does the work of one session: it reads the configuration and the
// firmware version (AT+93 then AT+98, the order of P L937-L943), programs s
// when s is not nil (P L534-L700) and reads the configuration back to check
// it (nodespot's addition). The caller connects and closes the session.
func Run(sess *Session, s *Settings, now func() time.Time) (Result, error) {
	var res Result
	var want Registers
	if s != nil {
		var err error
		if want, err = s.Registers(); err != nil {
			return res, err
		}
	}
	regs, err := sess.ReadRegisters()
	if err != nil {
		return res, err
	}
	if res.Firmware, err = sess.Firmware(); err != nil {
		return res, err
	}
	if s != nil {
		if err := sess.Program(want, s.RFDrive != nil); err != nil {
			return res, err
		}
		res.Programmed = true
		if regs, err = sess.ReadRegisters(); err != nil {
			return res, fmt.Errorf("reading the settings back: %w", err)
		}
		res.Mismatch = Differences(want, regs, s.RFDrive != nil)
	}
	res.ReadBack, res.Settings = regs, Decode(regs)
	if now == nil {
		now = time.Now
	}
	res.At = now().UTC()
	return res, nil
}

// Apply opens a session with cfg, runs it (see [Run]) and always ends it
// with a reset. With statePath set, it records the result there: the
// session's result, and the settings when they were programmed. A
// programming session that fails clears the record of what was programmed,
// since the module may be half written, so the node programs it again at
// the next start.
func Apply(cfg Config, s *Settings, statePath string, now func() time.Time) (res Result, err error) {
	if s != nil {
		if err := s.Validate(); err != nil {
			return res, err
		}
	}
	sess, err := Connect(cfg)
	if err != nil {
		if s != nil {
			forgetProgrammed(statePath)
		}
		return res, err
	}
	res, err = Run(sess, s, now)
	if cerr := sess.Close(); cerr != nil && err == nil {
		err = fmt.Errorf("resetting the K4H818 after the session: %w", cerr)
	}
	if statePath == "" {
		return res, err
	}
	if err != nil {
		if s != nil {
			forgetProgrammed(statePath)
		}
		return res, err
	}
	st, lerr := LoadState(statePath)
	if lerr != nil {
		st = State{}
	}
	r := res
	st.Last = &r
	if s != nil {
		st.Programmed = &Programmed{At: res.At, Settings: *s}
	}
	if serr := SaveState(statePath, st); serr != nil {
		return res, serr
	}
	return res, nil
}

func forgetProgrammed(path string) {
	if path == "" {
		return
	}
	st, err := LoadState(path)
	if err != nil || st.Programmed == nil {
		return
	}
	st.Programmed = nil
	_ = SaveState(path, st)
}

// DefaultStatePath is where the node keeps what it last did with the module.
const DefaultStatePath = "/etc/nodespot/k4h818.json"

const stateVersion = 1

// State is the saved record of the module.
type State struct {
	Version int `json:"version"`
	// Programmed is what nodespot last programmed, and when; nil when
	// unknown (never programmed, or the last programming failed).
	Programmed *Programmed `json:"programmed,omitempty"`
	// Last is the most recent successful session, programming or read.
	Last *Result `json:"last,omitempty"`
}

// Programmed is a set of settings written to the module.
type Programmed struct {
	At       time.Time `json:"at"`
	Settings Settings  `json:"settings"`
}

// ErrNoState is returned by LoadState when the file does not exist.
var ErrNoState = errors.New("k4h818: no saved state")

// LoadState reads the state file.
func LoadState(path string) (State, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return State{}, ErrNoState
	}
	if err != nil {
		return State{}, fmt.Errorf("k4h818: read state: %w", err)
	}
	var st State
	if err := json.Unmarshal(b, &st); err != nil {
		return State{}, fmt.Errorf("k4h818: parse state %s: %w", path, err)
	}
	if st.Version != stateVersion {
		return State{}, fmt.Errorf("k4h818: state %s has version %d, want %d", path, st.Version, stateVersion)
	}
	return st, nil
}

// SaveState writes the state atomically (temporary file, then rename).
func SaveState(path string, st State) error {
	st.Version = stateVersion
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("k4h818: encode state: %w", err)
	}
	b = append(b, '\n')
	tmp, err := os.CreateTemp(filepath.Dir(path), ".k4h818-*.tmp")
	if err != nil {
		return fmt.Errorf("k4h818: save state: %w", err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return fmt.Errorf("k4h818: save state: %w", err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return fmt.Errorf("k4h818: save state: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("k4h818: save state: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("k4h818: save state: %w", err)
	}
	return nil
}
