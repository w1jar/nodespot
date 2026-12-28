// Package devices finds serial ports, and the AMBE sticks among them.
package devices

import (
	"errors"
	"io"
	"slices"
	"sync"

	"github.com/w1jar/nodespot/internal/ambeserver/serial"
)

// Auto stands for the first stick that no other encoder uses.
const Auto = "auto"

// Speeds are the ones that sticks have, the usual one first. The last is that
// of sticks with three channels.
var Speeds = []int{460800, 230400, withFlow}

// withFlow is the speed at which sticks use flow control.
const withFlow = 921600

var (
	errNoStick = errors.New("no AMBE stick found that is free; plug one in, or choose its port in the settings")
	errInUse   = errors.New("another vocoder uses this port")
)

// Port is a serial port.
type Port struct {
	Path string `json:"path"`
	Name string `json:"name"` // for people
	// Stick is set if it looks like an AMBE stick. Others are not tried: what
	// the server sends could upset what is there, such as the modem of a
	// hotspot.
	Stick bool `json:"stick"`
}

// Finder finds ports and keeps track of those in use.
type Finder struct {
	Dir string // instead of /dev, for tests; not on Windows

	mu   sync.Mutex
	used map[string]bool
}

// List is the serial ports of the computer, sticks first.
func (f *Finder) List() []Port {
	out := f.ports()
	slices.SortStableFunc(out, func(a, b Port) int {
		switch {
		case a.Stick == b.Stick:
			return 0
		case a.Stick:
			return -1
		}
		return 1
	})
	return out
}

// Open opens the port at path, or with Auto a stick that is neither in use
// nor in reserved.
func (f *Finder) Open(path string, baud int, reserved []string) (io.ReadWriteCloser, error) {
	real, err := f.claim(path, reserved)
	if err != nil {
		return nil, err
	}
	file, err := serial.Open(real, baud, baud == withFlow)
	if err != nil {
		f.release(real)
		return nil, err
	}
	return &open{Port: file, release: sync.OnceFunc(func() { f.release(real) })}, nil
}

func (f *Finder) claim(path string, reserved []string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	real := ""
	if path == Auto {
		var not []string
		for _, r := range reserved {
			if r, err := resolve(r); err == nil {
				not = append(not, r)
			}
		}
		for _, p := range f.List() {
			r, err := resolve(p.Path)
			if p.Stick && err == nil && !f.used[r] && !slices.Contains(not, r) {
				real = r
				break
			}
		}
		if real == "" {
			return "", errNoStick
		}
	} else {
		var err error
		if real, err = resolve(path); err != nil {
			return "", err
		}
		if f.used[real] {
			return "", errInUse
		}
	}
	if f.used == nil {
		f.used = map[string]bool{}
	}
	f.used[real] = true
	return real, nil
}

func (f *Finder) release(real string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.used, real)
}

type open struct {
	*serial.Port
	release func()
}

func (o *open) Close() error {
	defer o.release()
	return o.Port.Close()
}
