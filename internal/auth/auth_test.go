package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/store"
)

func TestHashVerify(t *testing.T) {
	h, err := HashPassword("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=32768,t=2,p=2$") {
		t.Fatal(h)
	}
	if ok, err := VerifyPassword("correct horse", h); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if ok, _ := VerifyPassword("wrong", h); ok {
		t.Fatal("wrong password accepted")
	}
	h2, _ := HashPassword("correct horse")
	if h == h2 {
		t.Fatal("salt not random")
	}
	for _, bad := range []string{"", "plain", "$argon2id$v=19$m=1,t=1$x$y", "$argon2id$v=19$m=99999999,t=1,p=1$AAAA$AAAA", "$bcrypt$a$b$c$d"} {
		if _, err := VerifyPassword("x", bad); err == nil {
			t.Fatalf("bad hash accepted: %q", bad)
		}
	}
}

func TestValidate(t *testing.T) {
	if ValidatePassword("short") == nil || ValidatePassword(strings.Repeat("a", 300)) == nil || ValidatePassword("longenough") != nil {
		t.Fatal("password rules")
	}
	if ValidateUsername("") == nil || ValidateUsername("a b") == nil || ValidateUsername("ok.user-1") != nil {
		t.Fatal("username rules")
	}
}

func newSvc(t *testing.T) *Service {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	s, err := NewService(st)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestLoginSessionAndLimit(t *testing.T) {
	s := newSvc(t)
	now := time.Now()
	s.Now = func() time.Time { return now }
	s.Limiter.Now = s.Now
	h, _ := HashPassword("password123")
	s.Store.CreateUser("alice", h)

	tok, u, err := s.Login(t.Context(), "1.2.3.4", "Alice", "password123")
	if err != nil || u.Username != "alice" || u.PWHash != "" {
		t.Fatal(err, u)
	}
	got, err := s.Validate(tok)
	if err != nil || got.Username != "alice" {
		t.Fatal(err)
	}
	// token itself must not be stored
	se, _, _ := s.Store.SessionByHash(SessionHash(tok), now)
	if se.TokenHash == tok || se.TokenHash == "" {
		t.Fatal("token stored in clear")
	}
	// sliding expiry: after 2h, touched; after 29 days still valid.
	now = now.Add(2 * time.Hour)
	if _, err := s.Validate(tok); err != nil {
		t.Fatal(err)
	}
	now = now.Add(29 * 24 * time.Hour)
	if _, err := s.Validate(tok); err != nil {
		t.Fatal("sliding expiry failed:", err)
	}
	now = now.Add(31 * 24 * time.Hour)
	if _, err := s.Validate(tok); err == nil {
		t.Fatal("expired session valid")
	}
	if _, err := s.Validate(""); err == nil {
		t.Fatal("empty token valid")
	}
	s.EndSession(tok)

	// rate limit
	for i := 0; i < 5; i++ {
		if _, _, err := s.Login(t.Context(), "9.9.9.9", "alice", "nope"); err != ErrBadCredentials {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	_, _, err = s.Login(t.Context(), "9.9.9.9", "alice", "password123")
	var rl *RateLimitError
	if err == nil || !asRL(err, &rl) || rl.RetryAfter <= 0 {
		t.Fatalf("want rate limit, got %v", err)
	}
	// another IP unaffected
	if _, _, err := s.Login(t.Context(), "8.8.8.8", "alice", "password123"); err != nil {
		t.Fatal(err)
	}
	// window passes
	now = now.Add(6 * time.Minute)
	if _, _, err := s.Login(t.Context(), "9.9.9.9", "alice", "password123"); err != nil {
		t.Fatal(err)
	}
	// unknown user
	if _, _, err := s.Login(t.Context(), "7.7.7.7", "ghost", "x"); err != ErrBadCredentials {
		t.Fatal(err)
	}
}

func asRL(err error, out **RateLimitError) bool {
	e, ok := err.(*RateLimitError)
	if ok {
		*out = e
	}
	return ok
}

func TestCSRF(t *testing.T) {
	mk := func(method, hdr, origin string) *http.Request {
		r := httptest.NewRequest(method, "http://nodespot.local/api/x", nil)
		if hdr != "" {
			r.Header.Set(CSRFHeader, hdr)
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		return r
	}
	dev := []string{"http://localhost:5173"}
	cases := []struct {
		name string
		r    *http.Request
		ok   bool
	}{
		{"get needs nothing", mk("GET", "", "http://evil.example"), true},
		{"post without header", mk("POST", "", ""), false},
		{"post wrong header value", mk("POST", "0", ""), false},
		{"post header no origin", mk("POST", "1", ""), true},
		{"post same origin", mk("POST", "1", "http://nodespot.local"), true},
		{"post cross origin", mk("POST", "1", "http://evil.example"), false},
		{"post dev origin", mk("DELETE", "1", "http://localhost:5173"), true},
		{"post null origin", mk("PUT", "1", "null"), false},
	}
	for _, c := range cases {
		got := CheckCSRF(c.r, dev) == ""
		if got != c.ok {
			t.Errorf("%s: got %v want %v", c.name, got, c.ok)
		}
	}
	// dev origin not allowed when not configured
	if CheckCSRF(mk("POST", "1", "http://localhost:5173"), nil) == "" {
		t.Error("dev origin allowed without config")
	}
}

func TestCookieFlags(t *testing.T) {
	s := newSvc(t)
	r := httptest.NewRequest("GET", "https://x/", nil)
	r.Header.Set("X-Forwarded-Proto", "https")
	w := httptest.NewRecorder()
	s.SetCookie(w, r, "tok")
	c := w.Result().Cookies()[0]
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode {
		t.Fatalf("%+v", c)
	}
	s.DevMode = true
	w = httptest.NewRecorder()
	s.SetCookie(w, r, "tok")
	if w.Result().Cookies()[0].Secure {
		t.Fatal("secure in dev mode")
	}
	w = httptest.NewRecorder()
	httptest.NewRequest("GET", "http://x/", nil)
	s.DevMode = false
	s.SetCookie(w, httptest.NewRequest("GET", "http://x/", nil), "tok")
	if w.Result().Cookies()[0].Secure {
		t.Fatal("secure over plain http")
	}
}

// A login over HTTPS must not get in the way of one over plain HTTP: a browser
// does not let an HTTP page replace a Secure cookie of the same name.
func TestCookiePerScheme(t *testing.T) {
	s := newSvc(t)
	secure := httptest.NewRequest("GET", "https://x/", nil) // sets TLS
	plain := httptest.NewRequest("GET", "http://x/", nil)
	for _, c := range []struct {
		r    *http.Request
		name string
	}{{secure, CookieName}, {plain, CookieNameHTTP}} {
		w := httptest.NewRecorder()
		s.SetCookie(w, c.r, "tok")
		s.ClearCookie(w, c.r)
		for _, ck := range w.Result().Cookies() {
			if ck.Name != c.name {
				t.Errorf("%s: cookie %s, want %s", c.r.URL, ck.Name, c.name)
			}
		}
	}
	for _, r := range []*http.Request{secure, plain} {
		r.AddCookie(&http.Cookie{Name: CookieName, Value: "over-https"})
		r.AddCookie(&http.Cookie{Name: CookieNameHTTP, Value: "over-http"})
	}
	if TokenFrom(secure) != "over-https" || TokenFrom(plain) != "over-http" {
		t.Errorf("tokens: https %q, http %q", TokenFrom(secure), TokenFrom(plain))
	}
}

// fakeLinux knows one user.
type fakeLinux struct {
	name, pw string
	err      error
	refuse   bool
	checks   int
}

func (f *fakeLinux) SystemLogin(_ context.Context, u, p string) (bool, error) {
	f.checks++
	return u == f.name && p == f.pw, f.err
}

func (f *fakeLinux) SystemLoginAny(context.Context) (bool, error) { return f.name != "", f.err }

func (f *fakeLinux) SystemPassword(_ context.Context, u, cur, p string) (bool, error) {
	if f.err != nil || f.refuse || u != f.name || cur != f.pw {
		return false, f.err
	}
	f.pw = p
	return true, nil
}

func TestLinuxLogin(t *testing.T) {
	s, ctx := newSvc(t), t.Context()
	if _, _, err := s.Login(ctx, "1.1.1.1", "op", "short"); !errors.Is(err, ErrLinuxUnavailable) {
		t.Fatal("without a helper:", err)
	}
	l := &fakeLinux{name: "op", pw: "short"}
	s.Linux = l
	if need, _ := s.SetupNeeded(); !need {
		t.Fatal("nobody has signed in yet")
	}
	if _, _, err := s.Login(ctx, "1.1.1.1", "op", "nope"); err != ErrBadCredentials {
		t.Fatal(err)
	}
	if need, _ := s.SetupNeeded(); !need {
		t.Fatal("a wrong password left a user behind")
	}
	// a phone writes the first letter as a capital; the length rule is not for sign-in
	tok, u, err := s.Login(ctx, "1.1.1.1", "Op", "short")
	if err != nil || !u.Linux || u.Username != "op" || u.PWHash != "" {
		t.Fatal(u, err)
	}
	if v, err := s.Validate(tok); err != nil || !v.Linux || v.ID != u.ID {
		t.Fatal(v, err)
	}
	if need, _ := s.SetupNeeded(); need {
		t.Fatal("somebody has signed in")
	}
	tok2, u2, err := s.Login(ctx, "1.1.1.1", "op", "short")
	if err != nil || u2.ID != u.ID {
		t.Fatal("a second sign-in is the same user:", u2, err)
	}
	// a second Linux user signs in beside the first
	l.name = "op2"
	if _, u3, err := s.Login(ctx, "1.1.1.1", "op2", "short"); err != nil || u3.ID == u.ID {
		t.Fatal(u3, err)
	}
	l.name = "op"

	// the password again, for backup and restore
	if err := s.CheckPassword(ctx, "1.1.1.1", u, "nope"); err != ErrBadCredentials {
		t.Fatal(err)
	}
	if err := s.CheckPassword(ctx, "1.1.1.1", u, "short"); err != nil {
		t.Fatal(err)
	}

	// change it
	var bad *PasswordError
	for _, pw := range []string{"short2", "with\nline break", strings.Repeat("x", MaxPasswordLen+1)} {
		if err := s.ChangePassword(ctx, "1.1.1.1", u, "short", pw, tok); !errors.As(err, &bad) || l.pw != "short" {
			t.Fatalf("%q: %v", pw, err)
		}
	}
	if err := s.ChangePassword(ctx, "1.1.1.1", u, "nope", "longpassword", tok); err != ErrBadCredentials {
		t.Fatal(err)
	}
	l.refuse = true
	if err := s.ChangePassword(ctx, "1.1.1.1", u, "short", "longpassword", tok); !errors.As(err, &bad) {
		t.Fatal(err)
	}
	l.refuse = false
	if err := s.ChangePassword(ctx, "1.1.1.1", u, "short", "longpassword", tok); err != nil || l.pw != "longpassword" {
		t.Fatal(err, l.pw)
	}
	if _, err := s.Validate(tok); err != nil {
		t.Fatal("this session ended:", err)
	}
	if _, err := s.Validate(tok2); err == nil {
		t.Fatal("another session survived the change")
	}

	// the helper is down: an error of its own, and no miss
	l.err = errors.New("down")
	for range 10 {
		if _, _, err := s.Login(ctx, "2.2.2.2", "op", "longpassword"); !errors.Is(err, ErrLinuxUnavailable) {
			t.Fatal(err)
		}
	}
	l.err = nil
	if _, _, err := s.Login(ctx, "2.2.2.2", "op", "longpassword"); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		s.Login(ctx, "3.3.3.3", "op", "nope")
	}
	n := l.checks
	var rl *RateLimitError
	if _, _, err := s.Login(ctx, "3.3.3.3", "op", "longpassword"); !errors.As(err, &rl) || l.checks != n {
		t.Fatal("want rate limit:", err)
	}
}

func TestNobodyCanLogin(t *testing.T) {
	s, ctx := newSvc(t), t.Context()
	now := time.Now()
	s.Now = func() time.Time { return now }
	if s.NobodyCanLogin(ctx) {
		t.Fatal("unknown without a helper")
	}
	l := &fakeLinux{}
	s.Linux = l
	if !s.NobodyCanLogin(ctx) {
		t.Fatal("there is no user")
	}
	l.name = "op"
	if now = now.Add(11 * time.Second); s.NobodyCanLogin(ctx) {
		t.Fatal("there is one now")
	}
	l.name, l.err = "", errors.New("down")
	if now = now.Add(11 * time.Second); s.NobodyCanLogin(ctx) {
		t.Fatal("unknown while the helper is down")
	}
	l.err = nil
	if _, err := s.Store.CreateUser("admin", "hash"); err != nil {
		t.Fatal(err)
	}
	if now = now.Add(11 * time.Second); s.NobodyCanLogin(ctx) {
		t.Fatal("the own account can")
	}
}

// A node set up before 1.8.10 keeps its account; Linux passwords open nothing.
func TestOwnAccountKeepsSigningIn(t *testing.T) {
	s, ctx := newSvc(t), t.Context()
	l := &fakeLinux{name: "op", pw: "linuxpassword"}
	s.Linux = l
	h, _ := HashPassword("password123")
	if _, err := s.Store.CreateUser("admin", h); err != nil {
		t.Fatal(err)
	}
	if linux, err := s.LinuxLogin(); err != nil || linux {
		t.Fatal(linux, err)
	}
	if _, _, err := s.Login(ctx, "1.1.1.1", "op", "linuxpassword"); err != ErrBadCredentials || l.checks != 0 {
		t.Fatal(err, l.checks)
	}
	tok, u, err := s.Login(ctx, "1.1.1.1", "admin", "password123")
	if err != nil || u.Linux {
		t.Fatal(u, err)
	}
	if err := s.ChangePassword(ctx, "1.1.1.1", u, "password123", "password456", tok); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Login(ctx, "1.1.1.1", "admin", "password456"); err != nil || l.checks != 0 || l.pw != "linuxpassword" {
		t.Fatal(err, l)
	}
}
