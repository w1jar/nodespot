package calib

import (
	"errors"
	"fmt"

	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// SaveOffset writes the receive offset of a hat mode (node.HatDMR and so on)
// into the node config at path and returns the value it replaced. Every other setting is kept as the node's own loader
// reads it; the file is checked with the node's validation, replaced
// atomically and keeps its permission bits and owner (so the node, which
// runs as another user, can still read it). txOffsetHz is left as it is, so
// the transmit frequency does not move (there is no TX calibration).
func SaveOffset(path, hat string, off int) (old int, err error) {
	c, err := node.LoadConfig(path)
	if err != nil {
		return 0, err
	}
	if radio.Preset(c.Station.Radio.Preset) != radio.PresetMMDVM {
		return 0, errors.New("the radio preset is not mmdvm")
	}
	if c.Station.Radio.MMDVM == nil {
		c.Station.Radio.MMDVM = &node.MMDVMConfig{}
	}
	m := c.Station.Radio.MMDVM
	if old, err = m.SetRXOffset(hat, off); err != nil {
		return 0, err
	}
	if err := node.SaveConfigKeep(path, c); err != nil {
		return old, fmt.Errorf("not saved: %w", err)
	}
	return old, nil
}
