package api

import (
	"archive/zip"
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/w1jar/nodespot/internal/native/node"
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
	if !s.nodeReady(w) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	st, err := s.d.Node.DStarRec(ctx, "status")
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	if len(st.Files) == 0 {
		writeErr(w, http.StatusNotFound, "not_found", "there are no recordings")
		return
	}
	now := time.Now().UTC()
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="nodespot-dstar-%s.zip"`, now.Format("20060102-150405")))
	w.Header().Set("Cache-Control", "no-store")
	z := zip.NewWriter(w)
	for _, name := range st.Files {
		if err := zipRecording(ctx, z, s.d.Node, name, now); err != nil {
			s.d.Logger.Printf("D-Star recordings: %s: %v", name, err)
			panic(http.ErrAbortHandler) // a download that fails, not a zip that is cut short
		}
	}
	if err := z.Close(); err != nil {
		s.d.Logger.Printf("D-Star recordings: %v", err)
	}
}

func zipRecording(ctx context.Context, z *zip.Writer, n interface {
	DStarRecRead(ctx context.Context, name string, offset int64) (node.DStarRecPart, error)
}, name string, now time.Time) error {
	f, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: now})
	if err != nil {
		return err
	}
	for off := int64(0); ; {
		p, err := n.DStarRecRead(ctx, name, off)
		if err != nil {
			return err
		}
		if _, err := f.Write(p.Data); err != nil {
			return err
		}
		if off += int64(len(p.Data)); p.EOF || len(p.Data) == 0 {
			return nil
		}
	}
}
