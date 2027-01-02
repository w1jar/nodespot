package api

import (
	"context"
	"net/http"

	"github.com/w1jar/nodespot/internal/store"
)

// TEST ONLY, to be removed before 1.8.0: the D-Star test recorder
// (internal/native/node/dstarrec.go).

func (s *Server) dstarRecRoutes() {
	s.mux.HandleFunc("GET /api/dstar/record", s.authed(s.dstarRec("status")))
	s.mux.HandleFunc("POST /api/dstar/record", s.authed(s.dstarRec("start")))
	s.mux.HandleFunc("POST /api/dstar/record/stop", s.authed(s.dstarRec("stop")))
	s.mux.HandleFunc("DELETE /api/dstar/record", s.authed(s.dstarRec("delete")))
	s.mux.HandleFunc("GET /api/dstar/record/zip", s.authed(s.handleDStarRecZip))
}

func (s *Server) dstarRec(action string) handlerFunc {
	return func(w http.ResponseWriter, r *http.Request, u store.User) {
		if !s.nodeReady(w) {
			return
		}
		ctx, cancel := nodeCtx(r)
		defer cancel()
		st, err := s.d.Node.DStarRec(ctx, action)
		if err != nil {
			s.nodeErr(w, err)
			return
		}
		if action != "status" {
			s.audit(u, "dstar.record."+action, nil)
		}
		writeJSON(w, 200, st)
	}
}

// handleDStarRecZip sends all the recordings as one zip file.
func (s *Server) handleDStarRecZip(w http.ResponseWriter, r *http.Request, _ store.User) {
	s.sendRecZip(w, r, "dstar", func(ctx context.Context) ([]string, error) {
		st, err := s.d.Node.DStarRec(ctx, "status")
		return st.Files, err
	}, func(ctx context.Context, name string, offset int64) ([]byte, bool, error) {
		p, err := s.d.Node.DStarRecRead(ctx, name, offset)
		return p.Data, p.EOF, err
	})
}
