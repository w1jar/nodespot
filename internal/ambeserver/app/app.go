// Package app puts the parts of the AMBE server together: it turns the
// settings into encoders, keeps the settings, and gathers what the web page
// shows.
package app

import (
	"errors"
	"io"
	"log"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/ambeserver/config"
	"github.com/w1jar/nodespot/internal/ambeserver/devices"
	"github.com/w1jar/nodespot/internal/ambeserver/server"
	"github.com/w1jar/nodespot/internal/ambeserver/softchip"
)

// Options are the settings that are not on the web page.
type Options struct {
	Version string
	// File is where the settings are kept.
	File string
	// MayFind reports whether a stick on devices.Auto may be looked for. On a
	// machine with a radio it may not: the radio's serial port can look like
	// that of a stick, and what the server sends would go to it. Nil is no.
	MayFind func() bool
	// Software is where the software vocoders come from.
	Software Software
	// Output is where the log goes besides the web page.
	Output io.Writer
}

// App is the running program.
type App struct {
	opt     Options
	log     *Lines
	logger  *log.Logger
	finder  devices.Finder
	started time.Time

	mu       sync.Mutex
	settings config.Settings
	server   *server.Server
	closed   bool
}

var thisMachine = netip.MustParseAddr("127.0.0.1")

// errFind is why there is no looking for a stick on a machine with a radio.
var errFind = errors.New("choose the port of the stick: the node on this machine has serial ports of its own")

// Start starts the encoders in the settings file.
func Start(opt Options) *App {
	a := &App{opt: opt}
	a.start()
	return a
}

func (a *App) start() {
	opt := a.opt
	a.log, a.started = &Lines{out: opt.Output}, time.Now()
	a.logger = log.New(a.log, "", 0)
	a.logger.Printf("AMBE server of nodespot %s", opt.Version)
	s, err := config.Load(opt.File)
	if err != nil {
		// The web page must be able to put it right.
		a.logger.Printf("the settings cannot be used, so the default ones are: %v", err)
		s = config.Default()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.settings = s
	a.apply()
}

// Close stops the encoders.
func (a *App) Close() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.closed = true
	a.server.Apply(nil, time.Second)
}

// Settings is the settings now.
func (a *App) Settings() config.Settings {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.settings
	s.Encoders = slices.Clone(s.Encoders)
	return s
}

// Invalid is an error in the settings a user gave.
type Invalid struct{ error }

// Change checks, saves and applies new settings.
func (a *App) Change(s config.Settings) error {
	s.Encoders = slices.Clone(s.Encoders)
	if err := s.Check(); err != nil {
		return Invalid{err}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := s.Save(a.opt.File); err != nil {
		return err
	}
	a.settings = s
	a.logger.Printf("new settings")
	a.apply()
	a.fit()
	return nil
}

// found is told that a chip has said how many channels it has.
func (a *App) found() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.closed {
		a.fit()
	}
}

// fit gives each channel of the sticks a UDP port, and keeps it in the
// settings, where the node finds it. Called with mu.
func (a *App) fit() {
	s := a.settings
	s.Encoders = slices.Clone(s.Encoders)
	if !s.Fit(a.server.Has()) {
		return
	}
	if err := s.Save(a.opt.File); err != nil {
		a.logger.Printf("the ports of a stick's channels cannot be saved: %v", err)
		return
	}
	a.settings = s
	a.logger.Printf("new ports for the channels of a stick")
	a.apply()
}

// apply makes the encoders those of the settings. Called with mu.
func (a *App) apply() {
	if a.server == nil {
		a.server = &server.Server{Retry: 2 * time.Second, Log: a.logger, Found: a.found}
	}
	var chosen []string // the ports that are not for "auto"
	for _, e := range a.settings.Encoders {
		if e.Type == config.Stick && e.Device != devices.Auto {
			chosen = append(chosen, e.Device)
		}
	}
	slices.Sort(chosen)
	var specs []server.Spec
	for _, e := range a.settings.Encoders {
		spec := server.Spec{Name: e.Name, Port: e.Port, More: e.More, Bind: thisMachine}
		if e.Share {
			spec.Bind = netip.Addr{}
		}
		if e.Type == config.Software {
			spec.Software, spec.Key, spec.Open = true, config.Software, a.openSoftware
		} else {
			key := []string{config.Stick, e.Device, time.Duration(e.Baud).String()}
			if e.Device == devices.Auto {
				key = append(key, chosen...)
			}
			spec.Key = strings.Join(key, "|")
			spec.Open = func(attempt int) (io.ReadWriteCloser, error) {
				if e.Device == devices.Auto && (a.opt.MayFind == nil || !a.opt.MayFind()) {
					return nil, errFind
				}
				baud := e.Baud
				if baud == 0 {
					baud = devices.Speeds[attempt%len(devices.Speeds)]
				}
				return a.finder.Open(e.Device, baud, chosen)
			}
		}
		specs = append(specs, spec)
	}
	a.server.Apply(specs, time.Duration(a.settings.Idle)*time.Second)
}

func (a *App) openSoftware(int) (io.ReadWriteCloser, error) {
	v, err := a.opt.Software.Open()
	if err != nil {
		return nil, err
	}
	return softchip.New(v), nil
}

// Status is what the web page shows.
type Status struct {
	Version  string          `json:"version"`
	Uptime   int64           `json:"uptime"` // seconds
	Settings config.Settings `json:"settings"`
	Encoders []server.Status `json:"encoders"`
	Dropped  int             `json:"dropped"`
	// Software is set if the software vocoder is installed.
	Software bool           `json:"software"`
	Devices  []devices.Port `json:"devices"`
	// MayFind is set if a stick may be on devices.Auto.
	MayFind bool   `json:"mayFind"`
	Log     []Line `json:"log"`
}

// Status is how everything is doing.
func (a *App) Status() Status {
	s := a.Settings()
	a.mu.Lock()
	encoders, dropped := a.server.Status()
	a.mu.Unlock()
	return Status{
		Version: a.opt.Version, Uptime: int64(time.Since(a.started).Seconds()), Settings: s,
		Encoders: encoders, Dropped: dropped, Software: a.opt.Software.Installed(), Devices: a.finder.List(),
		MayFind: a.opt.MayFind != nil && a.opt.MayFind(), Log: a.log.Recent(),
	}
}
