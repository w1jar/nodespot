// Package config is the settings of the AMBE server: what they are, what is
// allowed, and the file they are kept in. The file has no secrets, so the
// node reads it too, to find the encoders of its own machine (Channels).
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/w1jar/nodespot/internal/ambeserver/devices"
	"github.com/w1jar/nodespot/internal/ambeserver/server"
)

// Types of encoder.
const (
	Stick    = "stick"
	Software = "software"
)

// Limits.
const (
	MaxEncoders = 16
	maxName     = 40
	maxIdle     = 3600
	minPort     = 1024 // the ones below are not open to the service
)

// DefaultPath is where the service keeps the settings.
const DefaultPath = "/var/lib/nodespot-ambe/settings.json"

// AmbeOnlyFile is there on a machine that is only an AMBE server: the node
// does not run on it, so none of its serial ports is a radio's.
const AmbeOnlyFile = "/etc/nodespot/ambe-only"

// FirstPort is the UDP port an AMBEserver usually has.
const FirstPort = 2460

// Settings is everything the web page can change.
type Settings struct {
	// Share was Encoder.Share for all of them, in builds before 1.9.0. Check
	// passes it on.
	Share bool `json:"share,omitempty"`
	// Idle is how many seconds a client must be quiet before another one gets
	// its encoder.
	Idle     int       `json:"idle"`
	Encoders []Encoder `json:"encoders"`
}

// Encoder is one stick, which can have several channels, or one software
// vocoder.
type Encoder struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Port int    `json:"port"` // UDP; encoders on the same port share the clients
	// Share lets other computers use the encoder. Without it only this
	// machine can.
	Share bool `json:"share,omitempty"`

	// For sticks:
	Device string `json:"device,omitempty"` // a path, or devices.Auto
	Baud   int    `json:"baud,omitempty"`   // 0 finds it out
	// More is the UDP ports of the other channels of a stick with several.
	// The server sets it when it knows the chip (Fit).
	More []int `json:"more,omitempty"`
}

// Default is what a machine without settings has: a software encoder for each
// of the two timeslots, for this machine only.
func Default() Settings {
	return Settings{Idle: 10, Encoders: []Encoder{
		{Name: "Vocoder 1", Type: Software, Port: FirstPort},
		{Name: "Vocoder 2", Type: Software, Port: FirstPort + 1},
	}}
}

// ports is the UDP ports of e.
func (e Encoder) ports() []int { return append([]int{e.Port}, e.More...) }

// Fit gives each channel of a stick after the first a UDP port that no other
// encoder has, near the first one's. Those that have one keep it. channels is
// how many channels the sticks have, by name: a stick that is not in it keeps
// as many as it has. Fit reports whether it changed anything.
func (s *Settings) Fit(channels map[string]int) bool {
	used := map[int]bool{}
	for _, e := range s.Encoders {
		used[e.Port] = true
	}
	var again []int
	want := make([]int, len(s.Encoders))
	for i, e := range s.Encoders {
		want[i] = min(len(e.More), server.Channels-1)
		if n := channels[e.Name]; n > 0 {
			want[i] = n - 1
		}
		if e.Type != Stick {
			want[i] = 0
		}
		good := len(e.More) == want[i]
		for k, p := range e.More {
			good = good && p >= minPort && p <= 65535 && !used[p] && !slices.Contains(e.More[:k], p)
		}
		if !good {
			again = append(again, i)
			continue
		}
		for _, p := range e.More {
			used[p] = true
		}
	}
	for _, i := range again {
		e := &s.Encoders[i]
		e.More = nil
		take := func(p int) {
			if len(e.More) < want[i] && !used[p] {
				e.More, used[p] = append(e.More, p), true
			}
		}
		for p := e.Port + 1; p <= 65535; p++ {
			take(p)
		}
		for p := e.Port - 1; p >= minPort; p-- {
			take(p)
		}
	}
	return len(again) > 0
}

// Channel is a UDP port that has an encoder.
type Channel struct {
	Port  int
	Type  string // of the first encoder on it
	Share bool   // other computers may use it
}

// Channels is the ports of the encoders, each once, in the order of the
// settings. The first two that are not shared are for the timeslots of this
// machine's own node, unless its settings name others.
func (s Settings) Channels() []Channel {
	var out []Channel
	for _, e := range s.Encoders {
		for _, n := range e.ports() {
			if !slices.ContainsFunc(out, func(c Channel) bool { return c.Port == n }) {
				out = append(out, Channel{n, e.Type, e.Share})
			}
		}
	}
	return out
}

// Check tidies s and reports what is wrong with it.
func (s *Settings) Check() error {
	if s.Idle < 1 || s.Idle > maxIdle {
		return fmt.Errorf("the idle time must be 1 to %d seconds", maxIdle)
	}
	if s.Encoders == nil {
		s.Encoders = []Encoder{} // none: this machine uses another one's
	}
	if len(s.Encoders) > MaxEncoders {
		return fmt.Errorf("there can be at most %d vocoders", MaxEncoders)
	}
	names, paths, onPort := map[string]bool{}, map[string]string{}, map[int]Encoder{}
	for i := range s.Encoders {
		e := &s.Encoders[i]
		e.Share = e.Share || s.Share
		e.Name = strings.TrimSpace(e.Name)
		switch {
		case e.Name == "":
			return fmt.Errorf("vocoder %d has no name", i+1)
		case utf8.RuneCountInString(e.Name) > maxName:
			return fmt.Errorf("the name of vocoder %d is longer than %d characters", i+1, maxName)
		case strings.ContainsFunc(e.Name, func(r rune) bool { return !unicode.IsPrint(r) }):
			return fmt.Errorf("the name of vocoder %d has characters that cannot be shown", i+1)
		case names[e.Name]:
			return fmt.Errorf("two vocoders are called %q", e.Name)
		case e.Port < minPort || e.Port > 65535:
			return fmt.Errorf("%s: the UDP port must be %d to 65535", e.Name, minPort)
		}
		names[e.Name] = true
		switch e.Type {
		case Software:
			e.Device, e.Baud, e.More = "", 0, nil
		case Stick:
			if e.Baud != 0 && !slices.Contains(devices.Speeds, e.Baud) {
				return fmt.Errorf("%s: sticks do not work at %d baud", e.Name, e.Baud)
			}
			if e.Device == devices.Auto {
				break
			}
			path, ok := devices.Tidy(e.Device)
			if !ok {
				return fmt.Errorf("%s: %q is not a serial port", e.Name, e.Device)
			}
			e.Device = path
			if other := paths[e.Device]; other != "" {
				return fmt.Errorf("%s and %s use the same serial port", other, e.Name)
			}
			paths[e.Device] = e.Name
		default:
			return fmt.Errorf("%s: unknown type %q", e.Name, e.Type)
		}
		// A port is open to other computers or it is not.
		if other, ok := onPort[e.Port]; ok && other.Share != e.Share {
			return fmt.Errorf("%s and %s have the same UDP port: other computers can use both or neither", other.Name, e.Name)
		}
		onPort[e.Port] = *e
	}
	s.Share = false
	s.Fit(nil)
	return nil
}

// Load reads the settings from path. Without the file they are the default.
func Load(path string) (Settings, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Default(), nil
	} else if err != nil {
		return Settings{}, err
	}
	var s Settings
	if err := json.Unmarshal(b, &s); err != nil {
		return Settings{}, fmt.Errorf("%s: %w", path, err)
	}
	for i := range s.Encoders { // the names of the first 1.9 builds
		if n, ok := strings.CutPrefix(s.Encoders[i].Name, "Encoder "); ok {
			name := "Vocoder " + n
			if !slices.ContainsFunc(s.Encoders, func(e Encoder) bool { return e.Name == name }) {
				s.Encoders[i].Name = name
			}
		}
	}
	if err := s.Check(); err != nil {
		return Settings{}, fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}

// Save writes the settings to path. A power cut leaves the old file or the
// new one.
func (s Settings) Save(path string) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".settings-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(append(b, '\n'))
	err = errors.Join(err, f.Chmod(0o644), f.Sync(), f.Close())
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
