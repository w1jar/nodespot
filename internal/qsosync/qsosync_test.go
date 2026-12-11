package qsosync

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/store"
)

func newService(t *testing.T) (*Service, *time.Time) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	now := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	return &Service{Store: st, Name: func() string { return "host" }, Now: func() time.Time { return now }}, &now
}

func TestCode(t *testing.T) {
	s, _ := newService(t)
	c, err := s.NewCode()
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Code) != 20 || NormalizeCode(c.Code) != c.Code {
		t.Fatalf("code %q", c.Code)
	}
	if NormalizeCode("o0-Il1 ab\tc") != "00111ABC" {
		t.Fatal(NormalizeCode("o0-Il1 ab\tc"))
	}
}

func TestPairSingleUse(t *testing.T) {
	s, _ := newService(t)
	c, _ := s.NewCode()
	tok, host, err := s.Pair(c.Code, " node-b\n")
	if err != nil || len(tok) != 64 || host != "host" {
		t.Fatalf("pair: %q %q %v", tok, host, err)
	}
	if _, _, err := s.Pair(c.Code, "again"); !errors.Is(err, ErrBadCode) {
		t.Fatalf("second use: %v", err)
	}
	id, ok := s.Authenticate(tok)
	if !ok || id == "" {
		t.Fatal("token refused")
	}
	if _, ok := s.Authenticate(tok[:63] + "x"); ok {
		t.Fatal("wrong token accepted")
	}
	if _, ok := s.Authenticate(""); ok {
		t.Fatal("empty token accepted")
	}
	st, err := s.Status()
	if err != nil || len(st.Host.Clients) != 1 || st.Host.Clients[0].Name != "node-b" || st.Host.Code != nil {
		t.Fatalf("status %+v %v", st.Host, err)
	}
	if err := s.RevokeClients(); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Authenticate(tok); ok {
		t.Fatal("revoked token accepted")
	}
}

func TestPairWrongCodesVoid(t *testing.T) {
	s, _ := newService(t)
	c, _ := s.NewCode()
	for i := 0; i < codeMaxWrong; i++ {
		if _, _, err := s.Pair("AAAAAAAAAAAAAAAAAAAA", "x"); !errors.Is(err, ErrBadCode) {
			t.Fatal(err)
		}
	}
	if _, _, err := s.Pair(c.Code, "x"); !errors.Is(err, ErrBadCode) {
		t.Fatalf("code still works after %d wrong tries: %v", codeMaxWrong, err)
	}
}

func TestPairExpires(t *testing.T) {
	s, now := newService(t)
	c, _ := s.NewCode()
	*now = now.Add(codeTTL)
	if _, _, err := s.Pair(c.Code, "x"); !errors.Is(err, ErrBadCode) {
		t.Fatalf("expired code: %v", err)
	}
}

func TestSyncNotPaired(t *testing.T) {
	s, _ := newService(t)
	if err := s.SyncNow(t.Context()); !errors.Is(err, ErrNotPaired) {
		t.Fatalf("SyncNow unpaired: %v", err)
	}
}
