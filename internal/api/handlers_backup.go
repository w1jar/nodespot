package api

import (
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/w1jar/nodespot/internal/auth"
	"github.com/w1jar/nodespot/internal/backup"
	"github.com/w1jar/nodespot/internal/backupcrypt"
	"github.com/w1jar/nodespot/internal/backupsvc"
	"github.com/w1jar/nodespot/internal/helper"
	"github.com/w1jar/nodespot/internal/store"
)

// resultOpenFor is how long the last restore result can be read without a
// login (the restore replaces the user database, so every session is gone).
const resultOpenFor = 30 * time.Minute

func (s *Server) backupRoutes() {
	m := s.mux
	m.HandleFunc("GET /api/backup/info", s.authed(s.handleBackupInfo))
	m.HandleFunc("POST /api/backup", s.authed(s.handleBackupCreate))
	m.HandleFunc("POST /api/restore/upload", s.handleRestoreUpload)
	m.HandleFunc("POST /api/restore/{id}/apply", s.handleRestoreApply)
	m.HandleFunc("DELETE /api/restore/{id}", s.handleRestoreCancel)
	m.HandleFunc("GET /api/restore/result", s.handleRestoreResult)
}

func (s *Server) backupOK(w http.ResponseWriter) bool {
	if s.d.Backup == nil {
		writeErr(w, http.StatusServiceUnavailable, "backup_unavailable", "backup and restore are not available")
		return false
	}
	return true
}

// backupErr maps a service error to a response.
func (s *Server) backupErr(w http.ResponseWriter, err error) {
	var (
		tn *backupsvc.TooNewError
		be *backup.Error
		nf *backup.NewerFormatError
		un *helper.UnavailableError
	)
	switch {
	case errors.Is(err, backupsvc.ErrTooLarge):
		writeErr(w, http.StatusRequestEntityTooLarge, "too_large", "the backup is larger than 256 MiB")
	case errors.As(err, &tn):
		writeErr(w, http.StatusConflict, "backup_too_new", tn.Msg)
	case errors.As(err, &nf):
		writeErr(w, http.StatusConflict, "backup_too_new", nf.Error())
	case errors.As(err, &be):
		writeErr(w, http.StatusBadRequest, "bad_backup", be.Msg)
	case errors.Is(err, backupsvc.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found", "no such restore (it may have expired); upload the backup again")
	case errors.Is(err, backupsvc.ErrBusy), errors.Is(err, helper.ErrBusy):
		writeErr(w, http.StatusConflict, "busy", "another backup or restore is running")
	case errors.As(err, &un):
		writeErr(w, http.StatusServiceUnavailable, "helper_unavailable", "the privileged helper is not available")
	default:
		s.d.Logger.Printf("backup: %v", err)
		writeErr(w, http.StatusBadGateway, "backup_failed", "the operation failed; see the log for details")
	}
}

func (s *Server) handleBackupInfo(w http.ResponseWriter, r *http.Request, u store.User) {
	if !s.backupOK(w) {
		return
	}
	info, err := s.d.Backup.Info(r.Context())
	if err != nil {
		s.backupErr(w, err)
		return
	}
	writeJSON(w, 200, info)
}

// backupCreateRequest is the body of POST /api/backup: the helper's request
// plus the optional encryption with the account password.
type backupCreateRequest struct {
	helper.BackupRequest
	Encrypt  bool   `json:"encrypt"`
	Password string `json:"password"`
}

func (s *Server) handleBackupCreate(w http.ResponseWriter, r *http.Request, u store.User) {
	if !s.backupOK(w) {
		return
	}
	var in backupCreateRequest
	if !decode(w, r, &in, true) {
		return
	}
	// The password must be the account's own: checked before anything is built.
	if in.Encrypt && !s.checkAccountPassword(w, r, u, in.Password) {
		return
	}
	c, err := s.d.Backup.Create(r.Context(), in.BackupRequest, u.Username)
	if err != nil {
		s.backupErr(w, err)
		return
	}
	defer c.Close()
	h := w.Header()
	if !in.Encrypt {
		s.audit(u, "backup.create", map[string]any{"secrets": in.Secrets, "size": c.Size, "encrypted": false})
		h.Set("Content-Type", "application/gzip")
		h.Set("Content-Disposition", `attachment; filename="`+c.Name+`"`)
		h.Set("Content-Length", strconv.FormatInt(c.Size, 10))
		w.WriteHeader(http.StatusOK)
		_, _ = io.Copy(w, c.File)
		return
	}
	// Key derivation happens here, before the status line, so a failure is
	// still an error response. The archive is encrypted while it streams.
	size := backupcrypt.EncryptedSize(c.Size)
	enc, err := backupcrypt.Encrypt(w, in.Password)
	if err != nil {
		s.internal(w, err)
		return
	}
	s.audit(u, "backup.create", map[string]any{"secrets": in.Secrets, "size": size, "encrypted": true})
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", `attachment; filename="`+c.Name+`.enc"`)
	h.Set("Content-Length", strconv.FormatInt(size, 10))
	w.WriteHeader(http.StatusOK)
	if _, err := io.Copy(enc, c.File); err == nil {
		_ = enc.Close()
	}
}

// checkAccountPassword verifies password against the signed-in account, rate
// limited per client and user like the login. A rejection has been written.
func (s *Server) checkAccountPassword(w http.ResponseWriter, r *http.Request, u store.User, password string) bool {
	full, err := s.d.Store.UserByID(u.ID)
	if err != nil {
		s.internal(w, err)
		return false
	}
	key := auth.Key(auth.ClientIP(r), "pw:"+u.Username)
	if ok, _ := s.d.Auth.Limiter.Allow(key); !ok {
		writeErr(w, http.StatusTooManyRequests, "rate_limited", "too many attempts, try again later")
		return false
	}
	if ok, _ := auth.VerifyPassword(password, full.PWHash); !ok {
		s.d.Auth.Limiter.Fail(key)
		writeErr(w, http.StatusForbidden, "bad_password", "the password is incorrect")
		return false
	}
	s.d.Auth.Limiter.Reset(key)
	return true
}

// restoreAuth decides who may upload or apply: a signed-in session or, only
// while no user exists, the setup code. A rejection has been written.
// password is checked for a session user only when needPassword is set.
func (s *Server) restoreAuth(w http.ResponseWriter, r *http.Request, code, password string, needPassword bool) (store.User, bool) {
	if u, ok := s.d.Auth.Authenticate(r); ok {
		if !needPassword {
			return u, true
		}
		return u, s.checkAccountPassword(w, r, u, password)
	}
	need, err := s.d.Auth.SetupNeeded()
	if err != nil {
		s.internal(w, err)
		return store.User{}, false
	}
	if !need {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return store.User{}, false
	}
	if s.firstRunBusy(w) {
		return store.User{}, false
	}
	err = s.d.Auth.CheckSetupCode(auth.ClientIP(r), code)
	switch {
	case err == nil:
		return store.User{Username: "setup"}, true
	case s.rateLimited(w, err):
	case errors.Is(err, auth.ErrBadSetupCode):
		writeErr(w, http.StatusForbidden, "bad_setup_code", "incorrect setup code")
	case errors.Is(err, auth.ErrSetupDone):
		writeErr(w, http.StatusUnauthorized, "unauthorized", "authentication required")
	default:
		s.internal(w, err)
	}
	return store.User{}, false
}

// preAuth rejects, before any byte of the body is read, a request that can
// never succeed: no session while setup is done.
func (s *Server) preAuth(w http.ResponseWriter, r *http.Request) bool {
	if _, ok := s.d.Auth.Authenticate(r); ok {
		return true
	}
	need, err := s.d.Auth.SetupNeeded()
	if err != nil {
		s.internal(w, err)
		return false
	}
	if !need {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "authentication required")
		return false
	}
	return true
}

func (s *Server) handleRestoreUpload(w http.ResponseWriter, r *http.Request) {
	if !s.backupOK(w) || !s.preAuth(w, r) {
		return
	}
	mt, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mt != "multipart/form-data" || params["boundary"] == "" {
		writeErr(w, http.StatusBadRequest, "bad_request", "multipart/form-data expected")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, backup.MaxUpload+(1<<20))
	mr := multipart.NewReader(r.Body, params["boundary"])
	var password, code, backupPassword string
	var spool *os.File
	defer func() {
		if spool != nil {
			spool.Close()
			os.Remove(spool.Name())
		}
	}()
	tooLarge := func(err error) bool {
		var mbe *http.MaxBytesError
		return errors.As(err, &mbe)
	}
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			if tooLarge(err) {
				writeErr(w, http.StatusRequestEntityTooLarge, "too_large", "the backup is larger than 256 MiB")
				return
			}
			writeErr(w, http.StatusBadRequest, "bad_request", "invalid upload")
			return
		}
		switch part.FormName() {
		case "password", "code", "backupPassword":
			b, err := io.ReadAll(io.LimitReader(part, 4096))
			if err != nil {
				writeErr(w, http.StatusBadRequest, "bad_request", "invalid upload")
				return
			}
			switch part.FormName() {
			case "password":
				password = string(b)
			case "code":
				code = string(b)
			default:
				backupPassword = string(b)
			}
		case "file":
			if spool != nil {
				writeErr(w, http.StatusBadRequest, "bad_request", "one file expected")
				return
			}
			spool, err = s.d.Backup.SpoolTemp()
			if err != nil {
				s.internal(w, err)
				return
			}
			n, err := io.Copy(spool, part)
			if err != nil {
				if tooLarge(err) {
					writeErr(w, http.StatusRequestEntityTooLarge, "too_large", "the backup is larger than 256 MiB")
					return
				}
				writeErr(w, http.StatusBadRequest, "bad_request", "invalid upload")
				return
			}
			// An encrypted backup is a little larger than its archive;
			// the archive itself is held to the limit after decryption.
			if n > backupcrypt.EncryptedSize(backup.MaxUpload) {
				writeErr(w, http.StatusRequestEntityTooLarge, "too_large", "the backup is larger than 256 MiB")
				return
			}
		default:
			_, _ = io.Copy(io.Discard, part)
		}
	}
	// Credentials last: the fields may follow the file in the body.
	if _, ok := s.restoreAuth(w, r, code, password, true); !ok {
		return
	}
	if spool == nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "the field \"file\" is missing")
		return
	}
	if _, err := spool.Seek(0, io.SeekStart); err != nil {
		s.internal(w, err)
		return
	}
	src, cleanup, ok := s.decryptUpload(w, spool, backupPassword)
	if !ok {
		return
	}
	defer cleanup()
	up, err := s.d.Backup.Upload(r.Context(), src)
	if err != nil {
		s.backupErr(w, err)
		return
	}
	writeJSON(w, 200, up)
}

// decryptUpload returns the archive of an upload: the spool itself, or for an
// encrypted backup the spool decrypted with password (the password the backup
// was made with, never checked against the account) into a second private
// file. A rejection has been written when ok is false.
func (s *Server) decryptUpload(w http.ResponseWriter, spool *os.File, password string) (src io.Reader, cleanup func(), ok bool) {
	none := func() {}
	var magic [8]byte
	n, _ := io.ReadFull(spool, magic[:])
	if _, err := spool.Seek(0, io.SeekStart); err != nil {
		s.internal(w, err)
		return nil, none, false
	}
	if !backupcrypt.IsEncrypted(magic[:n]) {
		return spool, none, true
	}
	if password == "" {
		writeErr(w, http.StatusBadRequest, "backup_password_required", "this backup is encrypted; enter the password it was made with")
		return nil, none, false
	}
	dec, err := backupcrypt.Decrypt(spool, password)
	if err != nil {
		s.decryptErr(w, err)
		return nil, none, false
	}
	plain, err := s.d.Backup.SpoolTemp()
	if err != nil {
		s.internal(w, err)
		return nil, none, false
	}
	cleanup = func() {
		plain.Close()
		os.Remove(plain.Name())
	}
	m, err := io.Copy(plain, io.LimitReader(dec, backup.MaxUpload+1))
	if err == nil && m > backup.MaxUpload {
		err = backupsvc.ErrTooLarge
	}
	if err == nil {
		_, err = plain.Seek(0, io.SeekStart)
	}
	if err != nil {
		cleanup()
		if errors.Is(err, backupsvc.ErrTooLarge) {
			s.backupErr(w, err)
		} else {
			s.decryptErr(w, err)
		}
		return nil, none, false
	}
	return plain, cleanup, true
}

func (s *Server) decryptErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, backupcrypt.ErrBadPassword):
		writeErr(w, http.StatusForbidden, "bad_backup_password", "the backup password is incorrect")
	case errors.Is(err, backupcrypt.ErrUnsupportedVersion):
		writeErr(w, http.StatusConflict, "backup_too_new", "this backup is encrypted with a newer format; update nodespot first")
	case errors.Is(err, backupcrypt.ErrBadHeader), errors.Is(err, backupcrypt.ErrCorrupt):
		writeErr(w, http.StatusBadRequest, "bad_backup", "the encrypted backup is damaged or incomplete")
	default:
		s.internal(w, err)
	}
}

func (s *Server) handleRestoreApply(w http.ResponseWriter, r *http.Request) {
	if !s.backupOK(w) || !s.preAuth(w, r) {
		return
	}
	var in struct {
		Code string `json:"code"`
	}
	if !decode(w, r, &in, true) {
		return
	}
	u, ok := s.restoreAuth(w, r, in.Code, "", false)
	if !ok {
		return
	}
	res, err := s.d.Backup.Apply(r.Context(), r.PathValue("id"), u.Username)
	if err != nil {
		s.backupErr(w, err)
		return
	}
	restart := res.OK && s.d.Restart != nil
	res.Restarting = restart
	// The audit entry of a successful restore is written into the restored
	// database by the service; the old database is replaced anyway.
	if !res.OK {
		s.audit(u, "backup.restore", map[string]any{"ok": false})
	}
	writeJSON(w, 200, res)
	if restart {
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		go func() {
			time.Sleep(500 * time.Millisecond)
			s.d.Restart()
		}()
	}
}

func (s *Server) handleRestoreCancel(w http.ResponseWriter, r *http.Request) {
	if !s.backupOK(w) || !s.preAuth(w, r) {
		return
	}
	if _, ok := s.restoreAuth(w, r, r.URL.Query().Get("code"), "", false); !ok {
		return
	}
	s.d.Backup.Cancel(r.PathValue("id"))
	noContent(w)
}

func (s *Server) handleRestoreResult(w http.ResponseWriter, r *http.Request) {
	if !s.backupOK(w) {
		return
	}
	res, ok := s.d.Backup.LastResult()
	if !ok {
		writeErr(w, http.StatusNotFound, "not_found", "no restore result")
		return
	}
	if time.Since(res.At) >= resultOpenFor {
		if _, ok := s.d.Auth.Authenticate(r); !ok {
			writeErr(w, http.StatusUnauthorized, "unauthorized", "authentication required")
			return
		}
	}
	writeJSON(w, 200, res)
}
