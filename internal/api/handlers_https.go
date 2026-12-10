package api

import (
	"net"
	"net/http"
	"strconv"

	"github.com/w1jar/nodespot/internal/store"
	"github.com/w1jar/nodespot/internal/tlscert"
)

// settingHTTPS is the HTTPS switch; unset means on.
const settingHTTPS = "https.enabled"

// HTTPSControl is the HTTPS listener (tlscert.Listener implements it).
type HTTPSControl interface {
	Apply(enabled bool) tlscert.Status
	Status() tlscert.Status
}

// HTTPSEnabled reports the stored HTTPS switch (default on).
func HTTPSEnabled(st *store.Store) bool {
	if st == nil {
		return true
	}
	v, err := st.GetSetting(settingHTTPS)
	return err != nil || v != "false"
}

// HTTPSJSON is the API object of /api/system/https.
type HTTPSJSON struct {
	tlscert.Status
	// URL is the secure address of this page ("" while not running), built
	// from the host name the request used.
	URL string `json:"url"`
}

func (s *Server) httpsJSON(r *http.Request, st tlscert.Status) HTTPSJSON {
	out := HTTPSJSON{Status: st}
	if st.Running {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		if ip := net.ParseIP(host); ip != nil && ip.To4() == nil {
			host = "[" + host + "]"
		}
		u := "https://" + host
		if st.Port != 443 {
			u += ":" + strconv.Itoa(st.Port)
		}
		out.URL = u + "/"
	}
	return out
}

func (s *Server) httpsRoutes() {
	s.mux.HandleFunc("GET /api/system/https", s.authed(s.handleHTTPSGet))
	s.mux.HandleFunc("PUT /api/system/https", s.authed(s.handleHTTPSPut))
}

func (s *Server) handleHTTPSGet(w http.ResponseWriter, r *http.Request, _ store.User) {
	if s.d.HTTPS == nil {
		writeErr(w, 503, "https_unavailable", "HTTPS is not available")
		return
	}
	writeJSON(w, 200, s.httpsJSON(r, s.d.HTTPS.Status()))
}

// handleHTTPSPut switches the HTTPS listener on or off. A failure to start
// (port in use) is reported in the answer, not as an error: the switch is
// saved and HTTP is unaffected.
func (s *Server) handleHTTPSPut(w http.ResponseWriter, r *http.Request, u store.User) {
	if s.d.HTTPS == nil {
		writeErr(w, 503, "https_unavailable", "HTTPS is not available")
		return
	}
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if !decode(w, r, &in, false) {
		return
	}
	if in.Enabled == nil {
		writeErr(w, 400, "bad_request", "enabled (true or false) is required")
		return
	}
	v := "false"
	if *in.Enabled {
		v = "true"
	}
	if err := s.d.Store.SetSetting(settingHTTPS, v); err != nil {
		s.internal(w, err)
		return
	}
	s.audit(u, "https.enabled", map[string]any{"enabled": *in.Enabled})
	writeJSON(w, 200, s.httpsJSON(r, s.d.HTTPS.Apply(*in.Enabled)))
}
