package all

import (
	"testing"

	"github.com/w1jar/nodespot/internal/native/mode"
)

func TestSpecsForAndLookupWithConnections(t *testing.T) {
	conns := []mode.Connection{{ID: "dmr", Name: "DMR+ IPSC2"}, {ID: "dmr:k3x9a2", Name: "FreeSTAR"}}
	var got []string
	for _, sp := range mode.SpecsFor(conns) {
		if mode.IsDMRPlus(sp.Name) {
			got = append(got, sp.Name+"="+sp.Title)
		}
	}
	if len(got) != 2 || got[0] != "dmr=DMR+ IPSC2" || got[1] != "dmr:k3x9a2=FreeSTAR" {
		t.Fatalf("connection specs %v", got)
	}
	// The connections come right after mode.TGIF.
	var order []string
	for _, sp := range mode.SpecsFor(conns) {
		order = append(order, sp.Name)
	}
	for i, n := range order {
		if n == mode.TGIF && (order[i+1] != "dmr" || order[i+2] != "dmr:k3x9a2") {
			t.Errorf("order %v", order)
		}
	}
	if n := len(mode.Specs()); n != len(mode.SpecsFor(nil)) {
		t.Errorf("mode.Specs() has %d", n)
	}
	for _, id := range []string{"dmr", "dmr:k3x9a2"} {
		sp, ok := mode.LookupNamed(id, "Mine")
		if !ok || sp.Name != id || sp.Title != "Mine" {
			t.Errorf("mode.LookupNamed(%q) = %q %q %v", id, sp.Name, sp.Title, ok)
		}
	}
	if _, ok := mode.Lookup("dmr:bad name"); ok {
		t.Error("a bad ID resolved")
	}
}
