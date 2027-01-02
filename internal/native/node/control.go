package node

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/native/display"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// DefaultSocket is the control socket. There is no TCP listener: the web
// app talks to the node through this socket only.
const DefaultSocket = "/run/nodespot-node/control.sock"

// MaxRequest bounds one request line.
const MaxRequest = 1 << 20

// Request is one control request, one JSON object per line.
type Request struct {
	ID   uint64          `json:"id,omitempty"`
	Op   string          `json:"op"`
	Args json.RawMessage `json:"args,omitempty"`
}

// Response answers a Request with the same ID.
type Response struct {
	ID    uint64 `json:"id,omitempty"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
	// Code names a refusal the caller may act on (CodeOtherSlot).
	Code string `json:"code,omitempty"`
	Data any    `json:"data,omitempty"`
}

// CodeOtherSlot is Response.Code for ErrOtherSlot.
const CodeOtherSlot = "on_other_slot"

// MaxDirResults bounds one directory search.
const MaxDirResults = 200

// Control ops.
const (
	OpStatus        = "status"       // -> Status
	OpModes         = "modes"        // -> []ModeInfo (passwords never returned)
	OpSaveStation   = "save_station" // {station} -> Status
	OpSaveMode      = "save_mode"    // {mode, settings} -> ModeInfo list
	OpDeleteMode    = "delete_mode"  // {mode}
	OpSelect        = "select"       // {mode, target?, announce?, slot?} -> Status ("" or "none": idle; slot: Split only)
	OpStopBG        = "stop_bg"      // {mode} -> Status (stops the mode if it runs in the background; the active mode is left alone)
	OpConnect       = "connect"      // {target, slot?} on the active mode -> Status (slot: Split only)
	OpDisconnect    = "disconnect"   // {slot?} -> Status (slot 1 or 2: that slot only)
	OpLastHeard     = "last_heard"   // {limit?} -> []mode.Heard
	OpNowCalling    = "now_calling"  // -> *Calling (null when nobody is talking)
	OpRadioLevels   = "radio_levels" // -> radio.Levels
	OpInputLevel    = "input_level"  // -> InputLevel
	OpHatForget     = "hat_forget"   // -> HatLevel (empties the DMR leveler's station memory)
	OpVocoderFree   = "vocoder_free" // -> Status (frees the AMBE chip's pin to a timeslot)
	OpHatSample     = "hat_sample"   // {action: play|stop} -> HatLevel (the hat leveler's Play sample)
	OpRadioTune     = "radio_tune"   // {rxVolume?, txVolume?, rxBoost?} -> radio.Levels
	OpRadioProg     = "radio_program"
	OpRadioInfo     = "radio_info"           // -> RadioDetail
	OpK4H818Read    = "k4h818_read"          // -> k4h818.Result (reads the K4H818, changes nothing)
	OpModemStatus   = "modem_status"         // -> ModemInfo (never the modem's unique ID)
	OpModemReset    = "modem_reset"          // -> ModemInfo (closes and reopens the MMDVM modem)
	OpRXTune        = "rx_tune"              // {action: status|start|save|discard|again, offsetHz?} -> RXTune (the hat's receive tuner)
	OpDisplayStatus = "display_status"       // -> display.Status
	OpDisplayTest   = "display_test"         // -> display.Status (shows the test pattern for about 10 s)
	OpTestTone      = "test_tone"            // {seconds?, stop?} -> Status (seconds 0: 5, at most 10)
	OpAutosetRx     = "autoset_rx"           // {cancel?} -> AutosetStatus (starts, or cancels, the receive auto-set)
	OpAutosetStat   = "autoset_status"       // -> AutosetStatus
	OpTune          = "tune"                 // {action: status|start|cancel|apply|step, step?: TuneAction} -> TuneStatus (the guided audio test)
	OpTuningDismiss = "radio_tuning_dismiss" // -> Status (dismisses the "tune your audio" reminder)
	OpConfig        = "config"               // -> the station settings (no mode passwords)
	OpReload        = "reload"               // read the config file again
	OpDirSearch     = "directory_search"     // {mode, q, limit?} -> mode.DirResult (EchoLink's station list)
	OpBMCard        = "bm_card"              // -> BMState (the BrandMeister card; BrandMeister's answers are cached for a minute)
	OpBMAction      = "bm_action"            // {action, slot?, group?} -> BMState (a change through the BrandMeister API; needs the API key)
	OpDMRStatic     = "dmr_static"           // {action, slot, group, mode?} -> DMRStatics (saves the DMR+ static talkgroups and logs in again)
	OpTGIFCard      = "tgif_card"            // {refresh?} -> TGIFState (the TGIF statics card; from the cache, TGIF is asked only with refresh)
	OpTGIFAction    = "tgif_action"          // {action, slot, group} -> TGIFState (a change through the TGIF API; needs the API token and a TGIF login)
	OpAddConnection = "add_connection"       // {preset, name?} -> mode.Connection (a new DMR+ connection with the preset's settings)
	OpRenameConn    = "rename_connection"    // {id, name} -> mode.Connection
	OpDeleteConn    = "delete_connection"    // {id} (stops it and removes its settings, tune and dial code)
	OpBMKey         = "bm_key"               // {key?, clear?} -> BMState (saves or removes the BrandMeister API key; never returned)
	OpDialPlan      = "dialplan"             // -> DialPlanInfo
	OpSaveDialPlan  = "save_dialplan"        // {plan} -> DialPlanInfo (checked; the active mode uses it at once)
	OpVoiceRec      = "voice_rec"            // {action: status|start|stop|delete|read, name?, offset?} -> VoiceRec, or VoiceRecPart for read (voicerec.go)
	OpDStarRec      = "dstar_rec"            // {action: status|start|stop|delete|read, name?, offset?} -> DStarRec, or DStarRecPart for read (test only, dstarrec.go)
	OpSubscribe     = "subscribe"            // the connection then streams Event lines
)

// Server serves the control API on a Unix socket.
type Server struct {
	e       *Engine
	log     *slog.Logger
	allow   func(uid int) bool
	display DisplayControl
}

// DisplayControl is the running display (a *display.Runner): its status and
// the test pattern.
type DisplayControl interface {
	Status() display.Status
	Test() error
}

// ServerOptions configures a Server.
type ServerOptions struct {
	// Allow decides which peer uids may connect (default: root and our
	// own uid; the socket's mode and group do the rest).
	Allow func(uid int) bool
	Log   *slog.Logger
	// Display is the node's display, if it runs one. Without it the status
	// follows the saved settings and the test pattern is refused.
	Display DisplayControl
}

// NewServer returns a control server for e.
func NewServer(e *Engine, o ServerOptions) *Server {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Allow == nil {
		me := os.Getuid()
		o.Allow = func(uid int) bool { return uid == 0 || uid == me }
	}
	return &Server{e: e, log: o.Log, allow: o.Allow, display: o.Display}
}

// Listen creates the Unix socket at path with mode 0660, replacing a stale
// one.
func Listen(path string) (net.Listener, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("control socket: %w", err)
	}
	if fi, err := os.Lstat(path); err == nil && fi.Mode()&os.ModeSocket != 0 {
		_ = os.Remove(path)
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, fmt.Errorf("control socket: %w", err)
	}
	if err := os.Chmod(path, 0o660); err != nil {
		ln.Close()
		return nil, fmt.Errorf("control socket: %w", err)
	}
	return ln, nil
}

// Serve accepts connections on ln until ctx ends.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	go func() { <-ctx.Done(); ln.Close() }()
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		c, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			return fmt.Errorf("control socket: %w", err)
		}
		uid, err := peerUID(c)
		if err != nil || !s.allow(uid) {
			s.log.Warn("control: refused a connection", "uid", uid, "err", err)
			c.Close()
			continue
		}
		wg.Add(1)
		go func() { defer wg.Done(); s.conn(ctx, c) }()
	}
}

type lineWriter struct {
	mu sync.Mutex
	c  net.Conn
}

func (w *lineWriter) send(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	w.mu.Lock()
	defer w.mu.Unlock()
	_ = w.c.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_, err = w.c.Write(b)
	return err
}

func (s *Server) conn(ctx context.Context, c net.Conn) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() { <-ctx.Done(); c.Close() }()
	sc := bufio.NewScanner(c)
	sc.Buffer(make([]byte, 64<<10), MaxRequest)
	w := &lineWriter{c: c}
	for sc.Scan() {
		var req Request
		if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
			_ = w.send(Response{Error: "bad request: " + err.Error()})
			continue
		}
		if req.Op == OpSubscribe {
			s.subscribe(ctx, w, req)
			return
		}
		if err := w.send(s.Do(ctx, req)); err != nil {
			return
		}
	}
}

func (s *Server) subscribe(ctx context.Context, w *lineWriter, req Request) {
	evs, stop := s.e.Subscribe()
	defer stop()
	if err := w.send(Response{ID: req.ID, OK: true, Data: s.e.Status()}); err != nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-evs:
			if err := w.send(struct {
				Event Event `json:"event"`
			}{ev}); err != nil {
				return
			}
		}
	}
}

func args(raw json.RawMessage, v any) error {
	if len(raw) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("bad arguments: %w", err)
	}
	return nil
}

// Do runs one request. It is the whole control API, without the socket.
func (s *Server) Do(ctx context.Context, req Request) Response {
	data, err := s.do(ctx, req)
	if err != nil {
		r := Response{ID: req.ID, Error: err.Error()}
		if errors.Is(err, ErrOtherSlot) {
			r.Code = CodeOtherSlot
		}
		return r
	}
	return Response{ID: req.ID, OK: true, Data: data}
}

func (s *Server) do(ctx context.Context, req Request) (any, error) {
	e := s.e
	switch req.Op {
	case OpStatus:
		return e.Status(), nil
	case OpModes:
		return e.Modes(), nil
	case OpConfig:
		c := e.Config()
		one := c.Station.OneMode() // the board default filled in, for the settings page
		c.Station.SingleMode = &one
		return c.Station, nil
	case OpSaveStation:
		var a struct {
			Station Station `json:"station"`
		}
		if err := args(req.Args, &a); err != nil {
			return nil, err
		}
		if err := e.SaveStation(a.Station); err != nil {
			return nil, err
		}
		return e.Status(), nil
	case OpDialPlan:
		return e.DialPlanInfo(), nil
	case OpSaveDialPlan:
		var a struct {
			Plan mode.DialPlan `json:"plan"`
		}
		if err := args(req.Args, &a); err != nil {
			return nil, err
		}
		if err := e.SaveDialPlan(a.Plan); err != nil {
			return nil, err
		}
		return e.DialPlanInfo(), nil
	case OpSaveMode:
		var a struct {
			Mode     string        `json:"mode"`
			Settings mode.Settings `json:"settings"`
		}
		if err := args(req.Args, &a); err != nil {
			return nil, err
		}
		if err := e.SaveMode(a.Mode, a.Settings); err != nil {
			return nil, err
		}
		return e.Modes(), nil
	case OpDeleteMode:
		var a struct {
			Mode string `json:"mode"`
		}
		if err := args(req.Args, &a); err != nil {
			return nil, err
		}
		return nil, e.DeleteMode(ctx, a.Mode)
	case OpStopBG:
		var a struct {
			Mode string `json:"mode"`
		}
		if err := args(req.Args, &a); err != nil {
			return nil, err
		}
		e.StopBackground(a.Mode)
		return e.Status(), nil
	case OpSelect:
		var a struct {
			Mode     string       `json:"mode"`
			Target   *mode.Target `json:"target"`
			Announce bool         `json:"announce"` // say the new mode's name (a schedule's switch); missing: no
			Slot     int          `json:"slot"`     // Split: the timeslot (1 or 2); missing: the mode's own, else TS2
		}
		if err := args(req.Args, &a); err != nil {
			return nil, err
		}
		sel := e.Select
		switch {
		case a.Slot != 0 && a.Announce:
			sel = func(ctx context.Context, n string, t *mode.Target) error {
				return e.SelectSlotAnnounced(ctx, a.Slot, n, t)
			}
		case a.Slot != 0:
			sel = func(ctx context.Context, n string, t *mode.Target) error { return e.SelectSlot(ctx, a.Slot, n, t) }
		case a.Announce:
			sel = e.SelectAnnounced
		}
		if err := sel(ctx, a.Mode, a.Target); err != nil {
			return nil, err
		}
		return e.Status(), nil
	case OpConnect:
		var a struct {
			Target mode.Target `json:"target"`
			Slot   int         `json:"slot"` // Split: the timeslot (1 or 2)
		}
		if err := args(req.Args, &a); err != nil {
			return nil, err
		}
		if err := e.ConnectSlot(ctx, a.Slot, a.Target); err != nil {
			return nil, err
		}
		return e.Status(), nil
	case OpDisconnect:
		var a struct {
			Slot     int  `json:"slot"`
			Announce bool `json:"announce"` // say "unlinked" (a schedule's unlink); missing: no
		}
		if err := args(req.Args, &a); err != nil {
			return nil, err
		}
		disc := e.DisconnectSlotNote
		if a.Announce {
			disc = e.DisconnectAnnounced
		}
		note, err := disc(ctx, a.Slot)
		if err != nil {
			return nil, err
		}
		st := e.Status()
		st.Notice = note
		return st, nil
	case OpLastHeard:
		var a struct {
			Limit int `json:"limit"`
		}
		if err := args(req.Args, &a); err != nil {
			return nil, err
		}
		return e.Heard(a.Limit), nil
	case OpNowCalling:
		return e.NowCalling(), nil
	case OpRadioLevels:
		return e.Levels(), nil
	case OpInputLevel:
		return e.InputLevel(), nil
	case OpVocoderFree:
		e.ReleaseVocoder()
		return e.Status(), nil
	case OpHatForget:
		h := e.HatForget()
		if h == nil {
			return nil, errors.New("this node has no MMDVM hat")
		}
		return *h, nil
	case OpHatSample:
		var a struct {
			Action string `json:"action"`
		}
		if err := args(req.Args, &a); err != nil {
			return nil, err
		}
		if e.hatLvl == nil {
			return nil, errors.New("this node has no MMDVM hat")
		}
		var h *HatLevel
		var err error
		switch a.Action {
		case "play", "":
			h, err = e.HatSample()
		case "stop":
			h, err = e.HatSampleStop()
		default:
			return nil, fmt.Errorf("unknown sample action %q", a.Action)
		}
		if err != nil {
			return nil, err
		}
		return *h, nil
	case OpRadioTune:
		var a struct {
			RxVolume *float64 `json:"rxVolume"`
			TxVolume *float64 `json:"txVolume"`
			RxBoost  *bool    `json:"rxBoost"`
		}
		if err := args(req.Args, &a); err != nil {
			return nil, err
		}
		if err := e.Tune(a.RxVolume, a.TxVolume, a.RxBoost); err != nil {
			return nil, err
		}
		return e.Levels(), nil
	case OpRadioInfo:
		return e.RadioInfo(), nil
	case OpBMCard:
		return e.BMCard(ctx), nil
	case OpBMAction:
		var a struct {
			Action string `json:"action"`
			Slot   int    `json:"slot"`
			Group  int    `json:"group"`
		}
		if err := args(req.Args, &a); err != nil {
			return nil, err
		}
		return bmResult(e.BMAction(ctx, a.Action, a.Slot, a.Group))
	case OpTGIFCard:
		var a struct {
			Refresh bool `json:"refresh"`
		}
		if len(req.Args) > 0 {
			if err := args(req.Args, &a); err != nil {
				return nil, err
			}
		}
		return e.TGIFCard(ctx, a.Refresh), nil
	case OpTGIFAction:
		var a struct {
			Action string `json:"action"`
			Slot   int    `json:"slot"`
			Group  int    `json:"group"`
		}
		if err := args(req.Args, &a); err != nil {
			return nil, err
		}
		st, err := e.TGIFAction(ctx, a.Action, a.Slot, a.Group)
		if err != nil {
			return nil, err
		}
		return st, nil
	case OpDMRStatic:
		var a struct {
			Action string `json:"action"`
			Slot   int    `json:"slot"`
			Group  int    `json:"group"`
			Mode   string `json:"mode"`
		}
		if err := args(req.Args, &a); err != nil {
			return nil, err
		}
		if a.Mode == "" {
			a.Mode = mode.DMR
		}
		return e.DMRStaticOn(ctx, a.Mode, a.Action, a.Slot, a.Group)
	case OpAddConnection:
		var a struct {
			Preset string `json:"preset"`
			Name   string `json:"name"`
		}
		if err := args(req.Args, &a); err != nil {
			return nil, err
		}
		return e.AddConnection(a.Preset, a.Name)
	case OpRenameConn:
		var a struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}
		if err := args(req.Args, &a); err != nil {
			return nil, err
		}
		return e.RenameConnection(a.ID, a.Name)
	case OpDeleteConn:
		var a struct {
			ID string `json:"id"`
		}
		if err := args(req.Args, &a); err != nil {
			return nil, err
		}
		return nil, e.DeleteConnection(ctx, a.ID)
	case OpBMKey:
		var a struct {
			Key   string `json:"key"`
			Clear bool   `json:"clear"`
		}
		if err := args(req.Args, &a); err != nil {
			return nil, err
		}
		return bmResult(e.BMSetKey(ctx, a.Key, a.Clear))
	case OpModemStatus:
		return e.ModemInfo(), nil
	case OpDisplayStatus:
		return s.displayStatus(), nil
	case OpDisplayTest:
		if s.display == nil {
			return nil, errors.New("this node has no display support running")
		}
		if err := s.display.Test(); err != nil {
			return nil, err
		}
		return s.displayStatus(), nil
	case OpModemReset:
		if err := e.ResetModem(); err != nil {
			return nil, err
		}
		return e.ModemInfo(), nil
	case OpRXTune:
		var a struct {
			Action   string `json:"action"`
			OffsetHz *int   `json:"offsetHz"`
		}
		if err := args(req.Args, &a); err != nil {
			return nil, err
		}
		var err error
		switch a.Action {
		case "status", "":
		case "start":
			err = e.StartRXTune()
		case "save":
			if a.OffsetHz == nil {
				return nil, errors.New("save needs offsetHz")
			}
			err = e.SaveRXTune(*a.OffsetHz)
		case "discard":
			err = e.EndRXTune()
		case "again":
			err = e.AgainRXTune()
		default:
			return nil, fmt.Errorf("unknown rx_tune action %q", a.Action)
		}
		if err != nil {
			return nil, err
		}
		return e.RXTune(), nil
	case OpTuningDismiss:
		if err := e.DismissTuning(); err != nil {
			return nil, err
		}
		return e.Status(), nil
	case OpTune:
		var a struct {
			Action string     `json:"action"`
			Step   TuneAction `json:"step"`
		}
		if err := args(req.Args, &a); err != nil {
			return nil, err
		}
		switch a.Action {
		case "status", "":
			return e.TuneStatus(), nil
		case "start":
			return e.TuneStart()
		case "cancel":
			return e.TuneCancel(), nil
		case "apply":
			return e.TuneApply()
		case "step":
			return e.TuneStep(a.Step)
		}
		return nil, fmt.Errorf("unknown tune action %q", a.Action)
	case OpAutosetStat:
		return e.AutosetStatus(), nil
	case OpAutosetRx:
		var a struct {
			Cancel bool `json:"cancel"`
		}
		if err := args(req.Args, &a); err != nil {
			return nil, err
		}
		if a.Cancel {
			return e.AutosetCancel(), nil
		}
		return e.AutosetRx()
	case OpTestTone:
		var a struct {
			Seconds float64 `json:"seconds"`
			Stop    bool    `json:"stop"`
		}
		if err := args(req.Args, &a); err != nil {
			return nil, err
		}
		if a.Stop {
			e.StopTestTone()
			return e.Status(), nil
		}
		if math.IsNaN(a.Seconds) || a.Seconds < 0 || a.Seconds > MaxTestTone.Seconds() {
			return nil, ErrToneLength
		}
		if err := e.TestTone(time.Duration(a.Seconds * float64(time.Second))); err != nil {
			return nil, err
		}
		return e.Status(), nil
	case OpRadioProg:
		if err := e.ProgramRadio(); err != nil {
			return nil, err
		}
		return e.Status(), nil
	case OpK4H818Read:
		return e.ReadK4H818()
	case OpDirSearch:
		var a struct {
			Mode  string `json:"mode"`
			Q     string `json:"q"`
			Limit int    `json:"limit"`
		}
		if err := args(req.Args, &a); err != nil {
			return nil, err
		}
		if a.Limit <= 0 || a.Limit > MaxDirResults {
			a.Limit = MaxDirResults
		}
		return e.SearchDirectory(ctx, a.Mode, a.Q, a.Limit)
	case OpVoiceRec:
		return e.voiceRecOp(req.Args)
	case OpDStarRec:
		return e.dstarRecOp(req.Args)
	case OpReload:
		if err := e.Reload(ctx); err != nil {
			return nil, err
		}
		return e.Status(), nil
	case "":
		return nil, errors.New("no op")
	}
	return nil, fmt.Errorf("unknown op %q", req.Op)
}

// displayStatus is the display's state: the runner's, or, without one, what
// the saved settings say.
func (s *Server) displayStatus() display.Status {
	if s.display != nil {
		return s.display.Status()
	}
	c := s.e.Config().Station.Display.Resolved()
	if c.Type == display.TypeNextion {
		return display.Status{
			Type: c.Type, Enabled: c.Enabled, Port: c.Nextion.Port, Baud: c.Nextion.Baud, Layout: c.Nextion.Layout,
		}
	}
	return display.Status{
		Type: display.TypeOLED, Enabled: c.Enabled, Controller: c.Controller, Bus: c.Bus,
		Address: fmt.Sprintf("0x%02x", c.Address),
	}
}

// bmResult adapts a BrandMeister call to a control reply.
func bmResult(st BMState, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return st, nil
}
