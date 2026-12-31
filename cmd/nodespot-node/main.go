// Command nodespot-node is the native node: one radio (a USB interface such as
// the SHARI) and exactly one active network mode, AllStar, EchoLink or one of
// the digital voice networks. Whatever mode is active, its audio goes out to the radio and the
// radio's audio goes out to it; networks are never bridged.
//
// It reads /etc/nodespot/node.json (a missing file is a first boot: the node
// runs idle), serves the control API on /run/nodespot-node/control.sock and
// logs to stderr. SIGHUP reloads the config; SIGINT and SIGTERM stop it.
// Every exit path unkeys the transmitter.
//
// "nodespot-node calibrate" is a separate command (see calibrate.go): it
// finds the best receive offset of an MMDVM modem.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/w1jar/nodespot/internal/bmapi"
	"github.com/w1jar/nodespot/internal/dv/ctl"
	"github.com/w1jar/nodespot/internal/favfile"
	"github.com/w1jar/nodespot/internal/hamdb"
	"github.com/w1jar/nodespot/internal/hostlists"
	"github.com/w1jar/nodespot/internal/native/audio"
	"github.com/w1jar/nodespot/internal/native/display"
	"github.com/w1jar/nodespot/internal/native/mode"
	_ "github.com/w1jar/nodespot/internal/native/mode/all"
	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/native/radio"
	"github.com/w1jar/nodespot/internal/nodelist"
	"github.com/w1jar/nodespot/internal/radioid"
	"github.com/w1jar/nodespot/internal/tgifapi"
	"github.com/w1jar/nodespot/internal/useragent"
)

var version = "dev"

// exitConfig (EX_CONFIG) tells systemd that restarting cannot help.
const exitConfig = 78

// exitRestart (EX_TEMPFAIL) asks systemd (Restart=on-failure) to start the
// daemon again, after the radio wiring changed.
const exitRestart = 75

// webUser is the web app's user, which may use the control socket.
const webUser = "nodespot"

func main() { os.Exit(run(os.Args[1:], os.Stderr)) }

func run(args []string, stderr io.Writer) (code int) {
	useragent.SetVersion(version)
	if len(args) > 0 && args[0] == "calibrate" {
		return runCalibrate(args[1:], os.Stdin, os.Stdout, stderr)
	}
	fs := flag.NewFlagSet("nodespot-node", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath := fs.String("config", node.DefaultConfigPath, "config file")
	sock := fs.String("socket", node.DefaultSocket, "control socket")
	audioSock := fs.String("audio-socket", "", "audio socket for listening in the browser (default: audio.sock next to the control socket)")
	hamdbPath := fs.String("hamdb", "/var/lib/nodespot/"+hamdb.FileName, "hamdb.org callsign cache the web app keeps, read-only, to name callers on the display (\"\": off)")
	astPath := fs.String("astdb", "/var/lib/nodespot/"+nodelist.FileName, "AllStar node list the web app downloads, read-only, to show a node's callsign on the display (\"\": off)")
	ridPath := fs.String("radioid", "/var/lib/nodespot/"+radioid.FileName, "radioid.net user list the web app downloads, read-only, to name callers on the display (\"\": off)")
	hlDir := fs.String("hostlists", "/var/lib/nodespot/hostlists", "DMR, YSF and NXDN host lists the web app downloads, read-only, to tell BrandMeister masters apart and to find a reflector dialed from a DMR radio (\"\": off)")
	favPath := fs.String("favorites", "/var/lib/nodespot/"+favfile.FileName, "favorites the web app keeps, read-only, for the room list of a YSF radio and to name the target of a call on the display (\"\": off)")
	stateDir := fs.String("state", "/var/lib/nodespot-node", "directory for the node's own state: nothing is kept there now; at start the node deletes the old level review recordings it finds (\"\": none)")
	debug := fs.Bool("debug", false, "log debug messages")
	showVersion := fs.Bool("version", false, "print the version and exit")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *showVersion {
		fmt.Fprintln(stderr, "nodespot-node", version)
		return 0
	}
	ctl.Version = version
	level := slog.LevelInfo
	if *debug {
		level = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: level}))

	cfg, err := node.LoadConfig(*cfgPath)
	if err != nil {
		log.Error("config", "err", err)
		return exitConfig
	}

	rc := cfg.Station.Radio.Wiring()
	r, rinfo, err := radio.Open(rc)
	switch {
	case errors.Is(err, radio.ErrNoRadio):
		log.Warn("no radio interface found; running without one", "preset", rinfo.Interface.Preset, "err", err)
		r, rinfo.Present = radio.NewFake(), false
	case err != nil:
		log.Error("radio", "err", err)
		return 1
	case rinfo.Interface.Preset == radio.PresetMMDVM:
		log.Info("radio preset mmdvm: the sound-chip radio is not used")
	case rinfo.Present:
		log.Info("radio interface", "preset", rinfo.Interface.Preset, "chip", rinfo.Chip, "usb", rinfo.USBID,
			"ptt", rinfo.Interface.PTTPin, "cos", rinfo.Interface.COS, "sa818", rinfo.Interface.SA818)
	case rinfo.Detected:
		log.Info("no radio preset uses the detected interface; running without a radio", "chip", rinfo.Chip, "usb", rinfo.USBID)
	}
	absent := !rinfo.Present
	// Every exit path, a panic included, unkeys the transmitter.
	defer func() {
		if p := recover(); p != nil {
			log.Error("panic", "err", p)
			code = 2
		}
		_ = r.SetPTT(false)
		_ = r.Close()
	}()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	// The radio is opened once. When a saved station changes its wiring
	// (PTT GPIO, polarity, SA818 port) the daemon exits with exitRestart
	// and systemd starts it again on the new wiring. The short wait lets
	// the save's reply reach the app first.
	var restart atomic.Bool
	radioChanged := func() {
		log.Info("radio wiring changed; restarting to reopen the radio")
		time.Sleep(time.Second)
		restart.Store(true)
		stop()
	}

	// The mmdvm preset runs the MMDVM driver and its RF endpoint; the
	// engine keeps the radioless PCM path.
	opts := node.Options{
		Radio: r, RadioAbsent: absent, RadioConfig: rc, RadioInfo: rinfo,
		Version: version, ConfigPath: *cfgPath, Log: log, RadioChanged: radioChanged, StateDir: *stateDir, Debug: *debug,
	}
	// Callers are named from the web app's radioid.net list, then from its
	// hamdb.org cache, when this process can read them; both are read in the
	// background, never on the render path.
	var ridLook, hamLook, nxdnLook node.Lookup
	if *ridPath != "" {
		rid := radioid.NewReader(*ridPath)
		ridLook = node.RadioIDLookup(rid)
		// NXDN IDs from radioid.net's NXDN list, which the web app keeps
		// next to user.csv.
		nxdn := radioid.NewReader(filepath.Join(filepath.Dir(*ridPath), radioid.NXDNFileName))
		nxdnLook = node.RadioIDLookup(nxdn)
		opts.NXDNCallerID = func(call string) uint32 {
			if u, ok := nxdn.ByCallsign(call); ok {
				return u.ID
			}
			return 0
		}
		opts.CallerID = func(call string) uint32 {
			if u, ok := rid.ByCallsign(call); ok {
				return u.ID
			}
			return 0
		}
	}
	if *hamdbPath != "" {
		hamLook = node.HamDBLookup(hamdb.NewReader(*hamdbPath))
	}
	// The radio path names DMR IDs only, so it keeps to the radioid.net list.
	opts.Callers, opts.NXDNCallers = ridLook, nxdnLook
	look := node.Lookups(ridLook, hamLook)
	opts.CallerNames = look
	// AllStar nodes are named from the web app's node list, looked up one
	// node at a time in the background.
	var nodes node.NodeLookup
	if *astPath != "" {
		nodes = node.AllStarLookup(nodelist.NewReader(*astPath))
	}
	opts.BMAPI = bmapi.New(version)
	opts.TGIFAPI = tgifapi.New(version)
	if *hlDir != "" {
		dir := *hlDir
		opts.IsBMMaster = func(host string) bool { return hostlists.IsBMHostFile(dir, host) }
		opts.TGName = hostlists.NewTGFiles(dir).Name
		opts.IPSC3 = func(host string) (mode.IPSC3Server, bool) { return hostlists.IPSC3ServerFile(dir, host) }
		opts.Reflectors = func(m, ref string) (mode.Target, bool) {
			it, ok := hostlists.LookupFile(dir, m, ref)
			if !ok || it.Address == "" {
				return mode.Target{}, false
			}
			return mode.Target{ID: ref, Name: it.Name, Host: it.Address, Port: it.Port}, true
		}
		opts.ReflectorNames = func(m string) []string { return hostlists.NamesFile(dir, m) }
		opts.Rooms = func(m string) []node.DialRoom {
			items := hostlists.ItemsFile(dir, m)
			out := make([]node.DialRoom, len(items))
			for i, it := range items {
				out[i] = node.DialRoom{ID: it.Value, Name: it.Name, Desc: it.Detail}
			}
			return out
		}
	}
	if path := *favPath; path != "" {
		opts.Favorites = func(m string) []node.DialRoom {
			l, err := favfile.Read(path)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				log.Warn("favorites for the radio's room list", "err", err)
			}
			var out []node.DialRoom
			for _, f := range l {
				if f.Mode == m {
					out = append(out, node.DialRoom{ID: f.Target, Name: f.Label})
				}
			}
			return out
		}
	}
	if *favPath != "" {
		opts.FavoriteName = favfile.NewNames(*favPath).Name
	}
	// The display reaches the hat's own serial port through the modem driver
	// (a Nextion screen on the hat's header); nil without an MMDVM radio.
	var hatSerial display.ModemSerial
	// A marker from the web app's receive tuner starts the tuning mode: the
	// hat is opened receive-only for the tuner instead of the driver, and
	// saving or closing the tuner restarts the node back to normal.
	tuning := node.TakeRXTuneMarker(*stateDir, time.Now())
	if rinfo.Interface.Preset == radio.PresetMMDVM && tuning {
		ms := cfg.Station.Radio.MMDVM.ResolvedFor(cfg.Station)
		log.Info("receive tuner: the hat is opened for tuning, receive only")
		tn := startRXTuner(ms, log)
		defer tn.Close()
		opts.RXTuner = tn
	} else if rinfo.Interface.Preset == radio.PresetMMDVM {
		ms := cfg.Station.Radio.MMDVM.ResolvedFor(cfg.Station)
		mctx, cancelModem := context.WithCancel(ctx)
		mr := startModem(mctx, cfg, ms, log)
		defer func() {
			cancelModem()
			mr.stop()
		}()
		opts.Modem, opts.ModemConfig = mr.d, ms
		hatSerial = mr.d
		opts.RF = mr.ep
	}
	e, err := node.New(cfg, opts)
	if err != nil {
		log.Error("node", "err", err)
		return 1
	}
	defer e.Close()

	if err := e.ProgramIfChanged(); err != nil {
		log.Warn("radio channel", "err", err)
	}
	if err := e.Start(ctx); err != nil {
		log.Warn("restoring the active mode", "err", err)
	}

	ln, err := node.Listen(*sock)
	if err != nil {
		log.Error("control", "err", err)
		return 1
	}
	// The display (an I2C OLED or a Nextion screen) follows the saved settings live (switched off by
	// default); a missing display is a status, never a failure.
	disp := display.NewManager(e.DisplaySourceWith(node.CachedIP(node.LocalIP, 15*time.Second), look, nxdnLook, nodes), func() display.ModemSerial { return hatSerial })
	dctx, cancelDisplay := context.WithCancel(ctx)
	displayDone := make(chan struct{})
	go func() {
		defer close(displayDone)
		disp.Run(dctx)
	}()
	srv := node.NewServer(e, node.ServerOptions{Allow: allowed(), Log: log, Display: disp})
	go func() {
		if err := srv.Serve(ctx, ln); err != nil {
			log.Error("control", "err", err)
			stop()
		}
	}()
	aPath := *audioSock
	if aPath == "" {
		aPath = node.AudioSocketFor(*sock)
	}
	if aln, err := node.Listen(aPath); err != nil {
		log.Warn("audio socket: listening in the browser is off", "err", err)
	} else {
		go func() {
			if err := srv.ServeAudio(ctx, aln); err != nil {
				log.Warn("audio socket", "err", err)
			}
		}()
	}
	go e.WatchConfig(ctx, 5*time.Second)
	go reloadOnHUP(ctx, e, log)

	log.Info("running", "version", version, "radio", !absent, "config", *cfgPath, "socket", *sock)
	clock := audio.NewRealClock()
	defer clock.Stop()
	e.Run(ctx, clock)
	log.Info("stopping")
	cancelDisplay() // switches the panel off
	select {
	case <-displayDone:
	case <-time.After(2 * time.Second):
	}
	if restart.Load() {
		return exitRestart
	}
	return 0
}

func reloadOnHUP(ctx context.Context, e *node.Engine, log *slog.Logger) {
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	defer signal.Stop(hup)
	for {
		select {
		case <-ctx.Done():
			return
		case <-hup:
			if err := e.Reload(ctx); err != nil {
				log.Warn("config reload", "err", err)
			} else {
				log.Info("config reloaded")
			}
		}
	}
}

// allowed lets root, this daemon's own user and the web app's user use the
// control socket.
func allowed() func(int) bool {
	me := os.Getuid()
	web := -1
	if u, err := user.Lookup(webUser); err == nil {
		if n, err := strconv.Atoi(u.Uid); err == nil {
			web = n
		}
	}
	return func(uid int) bool { return uid == 0 || uid == me || (web >= 0 && uid == web) }
}
