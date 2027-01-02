package api

import (
	"archive/zip"
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/w1jar/nodespot/internal/store"
)

// The voice recorder (internal/native/node/voicerec.go).

func (s *Server) voiceRecRoutes() {
	s.mux.HandleFunc("GET /api/voice/record", s.authed(s.voiceRec("status")))
	s.mux.HandleFunc("POST /api/voice/record", s.authed(s.voiceRec("start")))
	s.mux.HandleFunc("POST /api/voice/record/stop", s.authed(s.voiceRec("stop")))
	s.mux.HandleFunc("DELETE /api/voice/record", s.authed(s.voiceRec("delete")))
	s.mux.HandleFunc("GET /api/voice/record/zip", s.authed(s.handleVoiceRecZip))
}

func (s *Server) voiceRec(action string) handlerFunc {
	return func(w http.ResponseWriter, r *http.Request, u store.User) {
		if !s.nodeReady(w) {
			return
		}
		ctx, cancel := nodeCtx(r)
		defer cancel()
		st, err := s.d.Node.VoiceRec(ctx, action)
		if err != nil {
			s.nodeErr(w, err)
			return
		}
		if action != "status" {
			s.audit(u, "voice.record."+action, nil)
		}
		writeJSON(w, 200, st)
	}
}

// handleVoiceRecZip sends all the recordings as one zip file.
func (s *Server) handleVoiceRecZip(w http.ResponseWriter, r *http.Request, _ store.User) {
	s.sendRecZip(w, r, "voice", func(ctx context.Context) ([]string, error) {
		st, err := s.d.Node.VoiceRec(ctx, "status")
		return st.Files, err
	}, func(ctx context.Context, name string, offset int64) ([]byte, bool, error) {
		p, err := s.d.Node.VoiceRecRead(ctx, name, offset)
		return p.Data, p.EOF, err
	})
}

// recRead reads a part of a recorder's file from offset.
type recRead func(ctx context.Context, name string, offset int64) (data []byte, eof bool, err error)

// sendRecZip sends the files of a recorder as nodespot-<kind>-<time>.zip.
func (s *Server) sendRecZip(w http.ResponseWriter, r *http.Request, kind string, list func(context.Context) ([]string, error), read recRead) {
	if !s.nodeReady(w) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	files, err := list(ctx)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	if len(files) == 0 {
		writeErr(w, http.StatusNotFound, "not_found", "there are no recordings")
		return
	}
	now := time.Now().UTC()
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="nodespot-%s-%s.zip"`, kind, now.Format("20060102-150405")))
	w.Header().Set("Cache-Control", "no-store")
	z := zip.NewWriter(w)
	for _, name := range files {
		if err := zipRecording(ctx, z, read, name, now); err != nil {
			s.d.Logger.Printf("%s recordings: %s: %v", kind, name, err)
			panic(http.ErrAbortHandler) // a download that fails, not a zip that is cut short
		}
	}
	if err := z.Close(); err != nil {
		s.d.Logger.Printf("%s recordings: %v", kind, err)
	}
}

func zipRecording(ctx context.Context, z *zip.Writer, read recRead, name string, now time.Time) error {
	f, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: now})
	if err != nil {
		return err
	}
	for off := int64(0); ; {
		data, eof, err := read(ctx, name, off)
		if err != nil {
			return err
		}
		if _, err := f.Write(data); err != nil {
			return err
		}
		if off += int64(len(data)); eof || len(data) == 0 {
			return nil
		}
	}
}
