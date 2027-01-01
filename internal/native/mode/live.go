package mode

import "maps"

// LiveSetter is a mode that takes a change of some settings while it runs, so
// that it is not rebuilt for it (a rebuild drops its links and logins).
type LiveSetter interface {
	// LiveKeys are the settings SetLive applies.
	LiveKeys() []string
	// SetLive applies the LiveKeys of s. It does nothing when they are as
	// they were.
	SetLive(s Settings) error
}

// Without returns s without the values of keys. s is not changed.
func (s Settings) Without(keys ...string) Settings {
	s.Values = maps.Clone(s.Values)
	for _, k := range keys {
		delete(s.Values, k)
	}
	return s
}
