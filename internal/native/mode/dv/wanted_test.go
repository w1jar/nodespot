package dv

import (
	"reflect"
	"testing"

	"github.com/w1jar/nodespot/internal/bmapi"
	"github.com/w1jar/nodespot/internal/dv/network"
	"github.com/w1jar/nodespot/internal/native/mode"
)

// staticsNet records what it is told of the statics.
type staticsNet struct {
	network.Network
	got []network.Statics
}

func (s *staticsNet) SetStatics(st network.Statics) { s.got = append(s.got, st) }
func (s *staticsNet) OnUnwanted(func(int, uint32))  {}

// The BrandMeister profile tells the network its statics: static,
// auto-static and timed, by slot (no slot: index 0); dynamics are not.
// Before a profile, they are not known.
func TestBMFactsTellNetworkStatics(t *testing.T) {
	m, _, now := bmFactsMode(t)
	if st := m.staticsLocked(); st.Known {
		t.Fatalf("known before a profile: %+v", st)
	}
	sn := &staticsNet{}
	m.n = sn
	m.BMFacts([]bmapi.Subscription{
		{Slot: 1, Talkgroup: 91, Kind: bmapi.KindStatic},
		{Slot: 2, Talkgroup: 3100, Kind: bmapi.KindStatic},
		{Slot: 2, Talkgroup: 3125, Kind: bmapi.KindDynamic},
		{Slot: 1, Talkgroup: 310, Kind: bmapi.KindTimed},
		{Slot: 0, Talkgroup: 2350, Kind: bmapi.KindAutoStatic},
	}, now())
	if len(sn.got) != 1 {
		t.Fatalf("told %d times", len(sn.got))
	}
	var want network.Statics
	want.Known = true
	want.Slot[0] = []uint32{2350}
	want.Slot[1] = []uint32{91, 310}
	want.Slot[2] = []uint32{3100}
	if !reflect.DeepEqual(sn.got[0], want) {
		t.Fatalf("got %+v, want %+v", sn.got[0], want)
	}
	// An empty profile is known: nothing static.
	m.BMFacts(nil, now())
	if st := sn.got[len(sn.got)-1]; !st.Known || !reflect.DeepEqual(st.Slot, [3][]uint32{}) {
		t.Fatalf("empty profile: %+v", st)
	}
}

// A call not played asks for the profile, once.
func TestBMWantFacts(t *testing.T) {
	m, _, _ := bmFactsMode(t)
	if m.BMWantFacts() {
		t.Fatal("wanted with nothing dropped")
	}
	m.unwanted(1, 3100)
	if !m.BMWantFacts() || m.BMWantFacts() {
		t.Fatal("not wanted once after a drop")
	}
}

// DMR+ tells the statics of its settings; none set: not known.
func TestDMRPlusStatics(t *testing.T) {
	env := mode.Env{Callsign: "N0CALL", Hat: duplexHat}
	s := mode.Settings{Values: map[string]string{KeyStatics: "1:91,2:3100"}}
	m, err := New(mode.DMR, env, s, Options{})
	if err != nil {
		t.Fatal(err)
	}
	st := m.staticsLocked()
	if !st.Known || !reflect.DeepEqual(st.Slot[1], []uint32{91}) || !reflect.DeepEqual(st.Slot[2], []uint32{3100}) {
		t.Fatalf("got %+v", st)
	}
	m2, err := New(mode.DMR, env, mode.Settings{}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if st := m2.staticsLocked(); st.Known {
		t.Fatalf("no statics, known: %+v", st)
	}
}
