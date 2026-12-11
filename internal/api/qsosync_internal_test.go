package api

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/auth"
	"github.com/w1jar/nodespot/internal/qsolog"
	"github.com/w1jar/nodespot/internal/qsosync"
	"github.com/w1jar/nodespot/internal/store"
)

type syncNode struct {
	st  *store.Store
	q   *qsosync.Service
	srv *httptest.Server
}

func newSyncNode(t *testing.T, name string, useTLS bool) *syncNode {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir + "/nodespot.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	as, err := auth.NewService(st, dir)
	if err != nil {
		t.Fatal(err)
	}
	q := &qsosync.Service{Store: st, Name: func() string { return name }}
	s := New(Deps{Store: st, Auth: as, QSOSync: q, Logger: log.New(io.Discard, "", 0)})
	var hs *httptest.Server
	if useTLS {
		hs = httptest.NewTLSServer(s.Handler())
	} else {
		hs = httptest.NewServer(s.Handler())
	}
	t.Cleanup(hs.Close)
	return &syncNode{st: st, q: q, srv: hs}
}

func logQSO(t *testing.T, st *store.Store, call string, on time.Time) qsolog.QSO {
	t.Helper()
	off := on.Add(3 * time.Minute)
	q := qsolog.QSO{Call: call, TimeOn: on, TimeOff: &off, Mode: "bm", TG: "91", Band: "70cm", RSTSent: "59", RSTRcvd: "59"}
	if err := q.Normalize(); err != nil {
		t.Fatal(err)
	}
	got, err := st.AddQSO(q, false)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func calls(t *testing.T, st *store.Store) string {
	t.Helper()
	qs, _, err := st.ListQSOs(qsolog.Filter{}, 1000, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, q := range qs {
		out = append(out, q.Call+"/"+q.Notes)
	}
	// ListQSOs orders by time; good enough to compare two logs.
	return strings.Join(out, ",")
}

func TestQSOSyncTwoNodes(t *testing.T) {
	for _, tls := range []bool{true, false} {
		t.Run(map[bool]string{true: "https", false: "http"}[tls], func(t *testing.T) {
			a := newSyncNode(t, "node-a", tls)
			b := newSyncNode(t, "node-b", tls)
			base := time.Now().UTC().Add(-time.Hour).Truncate(time.Minute)
			logQSO(t, a.st, "N0AAA", base)
			shared := logQSO(t, a.st, "N0SAME", base.Add(10*time.Minute))
			logQSO(t, b.st, "N0BBB", base.Add(5*time.Minute))
			logQSO(t, b.st, "N0SAME", base.Add(10*time.Minute).Add(20*time.Second)) // the same contact, logged on both

			code, err := a.q.NewCode()
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			if err := b.q.Connect(ctx, a.srv.URL, "x"+code.Code[1:]); err == nil {
				t.Fatal("a wrong code paired")
			}
			grouped := strings.ToLower(code.Code[:4] + "-" + code.Code[4:8] + " " + code.Code[8:])
			if err := b.q.Connect(ctx, a.srv.URL, grouped); err != nil {
				t.Fatal(err)
			}
			if err := b.q.Connect(ctx, a.srv.URL, code.Code); err == nil {
				t.Fatal("a code paired twice")
			}
			st, _ := b.q.Status()
			if st.Client == nil || st.Client.HostName != "node-a" || st.Client.Encrypted != tls {
				t.Fatalf("client status %+v", st.Client)
			}
			sync := func() {
				t.Helper()
				if err := b.q.SyncNow(ctx); err != nil {
					t.Fatal(err)
				}
			}
			sync()
			sync()
			if ca, cb := calls(t, a.st), calls(t, b.st); ca != cb || strings.Count(ca, "N0SAME") != 1 || !strings.Contains(ca, "N0AAA") || !strings.Contains(ca, "N0BBB") {
				t.Fatalf("logs differ after sync:\nA %s\nB %s", ca, cb)
			}
			// An edit on A and a delete on B travel.
			got, _ := a.st.GetQSO(shared.ID)
			got.Notes = "edited"
			time.Sleep(5 * time.Millisecond)
			if _, err := a.st.UpdateQSO(got, true); err != nil {
				t.Fatal(err)
			}
			qs, _, _ := b.st.ListQSOs(qsolog.Filter{Call: "N0AAA"}, 10, 0)
			if len(qs) != 1 {
				t.Fatalf("B has %d N0AAA", len(qs))
			}
			if err := b.st.DeleteQSO(qs[0].ID); err != nil {
				t.Fatal(err)
			}
			sync()
			sync()
			ca, cb := calls(t, a.st), calls(t, b.st)
			if ca != cb || strings.Contains(ca, "N0AAA") || !strings.Contains(ca, "N0SAME/edited") {
				t.Fatalf("after edit and delete:\nA %s\nB %s", ca, cb)
			}
			// Both nodes offer every QSO for export, A's edit included.
			for _, n := range []*syncNode{a, b} {
				ex, err := n.st.ExportQSOs(qsolog.Filter{SinceExport: true}, false)
				if err != nil {
					t.Fatal(err)
				}
				var got []string
				for _, q := range ex {
					got = append(got, q.Call)
				}
				if strings.Join(got, ",") != "N0BBB,N0SAME" {
					t.Fatalf("offered for export: %v", got)
				}
			}
			// The host lists the client; revoking stops the sync.
			hs, _ := a.q.Status()
			if len(hs.Host.Clients) != 1 || hs.Host.Clients[0].Name != "node-b" || hs.Host.Clients[0].LastSeen == nil {
				t.Fatalf("host clients %+v", hs.Host.Clients)
			}
			if err := a.q.RevokeClients(); err != nil {
				t.Fatal(err)
			}
			if err := b.q.SyncNow(ctx); err == nil || !strings.Contains(err.Error(), "pair again") {
				t.Fatalf("sync after revoke: %v", err)
			}
		})
	}
}

func TestQSOSyncEndpointsNeedToken(t *testing.T) {
	a := newSyncNode(t, "node-a", false)
	for _, tc := range []struct{ method, path, auth string }{
		{"GET", "/api/qsosync/changes?since=0", ""},
		{"GET", "/api/qsosync/changes?since=0", "Bearer nope"},
		{"POST", "/api/qsosync/changes", "Bearer nope"},
		{"GET", "/api/qsosync", "Bearer nope"},
		{"POST", "/api/qsosync/code", ""},
	} {
		req, _ := http.NewRequest(tc.method, a.srv.URL+tc.path, strings.NewReader(`{}`))
		req.Header.Set(auth.CSRFHeader, "1")
		if tc.auth != "" {
			req.Header.Set("Authorization", tc.auth)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s %s (%q): %d, want 401", tc.method, tc.path, tc.auth, resp.StatusCode)
		}
	}
	// Wrong pairing codes are rate limited per IP.
	if _, err := a.q.NewCode(); err != nil {
		t.Fatal(err)
	}
	last := 0
	for i := 0; i < 7; i++ {
		req, _ := http.NewRequest("POST", a.srv.URL+"/api/qsosync/pair", strings.NewReader(`{"code":"AAAAAAAAAAAAAAAAAAAA","name":"x"}`))
		req.Header.Set(auth.CSRFHeader, "1")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		last = resp.StatusCode
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("after 7 wrong codes: %d, want 429", last)
	}
}

func TestQSOSyncPinnedCertificate(t *testing.T) {
	a := newSyncNode(t, "node-a", true)
	b := newSyncNode(t, "node-b", true)
	code, _ := a.q.NewCode()
	ctx := context.Background()
	if err := b.q.Connect(ctx, a.srv.URL, code.Code); err != nil {
		t.Fatal(err)
	}
	// Another server with another certificate (httptest's TLS servers all share one) must be refused.
	other := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	other.TLS = &tls.Config{Certificates: []tls.Certificate{selfSigned(t)}}
	other.StartTLS()
	t.Cleanup(other.Close)
	a.srv.Close()
	st, _ := b.q.Status()
	if !st.Client.Encrypted {
		t.Fatal("not pinned")
	}
	// Point the client at the impostor by changing the stored URL.
	v, _ := b.st.GetSetting("qsosync.client")
	v = strings.Replace(v, strings.TrimPrefix(a.srv.URL, "https://"), strings.TrimPrefix(other.URL, "https://"), 1)
	if err := b.st.SetSetting("qsosync.client", v); err != nil {
		t.Fatal(err)
	}
	err := b.q.SyncNow(ctx)
	if err == nil || !strings.Contains(err.Error(), "certificate has changed") {
		t.Fatalf("sync with another certificate: %v", err)
	}
}

func TestQSOSyncNormalizeURL(t *testing.T) {
	for in, want := range map[string]string{
		"192.0.2.10":              "https://192.0.2.10:8443",
		"https://192.0.2.10":      "https://192.0.2.10:8443",
		"http://192.0.2.10":       "http://192.0.2.10",
		"http://192.0.2.10:8080/": "http://192.0.2.10:8080",
		"node.local:443":          "https://node.local:443",
		" https://[2001:db8::1] ": "https://[2001:db8::1]:8443",
	} {
		if got, err := qsosync.NormalizeURL(in); err != nil || got != want {
			t.Errorf("%q: %q %v, want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "ftp://x", "http://user:pw@x", "http://x/api", "https://x?y=1", "http://"} {
		if got, err := qsosync.NormalizeURL(bad); err == nil {
			t.Errorf("%q accepted as %q", bad, got)
		}
	}
	if got := qsosync.NormalizeCode("ab-cd ef oil"); got != "ABCDEF011" {
		t.Errorf("NormalizeCode: %q", got)
	}
}

func selfSigned(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(2), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}
