package api

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/hamdb"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/node"
	"github.com/w1jar/nodespot/internal/nodelist"
	"github.com/w1jar/nodespot/internal/nowcalling"
	"github.com/w1jar/nodespot/internal/radioid"
)

func TestPlaceText(t *testing.T) {
	for _, tt := range []struct{ city, state, country, want string }{
		{"Springfield", "MA", "United States", "Springfield, Massachusetts, United States"},
		{"Springfield", "Massachusetts", "United States", "Springfield, Massachusetts, United States"},
		{"Springfield", "XX", "United States", "Springfield, XX, United States"},
		{"Pembroke", " nc ", "united states", "Pembroke, North Carolina, united states"},
		{"Exampleton", "ON", "Canada", "Exampleton, ON, Canada"},
		{"Sampleburg", "", "Germany", "Sampleburg, Germany"},
		{" Sampleburg ", " Bavaria ", "Germany", "Sampleburg, Bavaria, Germany"},
		{"", "", "Japan", "Japan"},
		{"", "", "", ""},
	} {
		if got := placeText(tt.city, tt.state, tt.country); got != tt.want {
			t.Errorf("placeText(%q, %q, %q) = %q, want %q", tt.city, tt.state, tt.country, got, tt.want)
		}
	}
}

func TestEnrichAllStarNode(t *testing.T) {
	nl := nodelist.New(nodelist.Options{Logger: log.New(io.Discard, "", 0)})
	nl.Set([]nodelist.Info{{Node: "1997", Callsign: "N1CALL Hub", Description: "Example Hub", Location: "Springfield, ST"}}, "test", time.Now())
	s := &Server{d: Deps{Nodelist: nl}}

	l := []mode.Heard{
		{Mode: mode.AllStar, Callsign: "1997", Target: "1997", Place: "x"},
		{Mode: mode.AllStar, Callsign: "2002", Target: "1997"},
		{Mode: mode.AllStar, Callsign: "N0CALL", Target: "1997"},
	}
	s.enrichHeard(l)
	if g := l[0]; g.Callsign != "N1CALL" || g.Name != "Example Hub" || g.Place != "" || g.Target != "1997" {
		t.Fatalf("listed node: %+v", g)
	}
	if l[1].Callsign != "2002" || l[1].Name != "" {
		t.Fatalf("unlisted node changed: %+v", l[1])
	}
	if l[2].Callsign != "N0CALL" || l[2].Name != "" {
		t.Fatalf("callsign changed: %+v", l[2])
	}

	tk := &mode.Talker{Callsign: "1997", Target: "1997"}
	got := s.enrichTalker(mode.AllStar, tk)
	if got.Callsign != "N1CALL" || got.Name != "Example Hub" || got.Place != "" || tk.Callsign != "1997" {
		t.Fatalf("talker %+v (input %+v)", got, tk)
	}
	if s.enrichTalker(mode.AllStar, &mode.Talker{Callsign: "2002"}).Callsign != "2002" {
		t.Fatal("unlisted talker changed")
	}
}

// In Split the talker of each slot's mode is filled in too, without writing to
// the cached status.
func TestNodeJSONEnrichesSlots(t *testing.T) {
	nl := nodelist.New(nodelist.Options{Logger: log.New(io.Discard, "", 0)})
	nl.Set([]nodelist.Info{{Node: "1997", Callsign: "N1CALL Hub", Description: "Example Hub"}}, "test", time.Now())
	s := &Server{d: Deps{Nodelist: nl}, nw: newNodeWatch()}
	ms := &mode.Status{Mode: mode.AllStar, Talker: &mode.Talker{Callsign: "1997", Target: "1997"}}
	s.nw.set(node.Status{Split: true, Slots: []node.SlotStatus{{Slot: 1, Active: mode.AllStar, Mode: ms}, {Slot: 2}}})
	out := s.nodeJSON()
	if g := out.Slots[0].Mode.Talker; g.Callsign != "N1CALL" || g.Name != "Example Hub" {
		t.Errorf("slot talker %+v", g)
	}
	if ms.Talker.Callsign != "1997" {
		t.Errorf("cached status changed: %+v", ms.Talker)
	}
}

// The caller's country and its code come from the radioid.net list and from
// hamdb.org; a fully named talker still gets them, and an unknown country has
// no code.
func TestEnrichCountry(t *testing.T) {
	dir := t.TempDir()
	csv := radioid.Header + "\n" +
		"1234568,N1CALL,Sam,Example,Sampleburg,BY,Germany\n" +
		"1234569,N2CALL,Kim,Example,Exampleton,XX,Atlantis\n"
	if err := os.WriteFile(filepath.Join(dir, radioid.FileName), []byte(csv), 0o600); err != nil {
		t.Fatal(err)
	}
	rid := radioid.New(radioid.Options{Dir: dir, Logger: log.New(io.Discard, "", 0)})
	rid.Load()

	hdir := t.TempDir()
	cache := fmt.Sprintf(`{"entries":{"N3CALL":{"f":true,"fn":"Pat","n":"Pat Example","s":"PR","co":"United States","at":%d}}}`, time.Now().Unix())
	if err := os.WriteFile(filepath.Join(hdir, hamdb.FileName), []byte(cache), 0o600); err != nil {
		t.Fatal(err)
	}
	hdb := hamdb.New(hamdb.Options{Dir: hdir})
	s := &Server{d: Deps{RadioID: rid, HamDB: hdb}}

	tk := s.enrichTalker(mode.BM, &mode.Talker{ID: 1234568})
	if tk.Country != "Germany" || tk.CC != "DE" {
		t.Errorf("radioid talker: %+v", tk)
	}
	// Name and place already known: the flag is still added.
	tk = s.enrichTalker(mode.BM, &mode.Talker{ID: 1234568, Callsign: "N1CALL", Name: "Sam", Place: "Sampleburg"})
	if tk.CC != "DE" {
		t.Errorf("named talker: %+v", tk)
	}
	tk = s.enrichTalker(mode.YSF, &mode.Talker{Callsign: "N3CALL"})
	if tk.Country != "United States" || tk.CC != "PR" {
		t.Errorf("hamdb talker: %+v", tk)
	}
	tk = s.enrichTalker(mode.BM, &mode.Talker{ID: 1234569})
	if tk.Callsign != "N2CALL" || tk.CC != "" {
		t.Errorf("unknown country: %+v", tk)
	}
	c := &nowcalling.Call{Kind: mode.BM, DMRID: "1234568"}
	s.ncResolve(c)
	if c.Country != "Germany" || c.CC != "DE" {
		t.Errorf("now calling, radioid: %+v", c)
	}
	c = &nowcalling.Call{Kind: mode.YSF, Call: "N3CALL"}
	s.ncResolve(c)
	if c.CC != "PR" {
		t.Errorf("now calling, hamdb: %+v", c)
	}
	// An EchoLink link, repeater or conference is not the person speaking:
	// its owner is not named. A plain EchoLink callsign is one person.
	for _, call := range []string{"N3CALL-L", "N3CALL-R", "*EXAMPLE*"} {
		c = &nowcalling.Call{Kind: mode.EchoLink, Call: call}
		s.ncResolve(c)
		if c.Name != "" || c.CC != "" {
			t.Errorf("now calling, echolink %s: %+v", call, c)
		}
		if tk = s.enrichTalker(mode.EchoLink, &mode.Talker{Callsign: call}); tk.Name != "" || tk.CC != "" {
			t.Errorf("echolink talker %s: %+v", call, tk)
		}
	}
	c = &nowcalling.Call{Kind: mode.EchoLink, Call: "N3CALL"}
	s.ncResolve(c)
	if c.Name != "Pat Example" || c.CC != "PR" {
		t.Errorf("now calling, echolink user: %+v", c)
	}
	l := []mode.Heard{{Mode: mode.BM, ID: 1234568}}
	s.enrichHeard(l)
	if l[0].Country != "Germany" || l[0].CC != "DE" {
		t.Errorf("heard: %+v", l[0])
	}
}

// NXDN IDs are looked up in the NXDN list, never in the DMR list (the same
// number is someone else there); an NXDN call with a callsign is looked up
// by callsign only.
func TestEnrichNXDN(t *testing.T) {
	dir := t.TempDir()
	dmr := radioid.Header + "\n" +
		"1234568,N1CALL,Sam,Example,Sampleburg,BY,Germany\n" +
		"1234569,N2CALL,Kim,Example,Exampleton,ON,Canada\n"
	nx := radioid.Header + "\n" +
		"1234568,N5NXDN,Pat,Example,Anytown,Ohio,United States\n" +
		"4321,N6NXDN,Lee,Example,Demoville,Texas,United States\n"
	for name, body := range map[string]string{radioid.FileName: dmr, radioid.NXDNFileName: nx} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	rid := radioid.New(radioid.Options{Dir: dir, Logger: log.New(io.Discard, "", 0)})
	rid.Load()
	s := &Server{d: Deps{RadioID: rid}}

	if tk := s.enrichTalker(mode.NXDN, &mode.Talker{ID: 4321}); tk.Callsign != "N6NXDN" || tk.CC != "US" {
		t.Errorf("NXDN ID: %+v", tk)
	}
	// The same number in both lists: the NXDN one.
	if tk := s.enrichTalker(mode.NXDN, &mode.Talker{ID: 1234568}); tk.Callsign != "N5NXDN" {
		t.Errorf("NXDN ID also a DMR ID: %+v", tk)
	}
	if tk := s.enrichTalker(mode.BM, &mode.Talker{ID: 1234568}); tk.Callsign != "N1CALL" {
		t.Errorf("DMR ID: %+v", tk)
	}
	// A DMR radio on the NXDN mode: its callsign, with the node's DMR ID.
	if tk := s.enrichTalker(mode.NXDN, &mode.Talker{ID: 4321, Callsign: "N2CALL"}); tk.Name != "Kim Example" || tk.CC != "CA" {
		t.Errorf("NXDN callsign: %+v", tk)
	}
	// No callsign and an ID only the DMR list has: nothing.
	if tk := s.enrichTalker(mode.NXDN, &mode.Talker{ID: 1234569}); tk.Callsign != "" {
		t.Errorf("NXDN ID from the DMR list: %+v", tk)
	}

	heard := []mode.Heard{{Mode: mode.NXDN, ID: 4321}, {Mode: mode.DMR, ID: 4321}}
	s.enrichHeard(heard)
	if heard[0].Callsign != "N6NXDN" || heard[1].Callsign != "" {
		t.Errorf("heard: %+v", heard)
	}

	c := &nowcalling.Call{Kind: mode.NXDN, DMRID: "4321"}
	s.ncResolve(c)
	if c.Call != "N6NXDN" || c.Name != "Lee Example" {
		t.Errorf("now calling, NXDN ID: %+v", c)
	}
	c = &nowcalling.Call{Kind: mode.NXDN, Call: "N2CALL", DMRID: "1234568"}
	s.ncResolve(c)
	if c.Call != "N2CALL" || c.Name != "Kim Example" {
		t.Errorf("now calling, NXDN callsign: %+v", c)
	}
}
