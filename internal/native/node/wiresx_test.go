package node

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/ysf/wiresx"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/mode/modetest"
	"github.com/w1jar/nodespot/internal/native/radio"
)

// wxRF is a slotRF that offers Wires-X, as the endpoint of a YSF hat does.
type wxRF struct {
	slotRF
	wmu   sync.Mutex
	hook  func(uint64, wiresx.Request)
	token uint64
	got   chan wxAnswer
}

type wxAnswer struct {
	token  uint64
	frames [][]byte
	at     time.Time
}

func (r *wxRF) SetWiresX(f func(uint64, wiresx.Request)) {
	r.wmu.Lock()
	r.hook = f
	r.wmu.Unlock()
}

func (r *wxRF) WiresXReply(_ context.Context, token uint64, frames [][]byte) error {
	r.got <- wxAnswer{token, frames, time.Now()}
	return nil
}

type wxTest struct {
	*Engine
	t     *testing.T
	rf    *wxRF
	fmu   sync.Mutex
	fakes map[string]*modetest.Fake
	favs  map[string][]DialRoom
	rooms map[string][]DialRoom
}

func (w *wxTest) fake(name string) *modetest.Fake {
	w.fmu.Lock()
	defer w.fmu.Unlock()
	return w.fakes[name]
}

func newWXEngine(t *testing.T, set func(*Config)) *wxTest {
	t.Helper()
	after, decide := wxReplyAfter, wxDecide
	wxReplyAfter, wxDecide = 10*time.Millisecond, 400*time.Millisecond
	w := &wxTest{t: t, rf: &wxRF{got: make(chan wxAnswer, 4)}, fakes: map[string]*modetest.Fake{},
		favs: map[string][]DialRoom{}, rooms: map[string][]DialRoom{}}
	w.rf.slots = []int{1, 2}
	cfg := quietConfig()
	cfg.Station.Callsign = "N0CALL"
	cfg.Modes[mode.TGIF] = mode.Settings{Values: map[string]string{"dmr_id": "1234567", "password": "test-secret"}}
	set(cfg)
	mc := &MMDVMConfig{RXFreqHz: 441000000, HatMode: HatYSF, ExperimentalModes: true}
	cfg.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: mc}
	iface, _ := radio.Resolve(radio.PresetMMDVM, radio.Overrides{}, false)
	e, err := New(cfg, Options{Radio: radio.NewFake(), RadioInfo: radio.Info{Interface: iface},
		Modem: &testModem{st: radio.ModemStatus{Open: true}}, ModemConfig: mc.ResolvedFor(cfg.Station), RF: w.rf, Now: time.Now,
		Favorites: func(m string) []DialRoom { return w.favs[m] },
		Rooms:     func(m string) []DialRoom { return w.rooms[m] },
		Callers: func(id uint32, _ string) (Person, bool) {
			if id == 7654321 {
				return Person{Callsign: "N0FRND"}, true
			}
			return Person{}, false
		},
		Build: func(n string, _ mode.Env, _ mode.Settings) (mode.Mode, error) {
			w.fmu.Lock()
			defer w.fmu.Unlock()
			f := modetest.New(n)
			w.fakes[n] = f
			if n == mode.BM || n == mode.TGIF || n == mode.YSF || n == mode.NXDN {
				return &frameFake{Fake: f, ch: make(chan mode.FrameEvent, 4)}, nil
			}
			return f, nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	w.Engine = e
	if err := e.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		e.Close()
		wxReplyAfter, wxDecide = after, decide
	})
	return w
}

// use makes name the active mode.
func (w *wxTest) use(name string) {
	w.t.Helper()
	if err := w.Select(context.Background(), name, nil); err != nil {
		w.t.Fatal(err)
	}
}

// answer sends a command through the hook and returns the frames sent back.
func (w *wxTest) answer(r wiresx.Request) wxAnswer {
	w.t.Helper()
	if r.Source == "" {
		r.Source = "N0CALL"
	}
	w.rf.wmu.Lock()
	hook := w.rf.hook
	w.rf.token++
	token := w.rf.token
	w.rf.wmu.Unlock()
	if hook == nil {
		w.t.Fatal("no Wires-X hook")
	}
	hook(token, r)
	select {
	case a := <-w.rf.got:
		if a.token != token {
			w.t.Fatalf("answer to %d, want %d", a.token, token)
		}
		return a
	case <-time.After(5 * time.Second):
		w.t.Fatal("no answer")
		return wxAnswer{}
	}
}

// status is what a Find, Connect or Disconnect reply says: its state digit,
// the room number and the room's name.
func (w *wxTest) status(r wiresx.Request) string {
	w.t.Helper()
	if r.Source == "" {
		r.Source = "N0CALL"
	}
	m := w.wiresXAnswer(r)
	if m == nil {
		return "none"
	}
	return statusText(m)
}

func statusText(m []byte) string {
	s := string(m[35:])
	if len(s) < 22 {
		return strings.TrimSpace(s[:1])
	}
	return strings.TrimSpace(s[:1] + " " + s[1:6] + " " + strings.TrimSpace(s[6:22]))
}

func connect(room string) wiresx.Request { return wiresx.Request{Kind: wiresx.Connect, Room: room} }

func ysfActive(c *Config) {
	c.Modes[mode.YSF] = mode.Settings{Reflectors: []mode.Target{{ID: "00007", Name: "Test seven"}, {ID: "12345", Name: "Test net"}}}
}

func TestWiresXLinks(t *testing.T) {
	w := newWXEngine(t, ysfActive)
	w.use(mode.YSF)
	find := wiresx.Request{Kind: wiresx.Find}
	if s := w.status(find); !strings.HasPrefix(s, "2") {
		t.Fatalf("find with nothing linked: %q", s)
	}
	// 7 is the talk-through talkgroup of a DMR radio, and a room here.
	for _, room := range []string{"00007", "12345"} {
		if s := w.status(connect(room)); !strings.HasPrefix(s, "3 "+room) {
			t.Fatalf("connect to %s: %q", room, s)
		}
		if got := w.fake(mode.YSF).Status().Target; got == nil || got.ID != room {
			t.Fatalf("linked to %v, want %s", got, room)
		}
		if s := w.status(find); !strings.HasPrefix(s, "3 "+room) {
			t.Fatalf("find after %s: %q", room, s)
		}
	}
	if s := w.status(wiresx.Request{Kind: wiresx.Disconnect}); !strings.HasPrefix(s, "2") {
		t.Fatalf("disconnect: %q", s)
	}
	if got := w.fake(mode.YSF).Status().Target; got != nil {
		t.Fatalf("still linked to %v", got)
	}
	if s := w.status(wiresx.Request{Kind: wiresx.Disconnect}); !strings.HasPrefix(s, "2") {
		t.Fatalf("second disconnect: %q", s)
	}
	w.status(connect("12345"))
	if s := w.status(connect("04000")); !strings.HasPrefix(s, "2") || w.fake(mode.YSF).Status().Target != nil {
		t.Fatalf("connect to the unlink code: %q", s)
	}
	// A number that is no reflector of the lists.
	if s := w.status(connect("54321")); !strings.HasPrefix(s, "0") {
		t.Fatalf("connect to an unknown reflector: %q", s)
	}
	if s := w.status(connect("00000")); !strings.HasPrefix(s, "0") {
		t.Fatalf("connect to 0: %q", s)
	}
}

func TestWiresXLinkFails(t *testing.T) {
	w := newWXEngine(t, ysfActive)
	w.use(mode.YSF)
	f := w.fake(mode.YSF)
	f.ConnectFn = func(mode.Target) error { return errors.New("no such reflector") }
	if s := w.status(connect("12345")); !strings.HasPrefix(s, "0") {
		t.Fatalf("failed connect: %q", s)
	}
	// A link that is not up in time is not answered; Find node then says busy.
	f.ConnectFn = func(mode.Target) error {
		time.Sleep(2 * wxDecide)
		return nil
	}
	if a := w.answer(connect("12345")); a.frames != nil {
		t.Fatalf("a link still being made was answered with %d frames", len(a.frames))
	}
	waitFor(t, func() bool { return f.Status().State == mode.StateConnected })
	f.SetState(mode.StateConnecting, "", "")
	if s := w.status(wiresx.Request{Kind: wiresx.Find}); !strings.HasPrefix(s, "1") {
		t.Fatalf("find while connecting: %q", s)
	}
}

func TestWiresXSwitchesModes(t *testing.T) {
	w := newWXEngine(t, func(c *Config) { ysfActive(c); c.DialPlan.SwitchIDs = []uint32{7654321} })
	w.use(mode.YSF)
	code := func(name string) string { return fmt.Sprintf("%05d", w.DialPlan().Code(name)) }
	req := func(name, from string) wiresx.Request {
		r := connect(code(name))
		r.Source = from
		return r
	}
	for _, from := range []string{"N0BODY", "N0CAL"} {
		if s := w.status(req(mode.TGIF, from)); !strings.HasPrefix(s, "0") || w.activeModeName() != mode.YSF {
			t.Fatalf("switch by %s: %q, now %s", from, s, w.activeModeName())
		}
	}
	// Anyone may link within the mode.
	r := connect("12345")
	r.Source = "N0BODY"
	if s := w.status(r); !strings.HasPrefix(s, "3 12345") {
		t.Fatalf("link by another station: %q", s)
	}
	for i, from := range []string{"N0CALL-RPT", "N0FRND"} {
		name := []string{mode.TGIF, mode.YSF}[i]
		if s := w.status(req(name, from)); !strings.HasPrefix(s, "3 "+code(name)) || w.activeModeName() != name {
			t.Fatalf("switch to %s by %s: %q, now %s", name, from, s, w.activeModeName())
		}
		// A radio that missed the answer finds the room it asked for.
		if s := w.status(wiresx.Request{Kind: wiresx.Find}); !strings.HasPrefix(s, "3 "+code(name)) {
			t.Fatalf("find after the switch: %q", s)
		}
	}
	w.status(req(mode.TGIF, "N0CALL"))
	if s := w.status(connect("00091")); !strings.HasPrefix(s, "3 00091") {
		t.Fatalf("talkgroup 91: %q", s)
	}
	if s := w.status(wiresx.Request{Kind: wiresx.Find}); !strings.HasPrefix(s, "3 00091") {
		t.Fatalf("find on talkgroup 91: %q", s)
	}
	// With switching off a code is a number like any other.
	off := false
	w.Engine.mu.Lock()
	w.Engine.cfg.DialPlan.ModeSwitch = &off
	w.Engine.mu.Unlock()
	if s := w.status(req(mode.YSF, "N0CALL")); !strings.HasPrefix(s, "3 "+code(mode.YSF)) || w.activeModeName() != mode.TGIF {
		t.Fatalf("code with switching off: %q, now %s", s, w.activeModeName())
	}
}

func TestWiresXEmptyCallsigns(t *testing.T) {
	w := newWXEngine(t, ysfActive)
	w.use(mode.YSF)
	w.Engine.mu.Lock()
	w.Engine.cfg.Station.Callsign = ""
	w.Engine.mu.Unlock()
	if w.wxMaySwitch("") || w.wxMaySwitch("N0CALL") {
		t.Fatal("a node with no callsign let a radio switch modes")
	}
}

func roomNumbers(l []wxRoom) (out []string) {
	for _, r := range l {
		out = append(out, r.room().ID)
	}
	return out
}

func TestWiresXFavorites(t *testing.T) {
	w := newWXEngine(t, ysfActive)
	w.use(mode.TGIF)
	favs := []DialRoom{{ID: "91", Name: "Wide"}, {ID: "310997", Name: "Net"}, {ID: "410997", Name: "Other net"}, {ID: "4000"}, {ID: "nothing"}}
	w.favs[mode.TGIF] = favs
	// 410997 takes the next number, as 310997 has 80997; 4000 is the unlink code.
	want := []string{"00091", "80997", "80998", "84000"}
	p := w.DialPlan()
	if got := roomNumbers(w.wxFavorites(p, mode.TGIF)); !slices.Equal(got, want) {
		t.Fatalf("rooms %v, want %v", got, want)
	}
	// The order of the favorites changes no number.
	rev := slices.Clone(favs)
	slices.Reverse(rev)
	w.favs[mode.TGIF] = rev
	got := roomNumbers(w.wxFavorites(p, mode.TGIF))
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("rooms %v, want %v", got, want)
	}
	for room, tg := range map[string]string{"80997": "310997", "80998": "410997", "84000": "4000"} {
		if s := w.status(connect(room)); !strings.HasPrefix(s, "3 "+room) {
			t.Fatalf("connect to %s: %q", room, s)
		}
		if to := w.fake(mode.TGIF).Status().Target; to == nil || to.ID != tg {
			t.Fatalf("room %s linked %v, want %s", room, to, tg)
		}
		if s := w.status(wiresx.Request{Kind: wiresx.Find}); !strings.HasPrefix(s, "3 "+room) {
			t.Fatalf("find on %s: %q", tg, s)
		}
	}
	// A talkgroup without a room number shows under the mode's code.
	if err := w.Select(context.Background(), mode.TGIF, &mode.Target{ID: "310998"}); err != nil {
		t.Fatal(err)
	}
	if s := w.status(wiresx.Request{Kind: wiresx.Find}); s != fmt.Sprintf("3 %05d TG 310998", p.Code(mode.TGIF)) {
		t.Fatalf("find on 310998: %q", s)
	}
}

// A radio links a room of a reflector (a DG-ID) by its favorite, which has a
// number of its own; the reflector's number links it without one.
func TestWiresXFavoriteDGID(t *testing.T) {
	w := newWXEngine(t, ysfActive)
	w.use(mode.YSF)
	w.favs[mode.YSF] = []DialRoom{{ID: "12345#22", Name: "Room 22"}, {ID: "12345#7", Name: "Room 7"}, {ID: "12345", Name: "All"}}
	if got := roomNumbers(w.wxFavorites(w.DialPlan(), mode.YSF)); !slices.Equal(got, []string{"82345", "82346", "12345"}) {
		t.Fatalf("rooms %v", got)
	}
	for _, c := range [][2]string{{"82345", "12345#22"}, {"12345", "12345"}, {"82346", "12345#7"}} {
		if s := w.status(connect(c[0])); !strings.HasPrefix(s, "3 "+c[0]) {
			t.Fatalf("connect to %s: %q", c[0], s)
		}
		if to := w.fake(mode.YSF).Status().Target; to == nil || to.ID != c[1] {
			t.Fatalf("room %s linked %v, want %s", c[0], to, c[1])
		}
		if s := w.status(wiresx.Request{Kind: wiresx.Find}); !strings.HasPrefix(s, "3 "+c[0]) {
			t.Fatalf("find on %s: %q", c[1], s)
		}
	}
}

func TestWiresXRooms(t *testing.T) {
	w := newWXEngine(t, ysfActive)
	w.use(mode.YSF)
	w.favs[mode.YSF] = []DialRoom{{ID: "54321", Name: "My reflector"}}
	w.rooms[mode.YSF] = []DialRoom{{ID: "12345", Name: "Test net again"}, {ID: "54321", Name: "X"}, {ID: "04000", Name: "Unlink"}, {ID: "host:42000", Name: "By address"}}
	for i := range 1200 {
		w.rooms[mode.YSF] = append(w.rooms[mode.YSF], DialRoom{ID: fmt.Sprint(20000 + i), Name: fmt.Sprintf("Room %d", i), Desc: "Somewhere"})
	}
	in := w.activeInstance()
	other := roomNumbers(w.wxRooms(in, false))
	if want := []string{"54321", "00007", "12345", "20000"}; !slices.Equal(other[:4], want) || len(other) != 1203 {
		t.Fatalf("%d rooms, first %v, want %v", len(other), other[:4], want)
	}
	own := roomNumbers(w.wxRooms(in, true))
	for _, m := range []string{mode.YSF, mode.TGIF} {
		if c := fmt.Sprintf("%05d", w.DialPlan().Code(m)); !slices.Contains(own, c) || slices.Contains(other, c) {
			t.Errorf("code %s of %s: for the station %v, for others %v", c, m, slices.Contains(own, c), slices.Contains(other, c))
		}
	}
	list := func(r wiresx.Request) []byte { r.Source = "N0BODY"; return w.wiresXAnswer(r) }
	page := func(m []byte) (n int) { return bytes.Count(m, []byte("Somewhere")) }
	if m := list(wiresx.Request{Kind: wiresx.List, Start: 40}); page(m) != wiresx.PageLen {
		t.Errorf("page of %d rooms", page(m))
	}
	if m := list(wiresx.Request{Kind: wiresx.List, Start: 990}); page(m) != 9 {
		t.Errorf("last page of %d rooms, want 9", page(m))
	}
	// A search reaches the rooms past the end of the list.
	if m := list(wiresx.Request{Kind: wiresx.Search, Text: "ROOM 1199"}); page(m) != 1 || !bytes.Contains(m, []byte("21199")) {
		t.Errorf("search: %q", m)
	}
	if m := list(wiresx.Request{Kind: wiresx.Category, IDs: []string{"20005", "99998", "20001"}}); page(m) != 2 ||
		bytes.Index(m, []byte("20005")) > bytes.Index(m, []byte("20001")) {
		t.Errorf("category: %q", m)
	}
}

func TestWiresXRoomsM17(t *testing.T) {
	w := newWXEngine(t, func(c *Config) { ysfActive(c); c.Modes[mode.M17] = mode.Settings{} })
	w.use(mode.M17)
	// XOR and XMR are the same keys.
	w.rooms[mode.M17] = []DialRoom{{ID: "M17-123"}, {ID: "M17-XOR"}, {ID: "M17-XMR"}}
	if got := roomNumbers(w.wxRooms(w.activeInstance(), false)); !slices.Equal(got, []string{"12301"}) {
		t.Fatalf("rooms %v", got)
	}
	w.favs[mode.M17] = []DialRoom{{ID: "M17-XMR B"}}
	if s := w.status(connect("96702")); !strings.HasPrefix(s, "3 96702") {
		t.Fatalf("connect to the favorite: %q", s)
	}
	if to := w.fake(mode.M17).Status().Target; to == nil || to.ID != "M17-XMR B" {
		t.Fatalf("linked %v", to)
	}
}

func TestWiresXNoMode(t *testing.T) {
	w := newWXEngine(t, ysfActive)
	for r, want := range map[string]string{"12345": "0", "04000": "2"} {
		if s := w.status(connect(r)); !strings.HasPrefix(s, want) {
			t.Errorf("connect to %s: %q, want state %s", r, s, want)
		}
	}
	if s := w.status(wiresx.Request{Kind: wiresx.Find}); !strings.HasPrefix(s, "2") {
		t.Errorf("find: %q", s)
	}
}

func TestWiresXAnswerTime(t *testing.T) {
	w := newWXEngine(t, ysfActive)
	w.use(mode.YSF)
	wxReplyAfter = 150 * time.Millisecond
	start := time.Now()
	a := w.answer(wiresx.Request{Kind: wiresx.Find})
	if len(a.frames) == 0 || a.at.Sub(start) < wxReplyAfter {
		t.Fatalf("%d frames after %v", len(a.frames), a.at.Sub(start))
	}
	if i := w.DialPlanInfo(); !i.YSF || i.DMR || i.Analog {
		t.Errorf("dial plan info %+v", i)
	}
}

// A DMR hat gets no Wires-X.
func TestWiresXOnYSFHatOnly(t *testing.T) {
	cfg := quietConfig()
	mc := &MMDVMConfig{RXFreqHz: 441000000}
	cfg.Station.Radio = RadioConfig{Preset: "mmdvm", MMDVM: mc}
	iface, _ := radio.Resolve(radio.PresetMMDVM, radio.Overrides{}, false)
	r := &wxRF{}
	e, err := New(cfg, Options{Radio: radio.NewFake(), RadioInfo: radio.Info{Interface: iface},
		Modem: &testModem{}, ModemConfig: mc.ResolvedFor(cfg.Station), RF: r, Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	if r.hook != nil || e.DialPlanInfo().YSF {
		t.Fatal("Wires-X on a DMR hat")
	}
}
