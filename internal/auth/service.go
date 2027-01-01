package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/w1jar/nodespot/internal/store"
)

// Cookie and header names.
const (
	// The session cookie has its own name over plain HTTP. Browsers share
	// cookies between http:// and https:// on one host (the port does not
	// count) and refuse to let an HTTP page replace a Secure cookie, so with one
	// name a login over HTTPS broke every later login over HTTP.
	CookieName     = "nodespot_session" // over HTTPS
	CookieNameHTTP = "nodespot_session_http"
	CSRFHeader     = "X-nodespot"
	SessionTTL     = 30 * 24 * time.Hour
)

// Errors.
var (
	ErrBadCredentials = errors.New("auth: bad credentials")
	ErrRateLimited    = errors.New("auth: too many attempts")
	// ErrLinuxUnavailable: the helper, which checks Linux passwords, did not answer.
	ErrLinuxUnavailable = errors.New("auth: cannot check Linux passwords")
)

// PasswordError says why a new password is refused; safe to show.
type PasswordError struct{ msg string }

func (e *PasswordError) Error() string { return e.msg }

// LinuxUsers checks and changes the passwords of this computer's Linux users
// (the privileged helper).
type LinuxUsers interface {
	SystemLogin(ctx context.Context, user, password string) (bool, error)
	SystemPassword(ctx context.Context, user, current, password string) (bool, error)
	// SystemLoginAny reports whether any Linux user could sign in.
	SystemLoginAny(ctx context.Context) (bool, error)
}

// RateLimitError carries the retry delay.
type RateLimitError struct{ RetryAfter time.Duration }

func (e *RateLimitError) Error() string { return ErrRateLimited.Error() }
func (e *RateLimitError) Unwrap() error { return ErrRateLimited }

// Service ties the store, the limiter and the Linux users together.
type Service struct {
	Store   *store.Store
	Limiter *Limiter
	// Linux checks the passwords of Linux users; nil without a helper.
	Linux LinuxUsers
	Now   func() time.Time
	// DevMode drops the Secure cookie flag (plain-HTTP development).
	DevMode bool

	dummyHash string

	anyMu sync.Mutex
	anyAt time.Time
	noAny bool
}

// NewService creates a Service.
func NewService(st *store.Store) (*Service, error) {
	d, err := HashPassword("nodespot-dummy-password")
	if err != nil {
		return nil, err
	}
	return &Service{Store: st, Limiter: NewLimiter(), Now: time.Now, dummyHash: d}, nil
}

func hashToken(tok string) string {
	h := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(h[:])
}

// NewToken returns a random session token.
func NewToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// StartSession creates a session for the user and returns the raw token.
func (s *Service) StartSession(userID int64) (string, error) {
	tok, err := NewToken()
	if err != nil {
		return "", err
	}
	if err := s.Store.CreateSession(hashToken(tok), userID, s.Now().Add(SessionTTL)); err != nil {
		return "", err
	}
	return tok, nil
}

// Validate returns the user for a raw token and slides the expiry.
func (s *Service) Validate(tok string) (store.User, error) {
	if tok == "" {
		return store.User{}, store.ErrNotFound
	}
	h := hashToken(tok)
	now := s.Now()
	se, u, err := s.Store.SessionByHash(h, now)
	if err != nil {
		return store.User{}, err
	}
	// Only write when it matters (about hourly) to spare the SD card.
	if now.Sub(se.LastSeen) > time.Hour {
		_ = s.Store.TouchSession(h, now, now.Add(SessionTTL))
	}
	return u, nil
}

// EndSession deletes the session for a raw token.
func (s *Service) EndSession(tok string) error { return s.Store.DeleteSession(hashToken(tok)) }

// SessionHash exposes the stored hash for a raw token (to keep one session).
func SessionHash(tok string) string { return hashToken(tok) }

// LinuxLogin reports whether Linux users of this computer sign in. They do
// unless the node has its own account: one made with "nodespot admin create", or
// by a version before 1.8.10.
func (s *Service) LinuxLogin() (bool, error) {
	own, err := s.Store.HasOwnAccount()
	return !own, err
}

// SetupNeeded reports whether nobody has signed in to this node yet.
func (s *Service) SetupNeeded() (bool, error) {
	n, err := s.Store.CountUsers()
	return n == 0, err
}

// NobodyCanLogin reports whether Linux users should sign in but there is none
// who could: a card written without a user, or a server with SSH keys only.
// The page asks without a login, so the answer is kept for a few seconds.
func (s *Service) NobodyCanLogin(ctx context.Context) bool {
	if linux, err := s.LinuxLogin(); err != nil || !linux || s.Linux == nil {
		return false
	}
	s.anyMu.Lock()
	defer s.anyMu.Unlock()
	if now := s.Now(); s.anyAt.IsZero() || now.Sub(s.anyAt) > 10*time.Second || now.Before(s.anyAt) {
		ok, err := s.Linux.SystemLoginAny(ctx)
		s.anyAt, s.noAny = now, err == nil && !ok
	}
	return s.noAny
}

// Login verifies credentials with rate limiting and starts a session.
func (s *Service) Login(ctx context.Context, ip, username, password string) (string, store.User, error) {
	key := Key(ip, username)
	if ok, retry := s.Limiter.Allow(key); !ok {
		return "", store.User{}, &RateLimitError{RetryAfter: retry}
	}
	linux, err := s.LinuxLogin()
	if err != nil {
		return "", store.User{}, err
	}
	var u store.User
	if linux {
		// Linux user names are lower case; phones like to start with a capital.
		username = strings.ToLower(username)
		if err = s.checkLinux(ctx, username, password); err == nil {
			u, err = s.Store.LinuxUser(username)
		}
	} else {
		u, err = s.checkOwn(username, password)
	}
	if err != nil {
		if errors.Is(err, ErrBadCredentials) {
			s.Limiter.Fail(key)
		}
		return "", store.User{}, err
	}
	s.Limiter.Reset(key)
	tok, err := s.StartSession(u.ID)
	if err != nil {
		return "", store.User{}, err
	}
	u.PWHash = ""
	return tok, u, nil
}

// checkOwn checks the name and password of the node's own account.
func (s *Service) checkOwn(username, password string) (store.User, error) {
	if len(password) > MaxPasswordLen {
		return store.User{}, ErrBadCredentials
	}
	u, err := s.Store.UserByName(username)
	if errors.Is(err, store.ErrNotFound) {
		VerifyPassword(password, s.dummyHash) // equalise timing
		return store.User{}, ErrBadCredentials
	}
	if err != nil {
		return store.User{}, err
	}
	if ok, err := VerifyPassword(password, u.PWHash); err != nil || !ok {
		return store.User{}, ErrBadCredentials
	}
	return u, nil
}

func (s *Service) checkLinux(ctx context.Context, username, password string) error {
	if s.Linux == nil {
		return ErrLinuxUnavailable
	}
	ok, err := s.Linux.SystemLogin(ctx, username, password)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrLinuxUnavailable, err)
	}
	if !ok {
		return ErrBadCredentials
	}
	return nil
}

// CheckPassword checks the password of the signed-in user u again, with its own
// rate limit.
func (s *Service) CheckPassword(ctx context.Context, ip string, u store.User, password string) error {
	key := Key(ip, "pw:"+u.Username)
	if ok, retry := s.Limiter.Allow(key); !ok {
		return &RateLimitError{RetryAfter: retry}
	}
	var err error
	if u.Linux {
		err = s.checkLinux(ctx, u.Username, password)
	} else {
		_, err = s.checkOwn(u.Username, password)
	}
	switch {
	case err == nil:
		s.Limiter.Reset(key)
	case errors.Is(err, ErrBadCredentials):
		s.Limiter.Fail(key)
	}
	return err
}

// ChangePassword sets a new password for the signed-in user u (for a Linux user
// the Linux password) and signs out every session but keep.
func (s *Service) ChangePassword(ctx context.Context, ip string, u store.User, current, password, keep string) error {
	if err := s.CheckPassword(ctx, ip, u, current); err != nil {
		return err
	}
	if err := ValidatePassword(password); err != nil {
		return &PasswordError{err.Error()}
	}
	if u.Linux {
		if strings.ContainsFunc(password, unicode.IsControl) {
			return &PasswordError{"password must not contain control characters"}
		}
		ok, err := s.Linux.SystemPassword(ctx, u.Username, current, password)
		if err != nil {
			return fmt.Errorf("%w: %v", ErrLinuxUnavailable, err)
		}
		if !ok {
			return &PasswordError{"the system did not accept the new password"}
		}
	} else {
		hash, err := HashPassword(password)
		if err != nil {
			return err
		}
		if err := s.Store.UpdateUserPassword(u.ID, hash); err != nil {
			return err
		}
	}
	return s.Store.DeleteUserSessions(u.ID, SessionHash(keep))
}

// ValidateUsername enforces 1-32 chars of letters, digits, . _ -.
func ValidateUsername(u string) error {
	if len(u) < 1 || len(u) > 32 {
		return errors.New("username must be 1-32 characters")
	}
	for _, r := range u {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-') {
			return errors.New("username may contain only letters, digits, '.', '_' and '-'")
		}
	}
	return nil
}

// HTTP helpers -----------------------------------------------------------

type ctxKey struct{}

// UserFrom returns the authenticated user from a request context.
func UserFrom(ctx context.Context) (store.User, bool) {
	u, ok := ctx.Value(ctxKey{}).(store.User)
	return u, ok
}

// WithUser stores a user in ctx.
func WithUser(ctx context.Context, u store.User) context.Context {
	return context.WithValue(ctx, ctxKey{}, u)
}

// TokenFrom reads the session token cookie.
func TokenFrom(r *http.Request) string {
	c, err := r.Cookie(cookieName(r))
	if err != nil {
		return ""
	}
	return c.Value
}

// Authenticate returns the session user of a request, if any.
func (s *Service) Authenticate(r *http.Request) (store.User, bool) {
	u, err := s.Validate(TokenFrom(r))
	if err != nil {
		return store.User{}, false
	}
	return u, true
}

func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

// cookieName is the name of the session cookie for the scheme of r.
func cookieName(r *http.Request) string {
	if isHTTPS(r) {
		return CookieName
	}
	return CookieNameHTTP
}

// SetCookie writes the session cookie.
func (s *Service) SetCookie(w http.ResponseWriter, r *http.Request, tok string) {
	http.SetCookie(w, &http.Cookie{
		Name: cookieName(r), Value: tok, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: !s.DevMode && isHTTPS(r), Expires: s.Now().Add(SessionTTL), MaxAge: int(SessionTTL / time.Second),
	})
}

// ClearCookie expires the session cookie.
func (s *Service) ClearCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name: cookieName(r), Value: "", Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: !s.DevMode && isHTTPS(r), MaxAge: -1, Expires: time.Unix(0, 0),
	})
}

// ClientIP returns the peer IP (RemoteAddr only; proxies are not trusted).
func ClientIP(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return h
}

// CheckCSRF validates the CSRF header and Origin of a non-safe request.
// extraOrigins are additional allowed origins (e.g. the Vite dev server).
// It returns "" when the request passes, else a reason.
func CheckCSRF(r *http.Request, extraOrigins []string) string {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return ""
	}
	if r.Header.Get(CSRFHeader) != "1" {
		return "missing " + CSRFHeader + " header"
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return ""
	}
	for _, o := range extraOrigins {
		if origin == o {
			return ""
		}
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" || !strings.EqualFold(u.Host, r.Host) {
		return "cross-origin request rejected"
	}
	return ""
}
