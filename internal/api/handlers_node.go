package api

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/w1jar/nodespot/internal/hostlists"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/dv"
	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/nodelist"
	"github.com/w1jar/nodespot/internal/store"
)

// The node (docs/NATIVE_NODE.md): its status, its modes and their
// settings, the station settings, the one link of the active mode, the last
// heard list and the radio. Everything goes to the node's control socket;
// the status is served from the copy node_watch.go keeps.

var reModeName = regexp.MustCompile(`^[a-z0-9][a-z0-9_:-]{0,31}$`)

func (s *Server) nodeRoutes() {
	m := s.mux
	m.HandleFunc("GET /api/node", s.authed(s.handleNodeGet))
	m.HandleFunc("POST /api/node/reload", s.authed(s.handleNodeReload))
	m.HandleFunc("GET /api/modes", s.authed(s.handleModesGet))
	m.HandleFunc("PUT /api/modes/{mode}", s.authed(s.handleModePut))
	m.HandleFunc("DELETE /api/modes/{mode}", s.authed(s.handleModeDelete))
	m.HandleFunc("GET /api/station", s.authed(s.handleStationGet))
	m.HandleFunc("PUT /api/station", s.authed(s.handleStationPut))
	m.HandleFunc("GET /api/dialplan", s.authed(s.handleDialPlanGet))
	m.HandleFunc("PUT /api/dialplan", s.authed(s.handleDialPlanPut))
	m.HandleFunc("POST /api/select", s.authed(s.handleSelect))
	m.HandleFunc("POST /api/connect", s.authed(s.handleConnect))
	m.HandleFunc("POST /api/disconnect", s.authed(s.handleDisconnect))
	m.HandleFunc("GET /api/heard", s.authed(s.handleHeard))
	m.HandleFunc("GET /api/radio", s.authed(s.handleRadioGet))
	m.HandleFunc("GET /api/radio/input", s.authed(s.handleRadioInput))
	m.HandleFunc("POST /api/radio/hat/leveler/forget", s.authed(s.handleHatForget))
	m.HandleFunc("POST /api/radio/hat/sample", s.authed(s.handleHatSamplePlay))
	m.HandleFunc("DELETE /api/radio/hat/sample", s.authed(s.handleHatSampleStop))
	m.HandleFunc("PUT /api/radio", s.authed(s.handleRadioPut))
	m.HandleFunc("GET /api/radio/info", s.authed(s.handleRadioInfo))
	m.HandleFunc("POST /api/radio/program", s.authed(s.handleRadioProgram))
	m.HandleFunc("GET /api/radio/autoset", s.authed(s.handleAutosetGet))
	m.HandleFunc("POST /api/radio/autoset", s.authed(s.handleAutosetStart))
	m.HandleFunc("DELETE /api/radio/autoset", s.authed(s.handleAutosetCancel))
	s.dstarRecRoutes()
	m.HandleFunc("GET /api/radio/tune", s.authed(s.handleTuneGet))
	m.HandleFunc("POST /api/radio/tune", s.authed(s.handleTuneStart))
	m.HandleFunc("DELETE /api/radio/tune", s.authed(s.handleTuneCancel))
	m.HandleFunc("POST /api/radio/tune/step", s.authed(s.handleTuneStep))
	m.HandleFunc("POST /api/radio/tune/apply", s.authed(s.handleTuneApply))
	s.modemRoutes()
	s.bmRoutes()
	s.tgifRoutes()
	s.dmrRoutes()
	s.connectionRoutes()
	s.displayRoutes()
	m.HandleFunc("POST /api/radio/tuning/dismiss", s.authed(s.handleTuningDismiss))
	m.HandleFunc("POST /api/radio/tone", s.authed(s.handleTestTone))
	m.HandleFunc("DELETE /api/radio/tone", s.authed(s.handleTestToneStop))
	m.HandleFunc("GET /api/hostlists", s.authed(s.handleHostLists))
	m.HandleFunc("GET /api/hostlists/status", s.authed(s.handleHostListsStatus))
	m.HandleFunc("GET /api/ipsc3", s.authed(s.handleIPSC3))
	m.HandleFunc("POST /api/hostlists/refresh", s.authed(s.handleHostListsRefresh))
}

// nodeCtx bounds one node call made for a request.
func nodeCtx(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), 20*time.Second)
}

// nodeReady answers 503 when there is no node client.
func (s *Server) nodeReady(w http.ResponseWriter) bool {
	if s.d.Node == nil {
		writeErr(w, http.StatusServiceUnavailable, "node_unavailable", "the node is not available")
		return false
	}
	return true
}

// nodeErr answers a failed node call: 503 when the node cannot be reached,
// 409 with the node's own message when it refused, 502 otherwise.
func (s *Server) nodeErr(w http.ResponseWriter, err error) {
	var re *node.RemoteError
	switch {
	case errors.Is(err, node.ErrOtherSlot) && errors.As(err, &re):
		writeErr(w, http.StatusConflict, node.CodeOtherSlot, re.Msg)
	case errors.As(err, &re):
		writeErr(w, http.StatusConflict, "node_refused", re.Msg)
	case errors.Is(err, node.ErrUnavailable), errors.Is(err, errNoNode),
		errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		writeErr(w, http.StatusServiceUnavailable, "node_unavailable", "the node is not running")
	default:
		s.d.Logger.Printf("node: %v", err)
		writeErr(w, http.StatusBadGateway, "node_error", "the node sent a reply that could not be read")
	}
}

// handleNodeGet serves the cached status.
func (s *Server) handleNodeGet(w http.ResponseWriter, _ *http.Request, _ store.User) {
	writeJSON(w, 200, s.nodeJSON())
}

func (s *Server) handleNodeReload(w http.ResponseWriter, r *http.Request, u store.User) {
	if !s.nodeReady(w) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	st, err := s.d.Node.Reload(ctx)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	s.audit(u, "node.reload", nil)
	s.adopt(st)
	s.refreshModes(r.Context())
	writeJSON(w, 200, s.nodeJSON())
}

// handleModesGet lists the modes with their settings.
func (s *Server) handleModesGet(w http.ResponseWriter, r *http.Request, _ store.User) {
	if !s.nodeReady(w) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	l, err := s.d.Node.Modes(ctx)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	s.nw.setModes(l)
	writeJSON(w, 200, s.modesJSON(l))
}

func (s *Server) modesJSON(l []node.ModeInfo) []node.ModeInfo {
	if l == nil {
		l = []node.ModeInfo{}
	}
	out := make([]node.ModeInfo, len(l))
	for i, m := range l {
		m.Status = s.enrichStatus(m.Status)
		out[i] = m
	}
	return out
}

func (s *Server) pathMode(w http.ResponseWriter, r *http.Request) (string, bool) {
	m := strings.ToLower(r.PathValue("mode"))
	if !reModeName.MatchString(m) {
		writeErr(w, 400, "bad_mode", "invalid mode name")
		return "", false
	}
	return m, true
}

// handleModePut merges the body (mode.Settings: values, favorites,
// reflectors) into a mode's saved settings. A blank or absent secret keeps
// the saved one; secrets are never sent back.
func (s *Server) handleModePut(w http.ResponseWriter, r *http.Request, u store.User) {
	m, ok := s.pathMode(w, r)
	if !ok || !s.nodeReady(w) {
		return
	}
	var in mode.Settings
	if !decode(w, r, &in, false) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	l, err := s.d.Node.SaveMode(ctx, m, in)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	keys := make([]string, 0, len(in.Values))
	for k := range in.Values {
		keys = append(keys, k)
	}
	s.audit(u, "mode.save", map[string]any{"mode": m, "keys": keys})
	s.nw.setModes(l)
	s.nodeChanged()
	writeJSON(w, 200, s.modesJSON(l))
}

func (s *Server) handleModeDelete(w http.ResponseWriter, r *http.Request, u store.User) {
	m, ok := s.pathMode(w, r)
	if !ok || !s.nodeReady(w) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	if err := s.d.Node.DeleteMode(ctx, m); err != nil {
		s.nodeErr(w, err)
		return
	}
	s.audit(u, "mode.delete", map[string]any{"mode": m})
	s.refreshModes(r.Context())
	s.nodeChanged()
	noContent(w)
}

func (s *Server) handleStationGet(w http.ResponseWriter, r *http.Request, _ store.User) {
	if !s.nodeReady(w) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	st, err := s.d.Node.Station(ctx)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	writeJSON(w, 200, st)
}

// handleStationPut replaces the station settings (callsign, radio, ID,
// advanced); the active selection is the node's own. It answers the new
// node status.
func (s *Server) handleStationPut(w http.ResponseWriter, r *http.Request, u store.User) {
	if !s.nodeReady(w) {
		return
	}
	var in node.Station
	if !decode(w, r, &in, false) {
		return
	}
	in.Callsign = strings.ToUpper(strings.TrimSpace(in.Callsign))
	// A save can program a K4H818, which can take longer than nodeCtx.
	ctx, cancel := context.WithTimeout(r.Context(), k4h818Timeout)
	defer cancel()
	st, err := s.d.Node.SaveStation(ctx, in)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	s.audit(u, "station.save", map[string]any{"callsign": in.Callsign})
	s.adopt(st)
	writeJSON(w, 200, s.nodeJSON())
}

// targetInput is the target of POST /api/select and /api/connect: an ID
// (node number, talkgroup, reflector) and, for modes that need one, an
// address. A missing address is filled from the host lists.
type targetInput struct {
	Target  string `json:"target"`
	Name    string `json:"name"`
	Host    string `json:"host"`
	Port    int    `json:"port"`
	Slot    int    `json:"slot"`
	Private bool   `json:"private"`
}

// listEmptyMsg is the text of the hostlist_empty refusal (409).
func listEmptyMsg(m string) string {
	if m == hostlists.ModeDStar {
		m = "D-Star"
	}
	return fmt.Sprintf("The %s list hasn't downloaded yet; trying now. Try again in a moment.", strings.ToUpper(m))
}

// listMissing reports whether a connect to value in mode m needs a host list
// that has no entries. It then starts a background download (not a manual
// refresh; a no-op while one runs). A literal YSF host:port needs no list.
func (s *Server) listMissing(m, value string) bool {
	l := hostlists.ListOf(m, value)
	if s.d.HostLists == nil || l == "" || m == "dmr" {
		return false
	}
	if _, ok := s.d.HostLists.Resolve(m, value); ok {
		return false
	}
	return s.d.HostLists.RefreshIfMissing(l)
}

// writeTargetErr answers a target() failure: 409 hostlist_empty when the
// message is listEmptyMsg for m, else 400 bad_target.
func writeTargetErr(w http.ResponseWriter, m, msg string) {
	if msg == listEmptyMsg(m) {
		writeErr(w, http.StatusConflict, "hostlist_empty", msg)
		return
	}
	writeErr(w, 400, "bad_target", msg)
}

func (s *Server) target(m string, in targetInput) (mode.Target, string) {
	id, ok := cleanText(in.Target, maxTarget)
	if !ok || id == "" {
		return mode.Target{}, "target must be 1 to 64 characters without control characters"
	}
	host, ok := cleanText(in.Host, 253)
	if !ok || strings.ContainsAny(host, " /") {
		return mode.Target{}, "host is not a host name"
	}
	if in.Port < 0 || in.Port > 65535 {
		return mode.Target{}, "port must be 1 to 65535"
	}
	if in.Slot < 0 || in.Slot > 2 {
		return mode.Target{}, "slot must be 1 or 2"
	}
	if m == mode.YSF {
		id = mode.JoinDGID(mode.SplitDGID(id)) // "12345#07" is "12345#7"
	}
	name, _ := cleanText(in.Name, maxLabel)
	t := mode.Target{ID: id, Name: name, Host: host, Port: in.Port, Slot: in.Slot, Private: in.Private}
	if t.Host == "" {
		if s.listMissing(m, id) {
			return mode.Target{}, listEmptyMsg(m)
		}
		r := s.resolveTarget(m, id)
		t.ID, t.Host, t.Port = r.ID, r.Host, r.Port
		if t.Name == "" {
			t.Name = r.Name
		}
	}
	return t, ""
}

// resolveTarget turns a picked value into a target, with the reflector's
// address and name from the host lists when they know it.
func (s *Server) resolveTarget(m, value string) mode.Target {
	t := mode.Target{ID: value}
	if s.d.HostLists == nil || hostlists.ListOf(m, value) == "" {
		return t
	}
	if r, ok := s.d.HostLists.Resolve(m, value); ok {
		if r.Room != "" {
			t.ID = r.Room
		}
		t.Name, t.Host, t.Port = r.Name, r.Host, r.Port
	}
	return t
}

// handleSelect makes a mode the active one, optionally connecting it:
// {mode, target?, host?, port?, slot?, private?}. mode "" makes the node
// idle. It answers the node status.
func (s *Server) handleSelect(w http.ResponseWriter, r *http.Request, u store.User) {
	if !s.nodeReady(w) {
		return
	}
	var in struct {
		Mode string `json:"mode"`
		targetInput
	}
	if !decode(w, r, &in, false) {
		return
	}
	m := strings.ToLower(strings.TrimSpace(in.Mode))
	if m != "" && !reModeName.MatchString(m) {
		writeErr(w, 400, "bad_mode", "invalid mode name")
		return
	}
	// In Split the slot is the radio slot (and so picks the mode's place); the
	// target itself never carries one. In Duplex it is the talkgroup slot.
	cur, _ := s.nw.status()
	split := cur.Split
	radio := 0
	if split {
		if in.Slot < 0 || in.Slot > 2 {
			writeErr(w, 400, "bad_request", "slot must be 1 or 2")
			return
		}
		radio, in.targetInput.Slot = in.Slot, 0
		if m == mode.Beacon && radio == 1 {
			writeErr(w, 400, "beacon_slot", node.ErrBeaconSlot.Error())
			return
		}
	}
	var t *mode.Target
	if strings.TrimSpace(in.Target) != "" {
		if m == "" {
			writeErr(w, 400, "bad_request", "a target needs a mode")
			return
		}
		tt, msg := s.target(m, in.targetInput)
		if msg != "" {
			writeTargetErr(w, m, msg)
			return
		}
		t = &tt
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	var st node.Status
	var err error
	if split {
		st, err = s.d.Node.SelectSlot(ctx, radio, m, t)
	} else {
		st, err = s.d.Node.Select(ctx, m, t)
	}
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	detail := map[string]any{"mode": m}
	if split && radio != 0 {
		detail["slot"] = radio
	}
	if t != nil {
		detail["target"] = t.ID
	}
	s.audit(u, "node.select", detail)
	s.adopt(st)
	if split && m != "" {
		radio = splitSlotFor(st, m, radio)
	}
	s.manualSchedules(m, radio, "select by "+u.Username)
	writeJSON(w, 200, s.nodeJSON())
}

// handleConnect links the active mode to a target.
func (s *Server) handleConnect(w http.ResponseWriter, r *http.Request, u store.User) {
	if !s.nodeReady(w) {
		return
	}
	var in targetInput
	if !decode(w, r, &in, false) {
		return
	}
	cur, _ := s.nw.status()
	active, radio := cur.Active, 0
	if cur.Split {
		// Split: the slot is the radio slot, and the mode on it is the one to
		// connect; the target carries no slot.
		if in.Slot < 0 || in.Slot > 2 {
			writeErr(w, 400, "bad_request", "slot must be 1 or 2")
			return
		}
		radio, in.Slot = in.Slot, 0
		active = splitHost(cur, radio)
	}
	t, msg := s.target(active, in)
	if msg != "" {
		writeTargetErr(w, active, msg)
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	var st node.Status
	var err error
	if cur.Split {
		st, err = s.d.Node.ConnectSlot(ctx, radio, t)
	} else {
		st, err = s.d.Node.Connect(ctx, t)
	}
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	s.audit(u, "node.connect", map[string]any{"mode": active, "target": t.ID})
	s.adopt(st)
	if cur.Split {
		radio = splitSlotFor(st, active, radio)
	}
	s.manualSchedules(active, radio, "connect by "+u.Username)
	writeJSON(w, 200, s.nodeJSON())
}

// handleDisconnect drops the active mode's link (the mode stays active).
// An optional body {"slot": 1|2} drops one slot's talkgroup only, on a DMR
// mode with a talkgroup per slot; no body, or slot 0, drops every link.
func (s *Server) handleDisconnect(w http.ResponseWriter, r *http.Request, u store.User) {
	if !s.nodeReady(w) {
		return
	}
	var in struct {
		Slot int `json:"slot"`
	}
	if !decode(w, r, &in, true) {
		return
	}
	if in.Slot < 0 || in.Slot > 2 {
		writeErr(w, http.StatusBadRequest, "bad_request", "slot must be 1 or 2 (0 or none: every slot)")
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	st, err := s.d.Node.DisconnectSlot(ctx, in.Slot)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	detail := map[string]any{"mode": st.Active}
	if in.Slot != 0 {
		detail["slot"] = in.Slot
	}
	notice := st.Notice
	if notice != "" {
		detail["notice"] = notice
	}
	st.Notice = "" // a one-time remark, not node state
	s.audit(u, "node.disconnect", detail)
	s.adopt(st)
	switch {
	case st.Split && in.Slot != 0:
		s.manualSchedules(splitHost(st, in.Slot), in.Slot, "disconnect by "+u.Username)
	case st.Split:
		for _, ss := range st.Slots {
			if ss.Active != "" {
				s.manualSchedules(ss.Active, ss.Slot, "disconnect by "+u.Username)
			}
		}
	default:
		s.manualSchedules(st.Active, 0, "disconnect by "+u.Username)
	}
	out := s.nodeJSON()
	out.Notice = notice
	writeJSON(w, 200, out)
}

// handleHeard serves the node's last heard list across modes, newest first
// (?limit=, default 50, at most 500).
func (s *Server) handleHeard(w http.ResponseWriter, r *http.Request, _ store.User) {
	if !s.nodeReady(w) {
		return
	}
	limit := 50
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 500 {
			writeErr(w, 400, "bad_request", "limit must be 1 to 500")
			return
		}
		limit = n
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	l, err := s.d.Node.LastHeard(ctx, limit)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	if l == nil {
		l = []mode.Heard{}
	}
	s.enrichHeard(l)
	writeJSON(w, 200, l)
}

func (s *Server) handleRadioGet(w http.ResponseWriter, r *http.Request, _ store.User) {
	if !s.nodeReady(w) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	l, err := s.d.Node.RadioLevels(ctx)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	writeJSON(w, 200, l)
}

// handleRadioInput answers the radio's live receive level, {peakDb, rmsDb,
// cos} over the last 100 ms. It is small and cheap for the Radio tune page
// to poll a few times a second. (The same level is in GET /api/node as
// radio.level, as fresh as that status.)
func (s *Server) handleRadioInput(w http.ResponseWriter, r *http.Request, _ store.User) {
	if !s.nodeReady(w) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	l, err := s.d.Node.InputLevel(ctx)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	writeJSON(w, 200, l)
}

// handleHatForget empties the DMR leveler's station memory and answers the
// radio level check's new state ({memoryStations: 0, ...}).
func (s *Server) handleHatForget(w http.ResponseWriter, r *http.Request, u store.User) {
	if !s.nodeReady(w) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	h, err := s.d.Node.HatForget(ctx)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	s.audit(u, "radio.hat.leveler.forget", nil)
	writeJSON(w, 200, h)
}

// handleHatSamplePlay plays the hat leveler's sample on the radio, at the
// saved target loudness and Radio volume, and answers the radio level check's
// state. A refusal (no vocoder, transmit off, slot busy) is 409 node_refused.
func (s *Server) handleHatSamplePlay(w http.ResponseWriter, r *http.Request, u store.User) {
	s.hatSample(w, r, u, false)
}

// handleHatSampleStop stops the sample.
func (s *Server) handleHatSampleStop(w http.ResponseWriter, r *http.Request, u store.User) {
	s.hatSample(w, r, u, true)
}

func (s *Server) hatSample(w http.ResponseWriter, r *http.Request, u store.User, stop bool) {
	if !s.nodeReady(w) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	h, err := s.d.Node.HatSample(ctx, stop)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	if !stop {
		s.audit(u, "radio.hat.sample", nil)
	}
	writeJSON(w, 200, h)
}

// handleRadioPut sets the sound chip's levels {rxVolume, txVolume} (0 to 1)
// and receive boost {rxBoost} (an absent one is kept); the node saves them.
func (s *Server) handleRadioPut(w http.ResponseWriter, r *http.Request, u store.User) {
	if !s.nodeReady(w) {
		return
	}
	var in struct {
		RxVolume *float64 `json:"rxVolume"`
		TxVolume *float64 `json:"txVolume"`
		RxBoost  *bool    `json:"rxBoost"`
	}
	if !decode(w, r, &in, false) {
		return
	}
	for _, v := range []*float64{in.RxVolume, in.TxVolume} {
		if v != nil && (*v < 0 || *v > 1) {
			writeErr(w, 400, "bad_request", "levels must be 0 to 1")
			return
		}
	}
	if in.RxVolume == nil && in.TxVolume == nil && in.RxBoost == nil {
		writeErr(w, 400, "bad_request", "set rxVolume, txVolume or rxBoost")
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	l, err := s.d.Node.RadioTune(ctx, in.RxVolume, in.TxVolume, in.RxBoost)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	s.audit(u, "radio.tune", map[string]any{"rxVolume": in.RxVolume, "txVolume": in.TxVolume, "rxBoost": in.RxBoost})
	writeJSON(w, 200, l)
}

// handleRadioInfo describes the radio interface: the detected chip and USB
// id, the settings in use, the configured preset and the presets to pick.
func (s *Server) handleRadioInfo(w http.ResponseWriter, r *http.Request, _ store.User) {
	if !s.nodeReady(w) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	d, err := s.d.Node.RadioInfo(ctx)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	writeJSON(w, 200, d)
}

// handleRadioProgram writes the saved channel (station radio settings) to
// the SA818, or the saved K4H818 settings to a K4H818.
func (s *Server) handleRadioProgram(w http.ResponseWriter, r *http.Request, u store.User) {
	if !s.nodeReady(w) {
		return
	}
	// A K4H818 session can take longer than other node calls.
	ctx, cancel := context.WithTimeout(r.Context(), k4h818Timeout)
	defer cancel()
	st, err := s.d.Node.RadioProgram(ctx)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	s.audit(u, "radio.program", nil)
	s.adopt(st)
	writeJSON(w, 200, s.nodeJSON())
}

// handleTuningDismiss dismisses the "tune your audio" reminder for the radio
// interface in use (it comes back if the hardware changes) and answers the
// node status.
func (s *Server) handleTuningDismiss(w http.ResponseWriter, r *http.Request, u store.User) {
	if !s.nodeReady(w) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	st, err := s.d.Node.RadioTuningDismiss(ctx)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	s.audit(u, "radio.tuning.dismiss", nil)
	s.adopt(st)
	writeJSON(w, 200, s.nodeJSON())
}

// handleAutosetGet answers the state of the receive auto-set.
func (s *Server) handleAutosetGet(w http.ResponseWriter, r *http.Request, _ store.User) {
	if !s.nodeReady(w) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	st, err := s.d.Node.AutosetStatus(ctx)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	writeJSON(w, 200, st)
}

// handleAutosetStart starts the receive auto-set and answers its state
// ({state:"waiting"}); the page polls GET until it is done or failed. The
// node refuses (409) with no radio, a sound chip without a receive level
// control, or a run already going.
func (s *Server) handleAutosetStart(w http.ResponseWriter, r *http.Request, u store.User) {
	if !s.nodeReady(w) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	st, err := s.d.Node.AutosetRx(ctx, false)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	s.audit(u, "radio.autoset", nil)
	writeJSON(w, 200, st)
}

// handleAutosetCancel stops a running receive auto-set (none is not an error).
func (s *Server) handleAutosetCancel(w http.ResponseWriter, r *http.Request, _ store.User) {
	if !s.nodeReady(w) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	st, err := s.d.Node.AutosetRx(ctx, true)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	writeJSON(w, 200, st)
}

// handleTuneGet answers the state of the guided audio test. Before one
// starts, blocker says why it cannot (a link, no mode, no radio).
func (s *Server) handleTuneGet(w http.ResponseWriter, r *http.Request, _ store.User) {
	if !s.nodeReady(w) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	st, err := s.d.Node.TuneStatus(ctx)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	writeJSON(w, 200, st)
}

// handleTuneStart starts the guided audio test. The node refuses (409) while
// linked, with no mode or radio, or with a test already running.
func (s *Server) handleTuneStart(w http.ResponseWriter, r *http.Request, u store.User) {
	if !s.nodeReady(w) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	st, err := s.d.Node.TuneStart(ctx)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	s.audit(u, "radio.tune.start", nil)
	s.nodeChanged() // the status says a test is running (the Dashboard shows it)
	writeJSON(w, 200, st)
}

// handleTuneCancel ends the guided audio test (none is not an error).
func (s *Server) handleTuneCancel(w http.ResponseWriter, r *http.Request, _ store.User) {
	if !s.nodeReady(w) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	st, err := s.d.Node.TuneCancel(ctx)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	s.nodeChanged()
	writeJSON(w, 200, st)
}

// handleTuneStep does one thing in the test: {action: play|stop|next|redo|
// reference|answer|undo, codec?, verdict?}. Undo is audited as it changes
// the settings.
func (s *Server) handleTuneStep(w http.ResponseWriter, r *http.Request, u store.User) {
	if !s.nodeReady(w) {
		return
	}
	var in node.TuneAction
	if !decode(w, r, &in, false) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	st, err := s.d.Node.TuneStep(ctx, in)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	if in.Action == node.TuneActUndo {
		s.audit(u, "radio.tune.undo", nil)
	}
	writeJSON(w, 200, st)
}

// handleTuneApply saves the levels and trims the test suggests in one config
// write. The answer is the status with previous, the old values for Undo.
func (s *Server) handleTuneApply(w http.ResponseWriter, r *http.Request, u store.User) {
	if !s.nodeReady(w) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	st, err := s.d.Node.TuneApply(ctx)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	detail := map[string]any{}
	if st.Current != nil {
		detail["rxLevelDb"], detail["txLevelDb"], detail["levelTrimDb"] = st.Current.RxLevelDb, st.Current.TxLevelDb, st.Current.LevelTrimDb
	}
	s.audit(u, "radio.tune.apply", detail)
	s.nodeChanged()
	writeJSON(w, 200, st)
}

// handleTestTone keys the radio with the 1 kHz test tone {seconds?} (1 to
// 10, default 5). The node refuses it (409) while it transmits, while the
// radio receives and while the active mode is talking. It answers the node
// status, whose radio.testTone is true while the tone plays.
func (s *Server) handleTestTone(w http.ResponseWriter, r *http.Request, u store.User) {
	if !s.nodeReady(w) {
		return
	}
	var in struct {
		Seconds float64 `json:"seconds"`
	}
	if !decode(w, r, &in, true) {
		return
	}
	if in.Seconds != 0 && (in.Seconds < 1 || in.Seconds > node.MaxTestTone.Seconds()) {
		writeErr(w, 400, "bad_request", "seconds must be 1 to 10")
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	st, err := s.d.Node.TestTone(ctx, in.Seconds, false)
	if err != nil {
		s.nodeErr(w, err) // a refusal is 409 node_refused with the node's reason
		return
	}
	s.audit(u, "radio.test_tone", map[string]any{"seconds": in.Seconds})
	s.adopt(st)
	writeJSON(w, 200, s.nodeJSON())
}

// handleTestToneStop ends the test tone early (no error when none plays).
func (s *Server) handleTestToneStop(w http.ResponseWriter, r *http.Request, _ store.User) {
	if !s.nodeReady(w) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	st, err := s.d.Node.TestTone(ctx, 0, true)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	s.adopt(st)
	writeJSON(w, 200, s.nodeJSON())
}

// ipsc3Servers are the downloaded IPSC3 servers, then the built-in ones the
// download does not have (without talkgroups).
func (s *Server) ipsc3Servers() []mode.IPSC3Server {
	var out []mode.IPSC3Server
	if s.d.HostLists != nil {
		out = s.d.HostLists.IPSC3Servers()
	}
	have := map[string]bool{}
	for _, v := range out {
		have[v.ID] = true
	}
	for _, k := range mode.KnownIPSC3 {
		if !have[k.ID] {
			out = append(out, k)
		}
	}
	return out
}

// handleIPSC3 serves the IPSC3 servers with their talkgroups (GET
// /api/ipsc3), for the talkgroup picker of a DMR+ connection to one.
func (s *Server) handleIPSC3(w http.ResponseWriter, r *http.Request, _ store.User) {
	w.Header().Set("Cache-Control", "private, max-age=300")
	writeJSON(w, 200, struct {
		Servers []mode.IPSC3Server `json:"servers"`
	}{s.ipsc3Servers()})
}

// handleHostLists serves a host list for the pickers: ?mode=dmr, ysf, p25,
// nxdn, m17, bm (the BrandMeister masters of the DMR list), dmr-other (the
// rest of it, without BrandMeister, TGIF and the IPSC3 servers: the DMR+
// masters) or ipsc3-masters (the IPSC3 servers' addresses, built in).
func (s *Server) handleHostLists(w http.ResponseWriter, r *http.Request, _ store.User) {
	m := strings.ToLower(r.URL.Query().Get("mode"))
	if m == mode.HostListIPSC3 {
		s.writeHostList(w, r, m, hostlists.List{Mode: m, Items: ipsc3Masters(), ETag: "1"})
		return
	}
	bm, other := m == "bm", m == "dmr-other"
	if bm || other {
		m = "dmr"
	}
	if !hostlists.ValidMode(m) || m == hostlists.ModeIPSC3 {
		writeErr(w, http.StatusBadRequest, "bad_request", "mode must be dmr, ysf, p25, nxdn, m17, bm, dmr-other or ipsc3-masters")
		return
	}
	if s.d.HostLists == nil {
		writeErr(w, http.StatusServiceUnavailable, "hostlists_unavailable", "the host lists are not available")
		return
	}
	l, err := s.d.HostLists.Get(m)
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, "hostlists_unavailable", err.Error())
		return
	}
	if bm {
		l = hostlists.List{Mode: "bm", Items: hostlists.BMMasters(l.Items), ETag: l.ETag}
		m = "bm"
	}
	if other {
		l = hostlists.List{Mode: "dmr-other", Items: notIPSC3(hostlists.OtherDMRMasters(l.Items), s.ipsc3Servers()), ETag: l.ETag}
		m = "dmr-other"
	}
	s.writeHostList(w, r, m, l)
}

// writeHostList answers a host list with its ETag, or 304 when the client
// has it.
func (s *Server) writeHostList(w http.ResponseWriter, r *http.Request, m string, l hostlists.List) {
	tag := `"` + m + "-" + l.ETag + `"`
	w.Header().Set("ETag", tag)
	w.Header().Set("Cache-Control", "private, max-age=300")
	if inm := r.Header.Get("If-None-Match"); inm != "" && inm == tag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	writeJSON(w, 200, l)
}

// ipsc3Masters are the IPSC3 servers as master list entries, one per
// server at its default address: the picker of an IPSC3 connection. Value
// is host:port when the port is not 62031; Aliases are the server's other
// hosts.
func ipsc3Masters() []hostlists.Item {
	out := []hostlists.Item{}
	for _, a := range dv.IPSC3Addresses() {
		v := a.Host
		if a.Port != 0 {
			v = net.JoinHostPort(a.Host, strconv.Itoa(a.Port))
		}
		out = append(out, hostlists.Item{Value: v, Name: a.Name, Address: a.Host, Port: a.Port, Aliases: a.Others})
	}
	return out
}

// notIPSC3 drops the masters that are an IPSC3 server's address: those are
// picked in an IPSC3 connection, not a DMR+ one.
func notIPSC3(items []hostlists.Item, servers []mode.IPSC3Server) []hostlists.Item {
	out := items[:0:0]
	for _, it := range items {
		host := it.Address
		if host == "" {
			host = it.Value
		}
		if !slices.ContainsFunc(servers, func(v mode.IPSC3Server) bool { return v.HasHost(host) }) {
			out = append(out, it)
		}
	}
	return out
}

// hostListsStatus is the state of every downloaded list: the hotspot host
// lists (lists, busy, nextManual) and the AllStar node list (nodelist).
type hostListsStatus struct {
	hostlists.Status
	Nodelist *nodelist.Status `json:"nodelist,omitempty"`
}

func (s *Server) hostListsStatus() hostListsStatus {
	var out hostListsStatus
	if s.d.HostLists != nil {
		out.Status = s.d.HostLists.Status()
	} else {
		out.Lists = map[string]hostlists.ListStatus{}
	}
	if s.d.Nodelist != nil {
		ns := s.d.Nodelist.Status()
		out.Nodelist = &ns
	}
	return out
}

// handleHostListsStatus reports the count, update time and last error of
// every list (GET /api/hostlists/status; the AllStar node list is
// "nodelist").
func (s *Server) handleHostListsStatus(w http.ResponseWriter, _ *http.Request, _ store.User) {
	writeJSON(w, 200, s.hostListsStatus())
}

// handleHostListsRefresh fetches the host lists and the AllStar node list now.
// The host lists allow it at most once every ten minutes; a refusal is 409
// with the reason and nothing is fetched. A download that fails is not a
// refusal: the answer is 200 with the error in that list's status.
func (s *Server) handleHostListsRefresh(w http.ResponseWriter, r *http.Request, u store.User) {
	if s.d.HostLists == nil {
		writeErr(w, http.StatusServiceUnavailable, "hostlists_unavailable", "the host lists are not available")
		return
	}
	err := s.d.HostLists.Refresh(r.Context())
	if errors.Is(err, hostlists.ErrBusy) || errors.Is(err, hostlists.ErrTooSoon) || errors.Is(err, hostlists.ErrDisabled) {
		s.audit(u, "hostlists.refresh.refused", map[string]any{"error": err.Error()})
		writeErr(w, http.StatusConflict, "hostlists_busy", err.Error())
		return
	}
	detail := map[string]any{}
	if err != nil {
		detail["error"] = err.Error()
	}
	if s.d.Nodelist != nil {
		if nerr := s.d.Nodelist.Refresh(r.Context()); nerr != nil {
			detail["nodelistError"] = nerr.Error()
		}
	}
	s.audit(u, "hostlists.refresh", detail)
	writeJSON(w, 200, s.hostListsStatus())
}

// handleDialPlanGet serves the DMR dial plan: what is saved, the effective
// numbers of every mode, and the station's own ID.
func (s *Server) handleDialPlanGet(w http.ResponseWriter, r *http.Request, _ store.User) {
	if !s.nodeReady(w) {
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	info, err := s.d.Node.DialPlan(ctx)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	writeJSON(w, 200, info)
}

// handleDialPlanPut checks and saves the dial plan. A plan with problems is
// refused with 400 and a "fields" map from the field ("unlinkTg",
// "switchIds", "codes.<mode>") to its message, so the card
// can show each one on its row.
func (s *Server) handleDialPlanPut(w http.ResponseWriter, r *http.Request, u store.User) {
	if !s.nodeReady(w) {
		return
	}
	var in mode.DialPlan
	if !decode(w, r, &in, false) {
		return
	}
	in = in.Compact()
	if errs := in.Validate(); len(errs) > 0 {
		fields := make(map[string]string, len(errs))
		for _, e := range errs {
			if _, dup := fields[e.Field]; !dup {
				fields[e.Field] = e.Msg
			}
		}
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": errs[0].Msg, "code": "invalid", "fields": fields})
		return
	}
	ctx, cancel := nodeCtx(r)
	defer cancel()
	info, err := s.d.Node.SaveDialPlan(ctx, in)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	s.audit(u, "dialplan.save", nil)
	writeJSON(w, 200, info)
}
