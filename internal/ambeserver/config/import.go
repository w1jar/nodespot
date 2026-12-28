package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"reflect"
	"slices"

	"github.com/w1jar/nodespot/internal/ambeserver/devices"
)

// Import makes the settings at path, if there are none, out of the node's
// (its node.json), where versions before 1.9 kept the vocoder. It reports
// whether it did. The node's file stays as it is, so that the version before
// still finds what it needs in it.
func Import(path, node string) (bool, error) {
	if _, err := os.Stat(path); err == nil || !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	b, err := os.ReadFile(node)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	s, err := FromNode(b)
	if err != nil {
		return false, fmt.Errorf("%s: %w", node, err)
	}
	return true, s.Save(path)
}

// FromNode is the settings that do what those in a node.json from before 1.9
// did.
func FromNode(b []byte) (Settings, error) {
	var c struct {
		Station struct {
			Advanced struct {
				Vocoder    string `json:"vocoder"`
				AMBEDevice string `json:"ambeDevice"`
				AMBEBaud   int    `json:"ambeBaud"`
			} `json:"advanced"`
		} `json:"station"`
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return Settings{}, err
	}
	s := Default()
	switch a := c.Station.Advanced; a.Vocoder {
	case "usb":
		s.Encoders = []Encoder{{Name: "Stick 1", Type: Stick, Port: FirstPort, Device: a.AMBEDevice, Baud: a.AMBEBaud}}
	case "server": // it uses the encoders of another machine
		s.Encoders = []Encoder{}
	}
	return s, s.Check()
}

// ForOthers is s for a machine that is only an AMBE server: other computers
// can use it. If s is still the default, each stick that is plugged in gets a
// port of its own, in place of the software encoders.
func (s Settings) ForOthers(ports []devices.Port) Settings {
	s.Encoders = slices.Clone(s.Encoders)
	for i := range s.Encoders {
		s.Encoders[i].Share = false // as in the default
	}
	if reflect.DeepEqual(s.Encoders, Default().Encoders) {
		var sticks []Encoder
		for _, p := range ports {
			if n := len(sticks); p.Stick && n < MaxEncoders {
				sticks = append(sticks, Encoder{Name: fmt.Sprintf("Stick %d", n+1), Type: Stick, Port: FirstPort + n, Device: p.Path})
			}
		}
		if len(sticks) > 0 {
			s.Encoders = sticks
		}
	}
	for i := range s.Encoders {
		s.Encoders[i].Share = true
	}
	return s
}
