// Package nodetest runs a node engine with fake modes and a fake radio,
// served on a real control socket, for the app's tests and its demo mode.
// Nothing reaches a network or a device.
package nodetest

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/bmapi"
	"github.com/w1jar/nodespot/internal/dv/vocoder"
	"github.com/w1jar/nodespot/internal/native/mode"
	_ "github.com/w1jar/nodespot/internal/native/mode/all" // the mode specs (fields, titles)
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/native/radio/k4h818"
	"github.com/w1jar/nodespot/internal/tgifapi"
)

// Rig is a running fake node.
type Rig struct {
	Engine *node.Engine
	Radio  *radio.Fake
	// Socket is the control socket's path, ConfigPath the node config the
	// engine saves to.
	Socket     string
	ConfigPath string

	mu     sync.Mutex
	fakes  map[string]*modetest.Fake
	onNew  func(*modetest.Fake)
	cancel context.CancelFunc
	done   chan struct{}
	tmp    string
}

// Options configure Start.
type Options struct {
	// Dir holds the socket and the config ("" makes a short temporary
	// directory, removed by Close: a Unix socket path must be short).
	Dir string
	// OnBuild is called for every fake mode the engine builds.
	OnBuild func(*modetest.Fake)
	Log     *slog.Logger
	// Modem, when set, is the MMDVM modem the engine reports (see
	// [DemoModem]).
	Modem node.Modem
	// RF and AMBE, when set, are the RF endpoint and the software AMBE
	// vocoder of a hat.
	RF   node.RFLink
	AMBE vocoder.AMBE
	// Display, when set, is the display the control server reports (a
	// *display.Runner on a fake bus, or a stub).
	Display node.DisplayControl
	// BMAPI is the BrandMeister API client of the node (default: one aimed at
	// a closed local port, so nothing reaches the real BrandMeister).
	BMAPI *bmapi.Client
	// TGIFAPI is the TGIF API client of the node (default: one aimed at a
	// closed local port, so nothing reaches the real TGIF).
	TGIFAPI *tgifapi.Client
	// StateDir is the node's state directory (see node.Options.StateDir).
	StateDir string
	// StepWeb steps the browser's push-to-talk every 20 ms (Engine.StepWeb),
	// as Engine.Run would, so a key from the browser reaches the fake mode and
	// ends on its own.
	StepWeb bool
	// RadioInfo, when set, is the radio hardware the engine reports (the
	// default is the legacy SHARI). RadioConfig is what it was opened with.
	RadioInfo   *radio.Info
	RadioConfig radio.Config
	// K4H818, when set, stands in for the K4H818 sessions.
	K4H818 func(radio.Config, *k4h818.Settings) (k4h818.Result, error)
}

// Start builds the engine from cfg (nil: an empty config), starts it and
// serves its control socket.
func Start(cfg *node.Config, o Options) (*Rig, error) {
	if cfg == nil {
		cfg = &node.Config{Version: node.ConfigVersion, Modes: map[string]mode.Settings{}}
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	r := &Rig{Radio: radio.NewFake(), fakes: map[string]*modetest.Fake{}, onNew: o.OnBuild, done: make(chan struct{})}
	dir := o.Dir
	if dir == "" {
		d, err := os.MkdirTemp("", "nodespot-nd")
		if err != nil {
			return nil, fmt.Errorf("nodetest: %w", err)
		}
		dir, r.tmp = d, d
	}
	r.Socket = filepath.Join(dir, "control.sock")
	r.ConfigPath = filepath.Join(dir, "node.json")
	if o.BMAPI == nil {
		o.BMAPI = &bmapi.Client{BaseURL: "http://127.0.0.1:1/", Timeout: time.Second}
	}
	if o.TGIFAPI == nil {
		o.TGIFAPI = &tgifapi.Client{BaseURL: "http://127.0.0.1:1/v1/", Timeout: time.Second}
	}
	var info radio.Info
	if o.RadioInfo != nil {
		info = *o.RadioInfo
	}
	e, err := node.New(cfg, node.Options{
		BMAPI: o.BMAPI, TGIFAPI: o.TGIFAPI, RadioInfo: info, RadioConfig: o.RadioConfig, K4H818: o.K4H818,
		Radio: r.Radio, ConfigPath: r.ConfigPath, Log: o.Log, StopTimeout: time.Second,
		Modem: o.Modem, RF: o.RF, AMBE: o.AMBE, StateDir: o.StateDir, ModemConfig: cfg.Station.Radio.MMDVM.ResolvedFor(cfg.Station),
		// Like the real builder: an unknown mode or settings that fail
		// the spec's check are refused.
		Build: func(n string, env mode.Env, s mode.Settings) (mode.Mode, error) {
			sp, ok := mode.LookupNamed(n, env.Title)
			if !ok {
				return nil, fmt.Errorf("unknown mode %q", n)
			}
			if err := sp.CheckEnv(env, s); err != nil {
				return nil, err
			}
			f := modetest.New(n)
			r.mu.Lock()
			r.fakes[n] = f
			cb := r.onNew
			r.mu.Unlock()
			if cb != nil {
				cb(f)
			}
			return f, nil
		},
	})
	if err != nil {
		r.cleanup()
		return nil, fmt.Errorf("nodetest: %w", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := e.Start(ctx); err != nil {
		cancel()
		r.cleanup()
		return nil, fmt.Errorf("nodetest: %w", err)
	}
	ln, err := node.Listen(r.Socket)
	if err != nil {
		cancel()
		e.Close()
		r.cleanup()
		return nil, fmt.Errorf("nodetest: %w", err)
	}
	r.Engine, r.cancel = e, cancel
	if o.StepWeb {
		go func() {
			t := time.NewTicker(20 * time.Millisecond)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case now := <-t.C:
					e.StepWeb(now)
				}
			}
		}()
	}
	srv := node.NewServer(e, node.ServerOptions{Log: o.Log, Display: o.Display})
	if aln, err := node.Listen(node.AudioSocketFor(r.Socket)); err == nil {
		go func() { _ = srv.ServeAudio(ctx, aln) }()
	}
	go func() {
		defer close(r.done)
		_ = srv.Serve(ctx, ln)
	}()
	return r, nil
}

// Client returns a client for the rig's socket.
func (r *Rig) Client() *node.Client { return node.NewClient(r.Socket) }

// Fake returns the fake mode named n, or nil while the engine has not
// built it.
func (r *Rig) Fake(n string) *modetest.Fake {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.fakes[n]
}

// Close stops serving, closes the engine and removes a temporary
// directory.
func (r *Rig) Close() {
	r.cancel()
	<-r.done
	r.Engine.Close()
	r.cleanup()
}

func (r *Rig) cleanup() {
	if r.tmp != "" {
		os.RemoveAll(r.tmp)
	}
}
