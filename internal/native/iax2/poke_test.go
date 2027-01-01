package iax2

import (
	"bytes"
	"log/slog"
	"net/netip"
	"strings"
	"testing"
	"time"
)

// expectPong reads the answer to a POKE sent from call src at ts.
func expectPong(t *testing.T, r *rawCaller, src uint16, ts uint32) {
	t.Helper()
	f := r.recv(waitLong)
	if f == nil || f.Type != TypeIAX || f.Subclass != CmdPong || f.DstCall != src || f.TS != ts || len(f.Data) != 0 {
		t.Fatalf("answer %+v, want a PONG", f)
	}
}

// A POKE is answered without a call, also while a call is up, and within
// the rate limit of its source.
func TestServerPoke(t *testing.T) {
	s := startServer(t, func(c *ServerConfig) { c.Limits = Limits{PerIPBurst: 4, PerIPEvery: time.Hour} })
	r := newRawCaller(t, s.Addr())
	poke := FullFrame{SrcCall: 7, TS: 42, Type: TypeIAX, Subclass: CmdPoke}
	r.write(poke)
	expectPong(t, r, 7, 42)

	if _, err := dialServer(t, s, "1999"); err != nil { // two NEWs
		t.Fatal(err)
	}
	s.nextCall(t)
	r.write(poke)
	expectPong(t, r, 7, 42)

	r.write(poke)
	if f := r.recv(quiet); f != nil {
		t.Fatalf("answered over the rate limit: %+v", f)
	}
	if st := s.Stats(); st.Pokes != 2 || st.RateLimited != 1 || st.Accepted != 1 {
		t.Fatalf("stats %+v", st)
	}
}

// What the server ignores is in the log, each kind once.
func TestServerNotesIgnored(t *testing.T) {
	var buf bytes.Buffer
	s := newServer(ServerConfig{LocalNode: "2000", Logger: slog.New(slog.NewTextHandler(&buf, nil))}, &countingWriter{})
	defer s.cancel()
	from := netip.MustParseAddrPort("192.0.2.7:4569")
	noToken := newIEs("1999", nil, false)
	data, err := noToken.Encode()
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		for _, f := range []FullFrame{
			{SrcCall: 8, Type: TypeIAX, Subclass: CmdNew, Data: data},
			{SrcCall: 9, Type: TypeIAX, Subclass: CmdQuelch},
		} {
			b, _ := f.Append(nil)
			s.handle(b, from)
		}
		s.handle([]byte{1}, from)
	}
	for _, want := range []string{"ignored a call without call token support", "ignored a frame for no call", "not IAX2"} {
		if n := strings.Count(buf.String(), want); n != 1 {
			t.Errorf("%q logged %d times, want once:\n%s", want, n, buf.String())
		}
	}
}

// The port of our own call answers a POKE from the far node's address.
func TestCallPoke(t *testing.T) {
	c, _, _ := simpleCall(t, nil)
	r := newRawCaller(t, c.LocalAddr())
	r.write(FullFrame{SrcCall: 7, TS: 42, Type: TypeIAX, Subclass: CmdPoke})
	expectPong(t, r, 7, 42)
	select {
	case <-c.Done():
		t.Fatal("a POKE ended our call")
	default:
	}
}
