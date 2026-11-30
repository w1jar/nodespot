package rf

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// reflFake is a reflector mode: a fakeMode with a link.
type reflFake struct {
	*fakeMode
	mu     sync.Mutex
	linked string
}

func (m *reflFake) Status() mode.Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.linked == "" {
		return mode.Status{Mode: m.name}
	}
	return mode.Status{Mode: m.name, Target: &mode.Target{ID: m.linked}}
}
func (m *reflFake) set(ref string) error { m.mu.Lock(); m.linked = ref; m.mu.Unlock(); return nil }
func (m *reflFake) ref() string          { m.mu.Lock(); defer m.mu.Unlock(); return m.linked }

func newRouterT(t *testing.T, reflOnly bool) (*Router, *fakeMode, *reflFake, *clock) {
	t.Helper()
	net := newFakeMode("bm")
	refl := &reflFake{fakeMode: newFakeMode("ysf")}
	clk := &clock{t: time.Unix(1000, 0)}
	rt := Route{Slot: 2, Refl: refl, Reflector: "12345", ReflectorTG: DefaultReflectorTG, DialPrefix: DefaultDialPrefix,
		UnlinkTG: DefaultUnlinkTG, Stick: 15 * time.Second, Link: refl.set, Unlink: func() error { return refl.set("") },
		CallOf: func(id uint32) string {
			if id == 1234567 {
				return "N0CALL"
			}
			return ""
		},
		IDOf: func(c string) uint32 {
			if c == "N1CALL" {
				return 2345678
			}
			return 0
		},
		StationID: 1234567, Now: clk.Now}
	if !reflOnly {
		rt.Net = net
	}
	r := NewRouter(rt)
	r.SetFrames(true)
	t.Cleanup(func() { r.SetFrames(false) })
	return r, net, refl, clk
}

func rfCall(t *testing.T, r *Router, tg uint32, private bool) error {
	t.Helper()
	err := r.SendHeader(network.CallHeader{SrcID: 1234567, Src: "1234567", TG: tg, Private: private, Slot: 2})
	if err == nil {
		_ = r.SendFrame(network.VoiceFrame{Data: ambe(1)})
		_ = r.EndFrames()
	}
	return err
}

func TestRouterTalkgroups(t *testing.T) {
	r, net, refl, clk := newRouterT(t, false)
	// A talkgroup goes to the network as it is.
	if err := rfCall(t, r, 91, false); err != nil {
		t.Fatal(err)
	}
	if h := recv(t, net.hdrs, "net header"); h.TG != 91 {
		t.Fatalf("net header %+v", h)
	}
	recv(t, net.voice, "net voice")
	recv(t, net.ends, "net end")
	clk.add(20 * time.Second)

	// The UI talkgroup links the UI's reflector; the caller is named by callsign.
	if err := rfCall(t, r, 7, false); err != nil {
		t.Fatal(err)
	}
	if refl.ref() != "12345" {
		t.Fatalf("linked %q", refl.ref())
	}
	if h := recv(t, refl.hdrs, "refl header"); h.Src != "N0CALL" || h.SrcID != 0 || h.TG != 0 {
		t.Fatalf("reflector header %+v", h)
	}
	recv(t, refl.voice, "refl voice")
	recv(t, refl.ends, "refl end")

	// Prefix + number links another reflector.
	if err := rfCall(t, r, 754321, false); err != nil {
		t.Fatal(err)
	}
	if refl.ref() != "54321" {
		t.Fatalf("dial linked %q", refl.ref())
	}
	recv(t, refl.hdrs, "dial header")
	if st := r.RouteStatus(); st.Reflector != "54321" || st.LinkTG != 754321 || st.Owner != "ysf" {
		t.Fatalf("status %+v", st)
	}
	// The link persists: a call to its talkgroup goes there, no relink.
	if err := rfCall(t, r, 754321, false); err != nil {
		t.Fatal(err)
	}
	recv(t, refl.hdrs, "linked header")

	// The echo test and private calls are the network's.
	for _, c := range []struct {
		tg      uint32
		private bool
	}{{EchoTG, true}, {EchoTG, false}, {5000, true}} {
		if err := rfCall(t, r, c.tg, c.private); err != nil {
			t.Fatal(err)
		}
		if h := recv(t, net.hdrs, "special"); h.TG != c.tg || h.Private != c.private {
			t.Fatalf("special %+v", h)
		}
	}
	// Unlink: consumed while linked, then the network's own unlink.
	if err := rfCall(t, r, 4000, false); !errors.Is(err, mode.ErrCallConsumed) {
		t.Fatalf("unlink: %v", err)
	}
	if refl.ref() != "" {
		t.Fatal("still linked")
	}
	if err := rfCall(t, r, 4000, false); err != nil {
		t.Fatal(err)
	}
	if h := recv(t, net.hdrs, "net unlink"); h.TG != 4000 {
		t.Fatalf("net unlink %+v", h)
	}
}

func TestRouterNoReflectorChosen(t *testing.T) {
	net := newFakeMode("bm")
	refl := &reflFake{fakeMode: newFakeMode("nxdn")}
	r := NewRouter(Route{Slot: 1, Net: net, Refl: refl, ReflectorTG: 7, DialPrefix: 7, UnlinkTG: 4000, Link: refl.set})
	if err := r.SendHeader(network.CallHeader{TG: 7}); !errors.Is(err, ErrNoReflector) {
		t.Fatalf("err %v", err)
	}
	// NXDN reflector numbers dial zero-padded: TG 10 is 700010.
	if err := r.SendHeader(network.CallHeader{TG: 700010}); err != nil {
		t.Fatal(err)
	}
	if refl.ref() != "10" {
		t.Fatalf("linked %q", refl.ref())
	}
}

func TestRouterStick(t *testing.T) {
	r, net, refl, clk := newRouterT(t, false)
	_ = refl.set("12345")
	net.header(1, 3100000)
	if ev := recv(t, r.RecvFrames(), "net header"); ev.Kind != mode.FrameHeader || ev.Header.TG != 91 {
		t.Fatalf("%+v", ev)
	}
	net.frame(1, 0)
	recv(t, r.RecvFrames(), "net voice")
	net.end(1)
	recv(t, r.RecvFrames(), "net end")

	// Within the stick time a reflector call is dropped, frames and all.
	clk.add(10 * time.Second)
	refl.recv <- mode.FrameEvent{Kind: mode.FrameHeader, Call: 5, Header: network.CallHeader{Call: 5, Src: "N1CALL"}}
	refl.frame(5, 0)
	refl.end(5)
	waitDrop(t, r, 1)
	none(t, r.RecvFrames(), "dropped call")
	if st := r.RouteStatus(); st.Owner != "bm" || st.LastDrop == "" {
		t.Fatalf("status %+v", st)
	}

	// After it, the reflector call passes, mapped for the radio.
	clk.add(6 * time.Second)
	refl.recv <- mode.FrameEvent{Kind: mode.FrameHeader, Call: 6, Header: network.CallHeader{Call: 6, Src: "N1CALL"}}
	ev := recv(t, r.RecvFrames(), "refl header")
	if h := ev.Header; h.SrcID != 2345678 || h.TG != DefaultReflectorTG || h.Slot != 2 || h.Private || h.Call != ev.Call {
		t.Fatalf("mapped header %+v", h)
	}
	refl.frame(6, 1)
	if f := recv(t, r.RecvFrames(), "refl voice"); f.Call != ev.Call {
		t.Fatalf("voice call %d, want %d", f.Call, ev.Call)
	}

	// An RF key-up takes the slot for its destination at once.
	if err := rfCall(t, r, 91, false); err != nil {
		t.Fatal(err)
	}
	recv(t, net.hdrs, "net header")
	if st := r.RouteStatus(); st.Owner != "bm" {
		t.Fatalf("owner %q after RF", st.Owner)
	}
	refl.end(6)
	recv(t, r.RecvFrames(), "refl end")
	refl.recv <- mode.FrameEvent{Kind: mode.FrameHeader, Call: 7, Header: network.CallHeader{Call: 7, Src: "N1CALL"}}
	waitDrop(t, r, 2)
}

func waitDrop(t *testing.T, r *Router, n uint64) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for r.RouteStatus().Dropped < n {
		if time.Now().After(deadline) {
			t.Fatalf("dropped %d, want %d", r.RouteStatus().Dropped, n)
		}
		time.Sleep(time.Millisecond)
	}
	time.Sleep(10 * time.Millisecond) // let the dropped call's frames through the merge
}

func TestRouterReflectorSlot(t *testing.T) {
	r, _, refl, _ := newRouterT(t, true)
	if r.Name() != "ysf" {
		t.Fatalf("name %q", r.Name())
	}
	// Every call goes to the reflector; the first links the UI's.
	if err := rfCall(t, r, 91, false); err != nil {
		t.Fatal(err)
	}
	if refl.ref() != "12345" {
		t.Fatalf("linked %q", refl.ref())
	}
	recv(t, refl.hdrs, "refl header")
	if err := rfCall(t, r, 4000, false); !errors.Is(err, mode.ErrCallConsumed) || refl.ref() != "" {
		t.Fatalf("unlink: %v, linked %q", err, refl.ref())
	}
}

func TestDial(t *testing.T) {
	for _, c := range []struct {
		prefix uint32
		ref    string
		tg     uint32
		ok     bool
	}{{7, "12345", 712345, true}, {7, "10", 700010, true}, {167, "77215", 16777215, true}, {167, "77216", 0, false}, {7, "123456", 0, false}, {7, "0", 0, false}, {0, "1", 0, false}} {
		tg, ok := Dial(c.prefix, c.ref)
		if ok != c.ok || (ok && tg != c.tg) {
			t.Errorf("Dial(%d, %q) = %d %v", c.prefix, c.ref, tg, ok)
		}
		if ok && Dialed(c.prefix, tg) != stripZeros(c.ref) {
			t.Errorf("Dialed(%d, %d) = %q", c.prefix, tg, Dialed(c.prefix, tg))
		}
	}
	if Dialed(7, 91) != "" || Dialed(7, 700000) != "" || Dialed(7, 812345) != "" {
		t.Error("Dialed matched a plain talkgroup")
	}
}

func stripZeros(s string) string {
	for len(s) > 1 && s[0] == '0' {
		s = s[1:]
	}
	return s
}

func TestShare(t *testing.T) {
	m := newFakeMode("tgif")
	views := Share(m, []int{1, 2})
	v1, v2 := views[0], views[1]
	v1.SetFrames(true)
	v2.SetFrames(true)
	if on := recv(t, m.frames, "frames on"); !on {
		t.Fatal("frames off")
	}
	none(t, m.frames, "second SetFrames")

	// Network calls go to their slot; one with no slot to the last.
	m.recv <- mode.FrameEvent{Kind: mode.FrameHeader, Call: 1, Header: network.CallHeader{Call: 1, SrcID: 2345678, TG: 1997, Slot: 1}}
	m.frame(1, 0)
	m.end(1)
	if ev := recv(t, v1.RecvFrames(), "slot 1 header"); ev.Header.Slot != 1 {
		t.Fatalf("%+v", ev)
	}
	recv(t, v1.RecvFrames(), "slot 1 voice")
	recv(t, v1.RecvFrames(), "slot 1 end")
	m.header(2, 2345678)
	recv(t, v2.RecvFrames(), "slot 2 header")
	none(t, v1.RecvFrames(), "slot 1 event")

	// An RF call goes out on its slot; the other slot waits for it.
	if err := v1.SendHeader(network.CallHeader{TG: 1997}); err != nil {
		t.Fatal(err)
	}
	if h := recv(t, m.hdrs, "header"); h.Slot != 1 {
		t.Fatalf("slot %d", h.Slot)
	}
	if err := v2.SendHeader(network.CallHeader{TG: 1998}); !errors.Is(err, ErrSlotBusy) {
		t.Fatalf("other slot: %v", err)
	}
	_ = v1.EndFrames()
	recv(t, m.ends, "end")
	if err := v2.SendHeader(network.CallHeader{TG: 1998}); err != nil {
		t.Fatal(err)
	}
	if h := recv(t, m.hdrs, "header"); h.Slot != 2 {
		t.Fatalf("slot %d", h.Slot)
	}
	v1.SetFrames(false)
	none(t, m.frames, "frames off while slot 2 is linked")
	v2.SetFrames(false)
	if on := recv(t, m.frames, "frames off"); on {
		t.Fatal("frames on")
	}
}

// A router linked to the endpoint carries an RF call to the reflector and a
// reflector call to the radio.
func TestRouterOnEndpoint(t *testing.T) {
	h := start(t, 2, Config{})
	r, _, refl, _ := newRouterT(t, false)
	_ = refl.set("12345")
	if err := h.e.Link(1, r); err != nil {
		t.Fatal(err)
	}
	h.sink.Header(network.CallHeader{Call: 1, Src: "1234567", SrcID: 1234567, TG: 7, Slot: 1})
	h.sync()
	if hd := recv(t, refl.hdrs, "refl header"); hd.Src != "N0CALL" {
		t.Fatalf("%+v", hd)
	}
}
