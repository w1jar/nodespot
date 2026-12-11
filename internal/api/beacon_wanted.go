package api

import (
	"slices"

	"github.com/w1jar/nodespot/internal/native/mode"
)

// BeaconInUse reports whether a Beacon connection exists on this node: the
// Beacon mode is set up and is in the Dashboard's mode row (a node from before
// that row existed shows every mode). It decides whether the Beacon room list
// is downloaded at all.
func (s *Server) BeaconInUse() bool {
	s.nw.mu.RLock()
	set := s.nw.beaconSet
	s.nw.mu.RUnlock()
	if !set {
		return false
	}
	a := s.settings().AddedModes
	return a == nil || slices.Contains(*a, mode.Beacon)
}
