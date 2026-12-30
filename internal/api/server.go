// Package api implements the REST + SSE interface described in docs/API.md.
package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/w1jar/nodespot/internal/auth"
	"github.com/w1jar/nodespot/internal/backupsvc"
	"github.com/w1jar/nodespot/internal/config"
	"github.com/w1jar/nodespot/internal/diag"
	"github.com/w1jar/nodespot/internal/hamdb"
	"github.com/w1jar/nodespot/internal/helper"
	"github.com/w1jar/nodespot/internal/hostlists"
	"github.com/w1jar/nodespot/internal/nodelist"
	"github.com/w1jar/nodespot/internal/radioid"
	"github.com/w1jar/nodespot/internal/schedules"
	"github.com/w1jar/nodespot/internal/store"
	"github.com/w1jar/nodespot/internal/system"
	"github.com/w1jar/nodespot/internal/updates"
)

// Deps are the server's collaborators.
type Deps struct {
	Auth  *auth.Service
	Store *store.Store
	// Node is the node daemon's control socket (nil: 503 node_unavailable).
	// node.Client implements it.
	Node     Node
	Nodelist *nodelist.DB
	System   *system.Collector
	// Updates reports and applies package updates (may be nil: unavailable).
	Updates *updates.Manager
	// Power restarts the panel and reboots the machine through the helper
	// (nil: 503 updates_unavailable).
	Power Power
	// SysHost is the helper behind the System tab: hostname and time, logs
	// and services, network status (nil: 503 system_unavailable).
	SysHost SystemHost
	// Ambe is this machine's AMBE server (nil: 503 ambe_unavailable), and
	// AmbeOnlyFile the mark of a machine without a node ("": the real one).
	Ambe         Ambe
	AmbeOnlyFile string
	// ImageSetup and the two directories of the first run belong to an install
	// made from an SD card image (docs/IMAGE.md); FirstRunDir "" turns it off.
	ImageSetup                  ImageSetup
	FirstRunDir, FirstRunRunDir string
	// HostLists serves the DMR, YSF, P25, NXDN and M17 pickers and fills
	// the address of a picked reflector (nil: no lists).
	HostLists *hostlists.Manager
	// RadioID is the radioid.net user list: names and places of DMR and YSF
	// callers for the "Now calling" strip (nil: bare callsigns only).
	RadioID *radioid.Manager
	// HamDB is the opt-in hamdb.org fallback for the name and place of a
	// callsign-only caller the radioid.net list does not know (nil: none).
	HamDB   *hamdb.Manager
	Version string
	// UI serves the embedded SPA for non-/api paths (may be nil).
	UI http.Handler
	// AllowedOrigins are extra CSRF-allowed Origins (the Vite dev server).
	AllowedOrigins []string
	Logger         *log.Logger
	// Diagnostics (GET /api/diagnostics): the in-memory log, the effective
	// configuration, the helper's firewall status (nil: n/a) and platform
	// file locations (nil: the real ones; tests inject others).
	Log           *diag.Ring
	Config        config.Config
	ConfigPath    string
	Firewall      func(ctx context.Context) (helper.Firewall, error)
	PlatformPaths *diag.PlatformPaths
	// Backup is the backup and restore service (nil: 503
	// backup_unavailable). Restart ends the process for a restart after a
	// restore (nil: no restart, demo mode).
	Backup  *backupsvc.Service
	Restart func()
	// Schedules runs the scheduled connects (nil: feature unavailable, 503
	// schedules_unavailable). New wires its link controller (unless set) and
	// its change broadcast.
	Schedules *schedules.Engine
	// HTTPS is the HTTPS listener (nil: 503 https_unavailable).
	HTTPS HTTPSControl
	// FavoritesFile is where the favorites are copied for the native node (see
	// internal/favfile). "": no copy.
	FavoritesFile string
	// ListenMovedFile is the mark the package leaves when it upgrades a version
	// that had Listen on the Dashboard's tiles (packaging/scripts/postinst.sh);
	// while it exists the Dashboard says where Listen is now. "" without one.
	ListenMovedFile string
}

// Server is the HTTP API.
type Server struct {
	d   Deps
	hub *hub
	mux *http.ServeMux

	// Intervals (exported for tests).
	PingInterval   time.Duration
	SystemInterval time.Duration
	// NodeRetry is the wait before subscribing to the node again after the
	// stream ended or could not be opened (doubling up to 8 times this).
	NodeRetry time.Duration

	schedMu sync.Mutex // serializes schedule saves (overlap check + write)
	favMu   sync.Mutex // serializes writes of the favorites file

	secretsMu sync.Mutex
	secrets   []string
	platOnce  sync.Once
	plat      diag.Platform

	// term is the browser terminal: tickets, limits, open sessions.
	term termState
	// audioTickets are the one-time tickets of the Listen WebSocket.
	audioTickets ticketStore
	// ptt is the switch of push-to-talk from the browser and its talkers (handlers_ptt.go).
	ptt pttGate

	nw       *nodeWatch    // the node's status, kept from its event stream (node_watch.go)
	nwKick   chan struct{} // asks refreshLoop for a fresh status
	nodeSend sync.Mutex    // one broadcastNodeStatus at a time
	nc       *ncState      // "Now calling" (nowcalling.go)
	qsoGrids qsoGridWaits  // QSOs awaiting a hamdb.org grid (handlers_qso.go)

	stop     chan struct{}
	stopOnce sync.Once

	// instance identifies this process (random, new at every start) so the UI
	// can tell a restarted server from the old one.
	instance string
}

// New builds the server.
func New(d Deps) *Server {
	if d.Logger == nil {
		d.Logger = log.Default()
	}
	ib := make([]byte, 8)
	_, _ = rand.Read(ib)
	s := &Server{
		instance: hex.EncodeToString(ib),
		d:        d, mux: http.NewServeMux(),
		PingInterval: 15 * time.Second, SystemInterval: 10 * time.Second,
		NodeRetry: 2 * time.Second,
		stop:      make(chan struct{}),
	}
	s.hub = newHub(func(int) {})
	s.nw = newNodeWatch()
	s.nw.onBeacon = func() {
		if s.d.HostLists != nil {
			s.d.HostLists.PokeBeacon()
		}
	}
	s.nwKick = make(chan struct{}, 1)
	if d.Updates != nil && d.Updates.OS != nil {
		d.Updates.OS.OnChange = s.broadcastUpdates
	}
	s.initNowCalling()
	s.initSchedules()
	if d.HamDB != nil {
		d.HamDB.SetOnChange(s.hamdbChanged)
	}
	s.routes()
	return s
}

// Run starts background loops (system pushes) until ctx is done.
func (s *Server) Run(ctx context.Context) {
	s.saveFavorites() // a restore or an older version may have left it behind
	go s.systemLoop(ctx)
	go s.watchNode(ctx)
	go s.terminalLoop(ctx)
	if s.d.Schedules != nil {
		go s.d.Schedules.Run(ctx)
	}
	<-ctx.Done()
	s.Shutdown()
}

// Shutdown closes SSE streams (so http.Server.Shutdown can finish).
func (s *Server) Shutdown() {
	s.stopOnce.Do(func() { close(s.stop) })
	s.hub.closeAll()
}

// Handler returns the full HTTP handler (API, UI, security headers).
func (s *Server) Handler() http.Handler { return s.secure(s.mux) }

// Clients returns the number of SSE clients.
func (s *Server) Clients() int { return s.hub.count() }

// ---------------------------------------------------------------- helpers

func writeJSON(w http.ResponseWriter, status int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		status, b = http.StatusInternalServerError, []byte(`{"error":"encoding error","code":"internal"}`)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(append(b, '\n'))
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]string{"error": msg, "code": code})
}

func noContent(w http.ResponseWriter) { w.WriteHeader(http.StatusNoContent) }

func (s *Server) internal(w http.ResponseWriter, err error) {
	s.d.Logger.Printf("internal error: %v", err)
	writeErr(w, http.StatusInternalServerError, "internal", "internal error")
}

const maxBody = 64 << 10

// decode reads a JSON body into v; an empty body is allowed when optional.
func decode(w http.ResponseWriter, r *http.Request, v any, optional bool) bool {
	return decodeMax(w, r, v, optional, maxBody)
}

func decodeMax(w http.ResponseWriter, r *http.Request, v any, optional bool, max int64) bool {
	body := http.MaxBytesReader(w, r.Body, max)
	dec := json.NewDecoder(body)
	if err := dec.Decode(v); err != nil {
		if errors.Is(err, io.EOF) && optional {
			return true
		}
		writeErr(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return false
	}
	return true
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, "bad_request", "invalid id")
		return 0, false
	}
	return id, true
}

type handlerFunc func(w http.ResponseWriter, r *http.Request, u store.User)

// authed wraps a handler with session auth: there are no roles, a session has
// full access, so being signed in is the only requirement.
func (s *Server) authed(h handlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, ok := s.d.Auth.Authenticate(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, "unauthorized", "authentication required")
			return
		}
		h(w, r, u)
	}
}

// ---------------------------------------------------------------- routing

func (s *Server) routes() {
	m := s.mux
	// setup & session
	m.HandleFunc("GET /api/setup", s.handleSetupGet)
	m.HandleFunc("POST /api/setup/first-run", s.handleFirstRunAction)
	m.HandleFunc("POST /api/login", s.handleLogin)
	m.HandleFunc("POST /api/logout", s.handleLogout)
	m.HandleFunc("GET /api/session", s.authed(s.handleSession))
	m.HandleFunc("POST /api/password", s.authed(s.handlePassword))
	// the node: status, modes, station, the link, last heard, the radio
	s.nodeRoutes()
	s.audioRoutes()
	// favorites
	m.HandleFunc("GET /api/favorites", s.authed(s.handleFavList))
	m.HandleFunc("POST /api/favorites", s.authed(s.handleFavCreate))
	m.HandleFunc("POST /api/favorites/reorder", s.authed(s.handleFavReorder))
	m.HandleFunc("POST /api/favorites/pinned-order", s.authed(s.handleFavPinnedOrder))
	m.HandleFunc("PUT /api/favorites/{id}", s.authed(s.handleFavUpdate))
	m.HandleFunc("DELETE /api/favorites/{id}", s.authed(s.handleFavDelete))
	// schedules
	m.HandleFunc("GET /api/schedules", s.authed(s.handleSchedList))
	m.HandleFunc("POST /api/schedules", s.authed(s.handleSchedCreate))
	m.HandleFunc("PUT /api/schedules/enabled", s.authed(s.handleSchedEnabled))
	m.HandleFunc("PUT /api/schedules/settings", s.authed(s.handleSchedSettings))
	m.HandleFunc("PUT /api/schedules/{id}", s.authed(s.handleSchedUpdate))
	m.HandleFunc("DELETE /api/schedules/{id}", s.authed(s.handleSchedDelete))
	// settings
	m.HandleFunc("GET /api/settings", s.authed(s.handleSettingsGet))
	m.HandleFunc("PUT /api/settings/hidden-modes", s.authed(s.handleHiddenModesPut))
	m.HandleFunc("PUT /api/settings/added-modes", s.authed(s.handleAddedModesPut))
	m.HandleFunc("PUT /api/settings/mode-order", s.authed(s.handleModeOrderPut))
	m.HandleFunc("PUT /api/settings/static-order", s.authed(s.handleStaticOrderPut))
	m.HandleFunc("PUT /api/settings/talk-keys", s.authed(s.handleTalkKeysPut))
	m.HandleFunc("POST /api/settings/listen-moved/dismiss", s.authed(s.handleListenMovedDismiss))
	// lookup, nodelist, system, events
	m.HandleFunc("GET /api/lookup/{node}", s.authed(s.handleLookup))
	m.HandleFunc("GET /api/lookup", s.authed(s.handleSearch))
	m.HandleFunc("GET /api/echolink/search", s.authed(s.handleEchoLinkSearch))
	m.HandleFunc("GET /api/nodelist", s.authed(s.handleNodelist))
	m.HandleFunc("POST /api/nodelist/refresh", s.authed(s.handleNodelistRefresh))
	m.HandleFunc("GET /api/system", s.authed(s.handleSystem))
	m.HandleFunc("GET /api/about", s.authed(s.handleAbout))
	m.HandleFunc("GET /api/diagnostics", s.authed(s.handleDiagnostics))
	s.qsoRoutes()
	s.backupRoutes()
	s.nowCallingRoutes()
	s.systemRoutes()
	s.httpsRoutes()
	m.HandleFunc("GET /api/updates", s.authed(s.handleUpdatesGet))
	m.HandleFunc("POST /api/updates/check", s.authed(s.handleUpdatesCheck))
	m.HandleFunc("POST /api/updates/apply", s.authed(s.handleUpdatesApply))
	m.HandleFunc("POST /api/updates/later", s.authed(s.handleUpdatesLater))
	m.HandleFunc("GET /api/updates/dev", s.authed(s.handleUpdatesDevGet))
	m.HandleFunc("POST /api/updates/dev", s.authed(s.handleUpdatesDevInstall))
	m.HandleFunc("PUT /api/updates/channel", s.authed(s.handleUpdatesChannel))
	m.HandleFunc("POST /api/updates/os/check", s.authed(s.handleOSCheck))
	m.HandleFunc("POST /api/updates/os/apply", s.authed(s.handleOSApply))
	m.HandleFunc("POST /api/system/reboot", s.authed(s.handleReboot))
	m.HandleFunc("POST /api/system/restart-nodespot", s.authed(s.handleRestartNodespot))
	m.HandleFunc("GET /api/events", s.authed(s.handleEvents))
	m.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, http.StatusNotFound, "not_found", "no such endpoint")
	})
	if s.d.UI != nil {
		m.Handle("/", s.d.UI)
	}
}

// secure applies security headers and CSRF enforcement for /api.
func (s *Server) secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		// connect-src names this host's ws:// and wss:// explicitly: 'self' is
		// not read as covering WebSocket by every browser (older Safari), and
		// the terminal needs one. Nothing wider than this host is allowed.
		connect := "connect-src 'self'"
		if hh := cspHost(r.Host); hh != "" {
			connect += " ws://" + hh + " wss://" + hh
		}
		h.Set("Content-Security-Policy", "default-src 'self'; "+connect+"; img-src 'self' data:; media-src 'self' blob:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "DENY")
		if len(r.URL.Path) >= 4 && r.URL.Path[:4] == "/api" {
			h.Set("Cache-Control", "no-store")
			h.Set("X-nodespot-Instance", s.instance)
			if reason := auth.CheckCSRF(r, s.d.AllowedOrigins); reason != "" {
				writeErr(w, http.StatusForbidden, "csrf", reason)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
