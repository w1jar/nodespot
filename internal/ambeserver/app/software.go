package app

import (
	"github.com/w1jar/nodespot/internal/ambeserver/md380"
	"github.com/w1jar/nodespot/internal/ambeserver/softchip"
)

// Software is where software vocoders come from.
type Software interface {
	Installed() bool
	// Open starts a vocoder.
	Open() (softchip.Vocoder, error)
}

// Package is md380-emu from its Debian package, in this directory, run in
// qemu. nodespot-helper installs it.
type Package string

// Installed implements Software.
func (p Package) Installed() bool { return md380.Installed(string(p)) }

// Open implements Software.
func (p Package) Open() (softchip.Vocoder, error) {
	v, err := md380.Dial(string(p))
	if err != nil {
		return nil, err
	}
	return v, nil
}
