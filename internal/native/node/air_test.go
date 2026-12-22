package node

import (
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/rf"
)

// airRig is an air view on a bare engine, with its events.
type airRig struct {
	t   *testing.T
	e   *Engine
	evs <-chan Event
	t0  time.Time
}

func newAirRig(t *testing.T) *airRig {
	t.Helper()
	t0 := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	e := &Engine{o: Options{Now: func() time.Time { return t0 }}}
	e.air = &airView{e: e, perSlot: map[string]bool{}}
	evs, _ := e.Subscribe()
	return &airRig{t: t, e: e, evs: evs, t0: t0}
}

func (r *airRig) at(ms int) time.Time { return r.t0.Add(time.Duration(ms) * time.Millisecond) }

// next is the next event, or a failure.
func (r *airRig) next() Event {
	r.t.Helper()
	select {
	case ev := <-r.evs:
		return ev
	default:
		r.t.Fatal("no event")
		return Event{}
	}
}

func (r *airRig) none() {
	r.t.Helper()
	select {
	case ev := <-r.evs:
		r.t.Fatalf("unexpected event %+v", ev)
	default:
	}
}

func (r *airRig) talk(kind mode.EventKind, m string, slot int, t mode.Talker, ms int) bool {
	return r.e.air.take(m, slot, mode.Event{Kind: kind, Mode: m, At: r.at(ms), Talker: &t}, airHat, false, r.at(ms))
}

func hdr(call uint64, id uint32, slot int) network.CallHeader {
	return network.CallHeader{Call: call, SrcID: id, TG: 91, Slot: slot}
}

func talkEvent(t *testing.T, ev Event, kind mode.EventKind) mode.Talker {
	t.Helper()
	if ev.Kind != EventMode || ev.Mode == nil || ev.Mode.Kind != kind || ev.Mode.Talker == nil {
		t.Fatalf("event %+v, want %s", ev, kind)
	}
	return *ev.Mode.Talker
}

// A network call shows as talking from its first burst on the hat's air
// until its terminator has played out, not while the network sends it; the
// last-heard list and the status follow.
func TestAirFollowsTheHat(t *testing.T) {
	r := newAirRig(t)
	a := mode.Talker{Callsign: "N0CALL", ID: 1234567, Target: "91", Slot: 2, Name: "Pat", Since: r.at(0)}
	if !r.talk(mode.EventTalkStart, mode.BM, 2, a, 0) {
		t.Fatal("the view did not take the network's talker")
	}
	r.none()
	st := mode.Status{Talker: &a, Slots: []mode.SlotStatus{{Slot: 1}, {Slot: 2, Talker: &a}}}
	r.e.air.apply(mode.BM, airHat, &st)
	if st.Talker != nil || st.Slots[1].Talker != nil {
		t.Fatalf("talking before the air: %+v", st)
	}
	r.e.air.onAir(rf.AirEvent{Kind: rf.AirOn, Slot: 2, Mode: mode.BM, Hdr: hdr(7, 1234567, 2), At: r.at(2100)})
	got := talkEvent(t, r.next(), mode.EventTalkStart)
	if got.Callsign != "N0CALL" || got.Name != "Pat" || !got.Since.Equal(r.at(2100)) {
		t.Errorf("talk start %+v", got)
	}
	st = mode.Status{Talker: &a, Slots: []mode.SlotStatus{{Slot: 1}, {Slot: 2, Talker: &a}}}
	r.e.air.apply(mode.BM, airHat, &st)
	if st.Talker == nil || !st.Talker.Since.Equal(r.at(2100)) || st.Slots[1].Talker == nil || st.Slots[0].Talker != nil {
		t.Fatalf("on the air: %+v", st)
	}
	if !r.talk(mode.EventTalkEnd, mode.BM, 2, a, 5000) {
		t.Fatal("the view did not take the network's end")
	}
	r.none()
	if h := r.e.Heard(1); len(h) != 1 || !h[0].End.IsZero() || !h[0].Start.Equal(r.at(2100)) {
		t.Fatalf("heard while playing out %+v", h)
	}
	r.e.air.onAir(rf.AirEvent{Kind: rf.AirOff, Slot: 2, Mode: mode.BM, Hdr: hdr(7, 1234567, 2), At: r.at(7200)})
	talkEvent(t, r.next(), mode.EventTalkEnd)
	if h := r.e.Heard(1); len(h) != 1 || !h[0].End.Equal(r.at(7200)) || h[0].NoAudio {
		t.Fatalf("heard after the air %+v", h)
	}
	st = mode.Status{}
	r.e.air.apply(mode.BM, airHat, &st)
	if st.Talker != nil {
		t.Errorf("still talking %+v", st.Talker)
	}
}

// A call queued behind another on the same slot shows only once the first
// has finished playing; RF talkers pass through untouched.
func TestAirQueuedCallShowsAfter(t *testing.T) {
	r := newAirRig(t)
	a := mode.Talker{Callsign: "N0CALL", ID: 1234567, Slot: 2, Since: r.at(0)}
	b := mode.Talker{Callsign: "N1CALL", ID: 1234568, Slot: 2, Since: r.at(4000)}
	r.talk(mode.EventTalkStart, mode.BM, 2, a, 0)
	r.e.air.onAir(rf.AirEvent{Kind: rf.AirOn, Slot: 2, Mode: mode.BM, Hdr: hdr(1, a.ID, 2), At: r.at(1500)})
	r.talk(mode.EventTalkEnd, mode.BM, 2, a, 3900)
	r.talk(mode.EventTalkStart, mode.BM, 2, b, 4000)
	r.next()
	r.none()
	st := mode.Status{Talker: &b}
	r.e.air.apply(mode.BM, airHat, &st)
	if st.Talker == nil || st.Talker.Callsign != "N0CALL" {
		t.Fatalf("while A plays out: %+v", st.Talker)
	}
	r.e.air.onAir(rf.AirEvent{Kind: rf.AirOff, Slot: 2, Mode: mode.BM, Hdr: hdr(1, a.ID, 2), At: r.at(5400)})
	r.e.air.onAir(rf.AirEvent{Kind: rf.AirOn, Slot: 2, Mode: mode.BM, Hdr: hdr(2, b.ID, 2), At: r.at(5460)})
	if end := talkEvent(t, r.next(), mode.EventTalkEnd); end.Callsign != "N0CALL" {
		t.Errorf("end %+v", end)
	}
	if start := talkEvent(t, r.next(), mode.EventTalkStart); start.Callsign != "N1CALL" || !start.Since.Equal(r.at(5460)) {
		t.Errorf("start %+v", start)
	}
	rfT := mode.Talker{Callsign: "N2CALL", Via: "rf", Slot: 1, Since: r.at(5000)}
	if r.talk(mode.EventTalkStart, mode.BM, 1, rfT, 5000) {
		t.Error("the view took an RF talker")
	}
	st = mode.Status{Talker: &b, Talkers: []mode.Talker{rfT, b}}
	r.e.air.apply(mode.BM, airHat, &st)
	if len(st.Talkers) != 2 || st.Talkers[0].Callsign != "N2CALL" || st.Talkers[1].Callsign != "N1CALL" || st.Talker.Callsign != "N1CALL" {
		t.Errorf("talkers %+v current %+v", st.Talkers, st.Talker)
	}
}

// A call with no speech never keys the radio and is listed as heard with no
// audio; one the slot could not take is listed as heard. Neither shows as
// talking.
func TestAirSilentAndSkippedCallsHeard(t *testing.T) {
	r := newAirRig(t)
	a := mode.Talker{Callsign: "N0CALL", ID: 1234567, Slot: 2, Since: r.at(0)}
	r.talk(mode.EventTalkStart, mode.BM, 2, a, 0)
	r.talk(mode.EventTalkEnd, mode.BM, 2, a, 1500)
	r.e.air.onAir(rf.AirEvent{Kind: rf.AirSilent, Slot: 2, Mode: mode.BM, Hdr: hdr(1, a.ID, 2), At: r.at(1500)})
	ev := r.next()
	if ev.Kind != EventHeard || ev.Heard == nil || !ev.Heard.NoAudio || ev.Heard.Callsign != "N0CALL" || !ev.Heard.Start.Equal(r.at(0)) || !ev.Heard.End.Equal(r.at(1500)) {
		t.Fatalf("event %+v", ev)
	}
	r.none()
	if h := r.e.Heard(5); len(h) != 1 || !h[0].NoAudio {
		t.Fatalf("heard %+v", h)
	}
	b := mode.Talker{Callsign: "N1CALL", ID: 1234568, Slot: 1, Since: r.at(2000)}
	r.talk(mode.EventTalkStart, mode.BM, 1, b, 2000)
	r.e.air.onAir(rf.AirEvent{Kind: rf.AirSkip, Slot: 1, Mode: mode.BM, Hdr: hdr(2, b.ID, 1), At: r.at(2000)})
	if ev := r.next(); ev.Kind != EventHeard || ev.Heard.NoAudio || ev.Heard.Callsign != "N1CALL" {
		t.Fatalf("event %+v", ev)
	}
	r.none()
	// The network's end of the skipped call is the view's: nothing more.
	if !r.talk(mode.EventTalkEnd, mode.BM, 1, b, 3000) {
		t.Error("the end of a skipped call went elsewhere")
	}
	r.none()
	if h := r.e.Heard(5); len(h) != 2 || h[0].Callsign != "N1CALL" || h[1].Callsign != "N0CALL" {
		t.Fatalf("heard %+v", h)
	}
}

// An air report that comes before the network's talk event shows the call
// from its header; the late talk event fills in the name.
func TestAirReportBeforeTalkEvent(t *testing.T) {
	r := newAirRig(t)
	r.e.air.onAir(rf.AirEvent{Kind: rf.AirOn, Slot: 2, Mode: mode.BM, Hdr: network.CallHeader{Call: 3, Src: "N0CALL", SrcID: 1234567, TG: 91, Slot: 2}, At: r.at(100)})
	if s := talkEvent(t, r.next(), mode.EventTalkStart); s.Callsign != "N0CALL" || s.Target != "91" {
		t.Fatalf("start %+v", s)
	}
	r.talk(mode.EventTalkStart, mode.BM, 2, mode.Talker{Callsign: "N0CALL", ID: 1234567, Name: "Pat", Slot: 2, Since: r.at(50)}, 150)
	if s := talkEvent(t, r.next(), mode.EventTalkStart); s.Name != "Pat" || !s.Since.Equal(r.at(100)) {
		t.Fatalf("refreshed start %+v", s)
	}
	if h := r.e.Heard(5); len(h) != 1 || h[0].Name != "Pat" {
		t.Fatalf("heard %+v", h)
	}
}

// A network call that never reached the air is listed as heard after a while;
// a call whose air end never came is ended.
func TestAirTickFlushes(t *testing.T) {
	r := newAirRig(t)
	r.e.cfg = &Config{}
	a := mode.Talker{Callsign: "N0CALL", ID: 1234567, Slot: 2, Since: r.at(0)}
	r.talk(mode.EventTalkStart, mode.BM, 2, a, 0)
	r.talk(mode.EventTalkEnd, mode.BM, 2, a, 1000)
	r.e.airLinked.Store(true)
	r.e.active = &instance{name: mode.BM}
	r.e.air.tick(r.at(1000).Add(airFlushHat - time.Second))
	r.none()
	r.e.air.tick(r.at(1000).Add(airFlushHat))
	if ev := r.next(); ev.Kind != EventHeard || ev.Heard.Callsign != "N0CALL" {
		t.Fatalf("event %+v", ev)
	}
	b := mode.Talker{Callsign: "N1CALL", ID: 1234568, Slot: 2, Since: r.at(0)}
	r.talk(mode.EventTalkStart, mode.BM, 2, b, 0)
	r.e.air.onAir(rf.AirEvent{Kind: rf.AirOn, Slot: 2, Mode: mode.BM, Hdr: hdr(9, b.ID, 2), At: r.at(500)})
	r.next()
	r.talk(mode.EventTalkEnd, mode.BM, 2, b, 2000)
	r.e.air.tick(r.at(2000).Add(airStuck))
	talkEvent(t, r.next(), mode.EventTalkEnd)
}

// On a hat node the network's end comes well before the hat has played the
// call out, and the engine's own PTT, which follows the
// network's audio, unkeys with it. Neither ends the talker: it stays shown,
// in the status and the talk events, until the hat's AirOff.
func TestAirNetEndBeforeAirOff(t *testing.T) {
	r := newAirRig(t)
	a := mode.Talker{Callsign: "N0CALL", ID: 1234567, Target: "91", Slot: 1, Since: r.at(0)}
	r.talk(mode.EventTalkStart, mode.BM, 1, a, 0)
	r.e.air.ptt(true, mode.BM, airHat, r.at(20))
	r.none()
	r.e.air.onAir(rf.AirEvent{Kind: rf.AirOn, Slot: 1, Mode: mode.BM, Hdr: hdr(9, 1234567, 1), At: r.at(900)})
	talkEvent(t, r.next(), mode.EventTalkStart)
	if !r.talk(mode.EventTalkEnd, mode.BM, 1, a, 4000) {
		t.Fatal("the network's end was passed on: it would end the talker early")
	}
	r.e.air.ptt(false, mode.BM, airHat, r.at(4010)) // the engine's PTT drops with the network
	r.e.air.tick(r.at(4500))
	r.none()
	st := mode.Status{Talker: &a, Slots: []mode.SlotStatus{{Slot: 1, Talker: &a}, {Slot: 2}}}
	r.e.air.apply(mode.BM, airHat, &st)
	if st.Talker == nil || st.Slots[0].Talker == nil {
		t.Fatalf("not talking after the network's end, before AirOff: %+v", st)
	}
	r.e.air.onAir(rf.AirEvent{Kind: rf.AirOff, Slot: 1, Mode: mode.BM, Hdr: hdr(9, 1234567, 1), At: r.at(4900)})
	if end := talkEvent(t, r.next(), mode.EventTalkEnd); !end.Since.Equal(r.at(900)) {
		t.Errorf("talk end %+v", end)
	}
	if h := r.e.Heard(1); len(h) != 1 || !h[0].End.Equal(r.at(4900)) {
		t.Fatalf("heard %+v, want the end at AirOff", h)
	}
}

// A call the air report announced before the network's start (which then
// never claims it) keeps its talker until AirOff too.
func TestAirNetEndOfAirAnnouncedCall(t *testing.T) {
	r := newAirRig(t)
	r.e.air.onAir(rf.AirEvent{Kind: rf.AirOn, Slot: 2, Mode: mode.BM, Hdr: hdr(3, 1234567, 2), At: r.at(0)})
	talkEvent(t, r.next(), mode.EventTalkStart)
	a := mode.Talker{Callsign: "N0CALL", ID: 1234567, Slot: 2, Since: r.at(0)}
	if !r.e.air.take(mode.BM, 2, mode.Event{Kind: mode.EventTalkEnd, Mode: mode.BM, At: r.at(3000), Talker: &a}, airNone, false, r.at(3000)) {
		t.Fatal("the network's end was passed on while the call is on the air")
	}
	r.none()
	r.e.air.onAir(rf.AirEvent{Kind: rf.AirOff, Slot: 2, Mode: mode.BM, Hdr: hdr(3, 1234567, 2), At: r.at(3800)})
	talkEvent(t, r.next(), mode.EventTalkEnd)
}

// A sound-chip radio follows its PTT: a network talker shows while the
// transmitter is keyed.
func TestAirFollowsPTT(t *testing.T) {
	r := newAirRig(t)
	a := mode.Talker{Callsign: "N0CALL", Since: r.at(0)}
	if !r.e.air.take(mode.EchoLink, -1, mode.Event{Kind: mode.EventTalkStart, Talker: &a}, airPTT, false, r.at(0)) {
		t.Fatal("not taken")
	}
	r.none()
	r.e.air.ptt(true, mode.EchoLink, airPTT, r.at(80))
	if s := talkEvent(t, r.next(), mode.EventTalkStart); !s.Since.Equal(r.at(80)) {
		t.Errorf("start %+v", s)
	}
	r.e.air.take(mode.EchoLink, -1, mode.Event{Kind: mode.EventTalkEnd, At: r.at(3000), Talker: &a}, airPTT, true, r.at(3000))
	r.none() // the transmitter is still keyed
	r.e.air.ptt(false, mode.EchoLink, airPTT, r.at(4000))
	talkEvent(t, r.next(), mode.EventTalkEnd)
	if h := r.e.Heard(1); len(h) != 1 || !h[0].End.Equal(r.at(4000)) {
		t.Fatalf("heard %+v", h)
	}
	// Keyed already (an ID), a new talker shows at once.
	r.e.air.ptt(true, mode.EchoLink, airPTT, r.at(5000))
	b := mode.Talker{Callsign: "N1CALL", Since: r.at(5100)}
	r.e.air.take(mode.EchoLink, -1, mode.Event{Kind: mode.EventTalkStart, Talker: &b}, airPTT, true, r.at(5100))
	if s := talkEvent(t, r.next(), mode.EventTalkStart); s.Callsign != "N1CALL" {
		t.Errorf("start %+v", s)
	}
}

// analog hands the view a network talk event on a sound-chip radio.
func (r *airRig) analog(kind mode.EventKind, m string, t mode.Talker, keyed bool, ms int) {
	r.t.Helper()
	if !r.e.air.take(m, -1, mode.Event{Kind: kind, Mode: m, At: r.at(ms), Talker: &t}, airPTT, keyed, r.at(ms)) {
		r.t.Fatalf("%s of %s not taken", kind, t.Callsign)
	}
}

// shown is the callsign mode m's status shows as talking, "" when none.
func (r *airRig) shown(m string) string {
	var st mode.Status
	r.e.air.apply(m, airPTT, &st)
	if st.Talker == nil {
		return ""
	}
	return st.Talker.Callsign
}

// listed fails unless call is in the last-heard list once, as ended.
func (r *airRig) listed(call string) {
	r.t.Helper()
	n := 0
	for _, h := range r.e.Heard(0) {
		if h.Callsign == call {
			n++
			if h.End.IsZero() {
				r.t.Errorf("%s is still open in the last-heard list", call)
			}
		}
	}
	if n != 1 {
		r.t.Errorf("%s is listed %d times", call, n)
	}
}

// A kerchunk that never keyed the transmitter is not shown when the next
// caller keys it: it is only listed.
func TestAirPTTShowsTheCallerNotTheKerchunk(t *testing.T) {
	r := newAirRig(t)
	a := mode.Talker{Callsign: "N0CALL", ID: 1234567, Since: r.at(0)}
	b := mode.Talker{Callsign: "N1CALL", ID: 1234568, Since: r.at(1000)}
	r.analog(mode.EventTalkStart, mode.BM, a, false, 0)
	r.analog(mode.EventTalkEnd, mode.BM, a, false, 200)
	r.analog(mode.EventTalkStart, mode.BM, b, false, 1000)
	r.none()
	r.e.air.ptt(true, mode.BM, airPTT, r.at(1100))
	if s := r.shown(mode.BM); s != "N1CALL" {
		t.Errorf("shown %q", s)
	}
	if ev := r.next(); ev.Kind != EventHeard || ev.Heard == nil || ev.Heard.Callsign != "N0CALL" {
		t.Fatalf("event %+v", ev)
	}
	if s := talkEvent(t, r.next(), mode.EventTalkStart); s.Callsign != "N1CALL" {
		t.Errorf("start %+v", s)
	}
	r.none()
	r.analog(mode.EventTalkEnd, mode.BM, b, true, 4000)
	r.e.air.ptt(false, mode.BM, airPTT, r.at(4500))
	if s := talkEvent(t, r.next(), mode.EventTalkEnd); s.Callsign != "N1CALL" {
		t.Errorf("end %+v", s)
	}
	r.e.air.tick(r.at(10000))
	r.none()
	if s := r.shown(mode.BM); s != "" {
		t.Errorf("shown %q after the unkey", s)
	}
	r.listed("N0CALL")
	r.listed("N1CALL")
}

// With nobody sending, the call that ended less than airPTTLate ago is the
// one on the air: its audio plays late.
func TestAirPTTLateAudio(t *testing.T) {
	late := int(airPTTLate / time.Millisecond)
	for _, c := range []struct {
		ms   int
		want string
	}{{late - 1, "N0CALL"}, {late, ""}} {
		r := newAirRig(t)
		a := mode.Talker{Callsign: "N0CALL", ID: 1234567, Since: r.at(0)}
		r.analog(mode.EventTalkStart, mode.BM, a, false, 0)
		r.analog(mode.EventTalkEnd, mode.BM, a, false, 200)
		r.e.air.ptt(true, mode.BM, airPTT, r.at(200+c.ms))
		if s := r.shown(mode.BM); s != c.want {
			t.Errorf("keyed %d ms after the end: shown %q, want %q", c.ms, s, c.want)
		}
		r.e.air.ptt(false, mode.BM, airPTT, r.at(700+c.ms))
		r.e.air.tick(r.at(10000))
		r.listed("N0CALL")
	}
}

// A call of the mode just left is not on the air when the active mode keys
// the transmitter.
func TestAirPTTOnlyTheActiveMode(t *testing.T) {
	r := newAirRig(t)
	a := mode.Talker{Callsign: "N0CALL", ID: 1234567, Since: r.at(0)}
	r.analog(mode.EventTalkStart, mode.TGIF, a, false, 0)
	r.analog(mode.EventTalkEnd, mode.TGIF, a, false, 200)
	r.e.air.ptt(true, mode.BM, airPTT, r.at(1100))
	r.none()
	if s := r.shown(mode.TGIF); s != "" {
		t.Errorf("shown %q", s)
	}
	r.e.air.ptt(false, mode.BM, airPTT, r.at(2000))
	r.e.air.tick(r.at(10000))
	r.listed("N0CALL")
}

// With nothing deciding the air, the network's talk events pass as before.
func TestAirNonePassesThrough(t *testing.T) {
	r := newAirRig(t)
	a := mode.Talker{Callsign: "N0CALL", Since: r.at(0)}
	if r.e.air.take(mode.EchoLink, -1, mode.Event{Kind: mode.EventTalkStart, Talker: &a}, airNone, false, r.at(0)) {
		t.Error("taken with no air")
	}
	if r.e.air.take(mode.EchoLink, -1, mode.Event{Kind: mode.EventTalkEnd, Talker: &a}, airNone, false, r.at(0)) {
		t.Error("end taken with no air")
	}
	st := mode.Status{Talker: &a}
	r.e.air.apply(mode.EchoLink, airNone, &st)
	if st.Talker == nil {
		t.Error("talker removed")
	}
}

// An AllStar talker who unkeys for half a second and keys again while the
// hat carries on in the same transmission stays on the air: no AirOn comes
// for the new keyup, and the call is not ended a minute later.
func TestAirResumedOnTheAir(t *testing.T) {
	r := newAirRig(t)
	r.e.cfg = &Config{}
	r.e.airLinked.Store(true)
	r.e.active = &instance{name: mode.AllStar}
	a := mode.Talker{Callsign: "2001", Name: "Hub", Target: "2001", Since: r.at(0)}
	r.talk(mode.EventTalkStart, mode.AllStar, -1, a, 0)
	r.e.air.onAir(rf.AirEvent{Kind: rf.AirOn, Mode: mode.AllStar, Hdr: hdr(5, 0, 2), At: r.at(500)})
	talkEvent(t, r.next(), mode.EventTalkStart)
	r.talk(mode.EventTalkEnd, mode.AllStar, -1, a, 10000)
	a2 := a
	a2.Since = r.at(10600)
	r.talk(mode.EventTalkStart, mode.AllStar, -1, a2, 10600)
	for drained := false; !drained; {
		select {
		case <-r.evs:
		default:
			drained = true
		}
	}
	r.e.air.tick(r.at(10000).Add(2 * airStuck))
	r.none()
	st := mode.Status{}
	r.e.air.apply(mode.AllStar, airHat, &st)
	if st.Talker == nil || st.Talker.Callsign != "2001" || !st.Talker.Since.Equal(r.at(500)) {
		t.Fatalf("not on the air after the keyup: %+v", st.Talker)
	}
	r.talk(mode.EventTalkEnd, mode.AllStar, -1, a2, 200000)
	r.e.air.onAir(rf.AirEvent{Kind: rf.AirOff, Mode: mode.AllStar, Hdr: hdr(5, 0, 2), At: r.at(201000)})
	talkEvent(t, r.next(), mode.EventTalkEnd)
	if h := r.e.Heard(5); len(h) != 1 || !h[0].Start.Equal(r.at(500)) || !h[0].End.Equal(r.at(201000)) {
		t.Fatalf("heard %+v", h)
	}
	if r.e.air.holds(mode.AllStar) {
		t.Fatal("a call is still held")
	}
}

// When the hat does end the transmission of a resumed call while the
// network still sends it, the talker goes on with the next transmission,
// with its name.
func TestAirResumedHandsOver(t *testing.T) {
	r := newAirRig(t)
	a := mode.Talker{Callsign: "2001", Name: "Hub", Target: "2001", Since: r.at(0)}
	r.talk(mode.EventTalkStart, mode.AllStar, -1, a, 0)
	r.e.air.onAir(rf.AirEvent{Kind: rf.AirOn, Mode: mode.AllStar, Hdr: hdr(5, 0, 2), At: r.at(500)})
	talkEvent(t, r.next(), mode.EventTalkStart)
	r.talk(mode.EventTalkEnd, mode.AllStar, -1, a, 10000)
	r.talk(mode.EventTalkStart, mode.AllStar, -1, a, 10600)
	talkEvent(t, r.next(), mode.EventTalkStart) // the resumed call, unchanged
	r.e.air.onAir(rf.AirEvent{Kind: rf.AirOff, Mode: mode.AllStar, Hdr: hdr(5, 0, 2), At: r.at(11000)})
	talkEvent(t, r.next(), mode.EventTalkEnd)
	r.e.air.onAir(rf.AirEvent{Kind: rf.AirOn, Mode: mode.AllStar, Hdr: hdr(6, 0, 2), At: r.at(11500)})
	got := talkEvent(t, r.next(), mode.EventTalkStart)
	if got.Callsign != "2001" || got.Name != "Hub" || !got.Since.Equal(r.at(11500)) {
		t.Fatalf("next transmission %+v", got)
	}
	r.talk(mode.EventTalkEnd, mode.AllStar, -1, a, 20000)
	r.e.air.onAir(rf.AirEvent{Kind: rf.AirOff, Mode: mode.AllStar, Hdr: hdr(6, 0, 2), At: r.at(20500)})
	talkEvent(t, r.next(), mode.EventTalkEnd)
	if h := r.e.Heard(5); len(h) != 2 {
		t.Fatalf("heard %+v", h)
	}
	if r.e.air.holds(mode.AllStar) {
		t.Fatal("a call is still held")
	}
}

// Linking to another AllStar node while the hat carries on in the same
// transmission: the new node's talker takes the transmission over, with no
// new AirOn, and the old one is listed as heard.
func TestAirOtherNodeTakesOver(t *testing.T) {
	r := newAirRig(t)
	r.e.cfg = &Config{}
	r.e.airLinked.Store(true)
	r.e.active = &instance{name: mode.AllStar}
	a := mode.Talker{Callsign: "2001", Name: "Hub", Target: "2001", Since: r.at(0)}
	r.talk(mode.EventTalkStart, mode.AllStar, -1, a, 0)
	r.e.air.onAir(rf.AirEvent{Kind: rf.AirOn, Mode: mode.AllStar, Hdr: hdr(5, 0, 2), At: r.at(500)})
	talkEvent(t, r.next(), mode.EventTalkStart)
	r.talk(mode.EventTalkEnd, mode.AllStar, -1, a, 10000)
	b := mode.Talker{Callsign: "2002", Name: "Other", Target: "2002", Since: r.at(10200)}
	r.talk(mode.EventTalkStart, mode.AllStar, -1, b, 10200)
	talkEvent(t, r.next(), mode.EventTalkEnd)
	if got := talkEvent(t, r.next(), mode.EventTalkStart); got.Callsign != "2002" {
		t.Fatalf("talker %+v, want 2002", got)
	}
	st := mode.Status{}
	r.e.air.apply(mode.AllStar, airHat, &st)
	if st.Talker == nil || st.Talker.Callsign != "2002" {
		t.Fatalf("on the air %+v", st.Talker)
	}
	r.talk(mode.EventTalkEnd, mode.AllStar, -1, b, 20000)
	r.e.air.onAir(rf.AirEvent{Kind: rf.AirOff, Mode: mode.AllStar, Hdr: hdr(5, 0, 2), At: r.at(20500)})
	talkEvent(t, r.next(), mode.EventTalkEnd)
	if h := r.e.Heard(5); len(h) != 2 || h[0].Callsign != "2002" || h[1].Callsign != "2001" {
		t.Fatalf("heard %+v", h)
	}
	if r.e.air.holds(mode.AllStar) {
		t.Fatal("a call is still held")
	}
}

// AllStar audio that reached the hat before the node's keyup goes on the
// air with no callsign; the keyup that follows names it.
func TestAirNamelessAllStarClaimed(t *testing.T) {
	r := newAirRig(t)
	r.e.cfg = &Config{}
	r.e.airLinked.Store(true)
	r.e.active = &instance{name: mode.AllStar}
	r.e.air.onAir(rf.AirEvent{Kind: rf.AirOn, Mode: mode.AllStar, Hdr: hdr(5, 0, 2), At: r.at(0)})
	if got := talkEvent(t, r.next(), mode.EventTalkStart); got.Callsign != "" {
		t.Fatalf("talker %+v", got)
	}
	a := mode.Talker{Callsign: "2001", Name: "Hub", Target: "2001", Since: r.at(300)}
	r.talk(mode.EventTalkStart, mode.AllStar, -1, a, 300)
	if got := talkEvent(t, r.next(), mode.EventTalkStart); got.Callsign != "2001" || got.Target != "2001" || !got.Since.Equal(r.at(0)) {
		t.Fatalf("claimed %+v", got)
	}
}

// When the AllStar link moves to another node while the hat still plays out
// the last node's call, that call ends at once: it is not the new node's
// talker. If the new node is talking, it takes the transmission over.
func TestAirRetargetEndsOldNode(t *testing.T) {
	r := newAirRig(t)
	r.e.cfg = &Config{}
	r.e.airLinked.Store(true)
	r.e.active = &instance{name: mode.AllStar}
	a := mode.Talker{Callsign: "2001", Name: "Hub", Target: "2001", Since: r.at(0)}
	r.talk(mode.EventTalkStart, mode.AllStar, -1, a, 0)
	r.e.air.onAir(rf.AirEvent{Kind: rf.AirOn, Mode: mode.AllStar, Hdr: hdr(5, 0, 2), At: r.at(500)})
	talkEvent(t, r.next(), mode.EventTalkStart)
	r.talk(mode.EventTalkEnd, mode.AllStar, -1, a, 10000) // the link moves: drop ends the talker
	r.e.air.retarget(mode.AllStar, "2002", r.at(10000))
	if got := talkEvent(t, r.next(), mode.EventTalkEnd); got.Callsign != "2001" {
		t.Fatalf("ended %+v, want 2001", got)
	}
	st := mode.Status{}
	r.e.air.apply(mode.AllStar, airHat, &st)
	if st.Talker != nil {
		t.Fatalf("on the air %+v, want nobody", st.Talker)
	}
	// The new node keys while the hat still carries the old transmission.
	b := mode.Talker{Callsign: "2002", Name: "Other", Target: "2002", Since: r.at(10100)}
	r.talk(mode.EventTalkStart, mode.AllStar, -1, b, 10100)
	if got := talkEvent(t, r.next(), mode.EventTalkStart); got.Callsign != "2002" {
		t.Fatalf("talker %+v, want 2002", got)
	}
	r.talk(mode.EventTalkEnd, mode.AllStar, -1, b, 20000)
	r.e.air.onAir(rf.AirEvent{Kind: rf.AirOff, Mode: mode.AllStar, Hdr: hdr(5, 0, 2), At: r.at(20500)})
	talkEvent(t, r.next(), mode.EventTalkEnd)
	if h := r.e.Heard(5); len(h) != 2 || h[0].Callsign != "2002" || h[1].Callsign != "2001" {
		t.Fatalf("heard %+v", h)
	}
}

// After the hat ends the cut transmission, the new node's keyup waits for
// its own AirOn.
func TestAirRetargetThenAirOff(t *testing.T) {
	r := newAirRig(t)
	r.e.cfg = &Config{}
	r.e.airLinked.Store(true)
	r.e.active = &instance{name: mode.AllStar}
	a := mode.Talker{Callsign: "2001", Name: "Hub", Target: "2001", Since: r.at(0)}
	r.talk(mode.EventTalkStart, mode.AllStar, -1, a, 0)
	r.e.air.onAir(rf.AirEvent{Kind: rf.AirOn, Mode: mode.AllStar, Hdr: hdr(5, 0, 2), At: r.at(500)})
	talkEvent(t, r.next(), mode.EventTalkStart)
	r.talk(mode.EventTalkEnd, mode.AllStar, -1, a, 10000)
	r.e.air.retarget(mode.AllStar, "2002", r.at(10000))
	talkEvent(t, r.next(), mode.EventTalkEnd)
	r.e.air.onAir(rf.AirEvent{Kind: rf.AirOff, Mode: mode.AllStar, Hdr: hdr(5, 0, 2), At: r.at(11000)})
	b := mode.Talker{Callsign: "2002", Name: "Other", Target: "2002", Since: r.at(15000)}
	r.talk(mode.EventTalkStart, mode.AllStar, -1, b, 15000)
	st := mode.Status{}
	r.e.air.apply(mode.AllStar, airHat, &st)
	if st.Talker != nil {
		t.Fatalf("on the air %+v before its AirOn", st.Talker)
	}
	r.e.air.onAir(rf.AirEvent{Kind: rf.AirOn, Mode: mode.AllStar, Hdr: hdr(5, 0, 3), At: r.at(15300)})
	if got := talkEvent(t, r.next(), mode.EventTalkStart); got.Callsign != "2002" {
		t.Fatalf("talker %+v, want 2002", got)
	}
}

// airedMode is a mode that records CallAired (dv.Mode).
type airedMode struct {
	mode.Mode
	got chan [2]any
}

func (m airedMode) CallAired(id uint64, at time.Time) { m.got <- [2]any{id, at} }

// The end of a call on the hat's air goes to its mode under the mode's call
// id (the header's), so the call hang runs from what the radio played.
func TestAirOffTellsTheMode(t *testing.T) {
	r := newAirRig(t)
	m := airedMode{got: make(chan [2]any, 1)}
	r.e.modes = map[string]*instance{mode.BM: {name: mode.BM, m: m}}
	a := mode.Talker{Callsign: "N0CALL", ID: 1234567, Target: "91", Slot: 2, Since: r.at(0)}
	r.talk(mode.EventTalkStart, mode.BM, 2, a, 0)
	r.e.air.onAir(rf.AirEvent{Kind: rf.AirOn, Slot: 2, Mode: mode.BM, Hdr: hdr(7, 1234567, 2), At: r.at(2100)})
	r.talk(mode.EventTalkEnd, mode.BM, 2, a, 5000)
	select {
	case got := <-m.got:
		t.Fatalf("CallAired %v before the air ended", got)
	case <-time.After(50 * time.Millisecond):
	}
	r.e.air.onAir(rf.AirEvent{Kind: rf.AirOff, Slot: 2, Mode: mode.BM, Hdr: hdr(7, 1234567, 2), At: r.at(7200)})
	select {
	case got := <-m.got:
		if got[0] != uint64(7) || !got[1].(time.Time).Equal(r.at(7200)) {
			t.Fatalf("CallAired %v, want call 7 at the air's end", got)
		}
	case <-time.After(time.Second):
		t.Fatal("no CallAired after AirOff")
	}
}

// A call that carries on across a relink (two linked reflectors: the same
// caller comes in from the new one while the radio is still keyed) takes the
// new reflector as its target, so the new reflector's button shows it
// (owner, 2026-12-18: KC-Wide stayed green while a call that started on
// UFB played after switching back).
func TestAirResumedTakesNewTarget(t *testing.T) {
	r := newAirRig(t)
	a := mode.Talker{Callsign: "N0CALL", Target: "UFB", Since: r.at(0)}
	r.e.air.take(mode.YSF, -1, mode.Event{Kind: mode.EventTalkStart, Talker: &a}, airPTT, false, r.at(0))
	r.e.air.ptt(true, mode.YSF, airPTT, r.at(80))
	talkEvent(t, r.next(), mode.EventTalkStart)
	r.e.air.take(mode.YSF, -1, mode.Event{Kind: mode.EventTalkEnd, At: r.at(3000), Talker: &a}, airPTT, true, r.at(3000))
	b := a
	b.Target, b.Since = "KC-Wide", r.at(3200)
	r.e.air.take(mode.YSF, -1, mode.Event{Kind: mode.EventTalkStart, Talker: &b}, airPTT, true, r.at(3200))
	if s := talkEvent(t, r.next(), mode.EventTalkStart); s.Target != "KC-Wide" || !s.Since.Equal(r.at(80)) {
		t.Errorf("start %+v", s)
	}
	if on := r.e.air.onAirTalkers(mode.YSF); len(on) != 1 || on[0].Target != "KC-Wide" {
		t.Errorf("on the air %+v", on)
	}
	if h := r.e.Heard(1); len(h) != 1 || h[0].Target != "KC-Wide" {
		t.Errorf("heard %+v", h)
	}
}
