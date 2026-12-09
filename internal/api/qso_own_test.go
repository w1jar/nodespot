package api

import (
	"slices"
	"testing"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/node"
)

func TestOwnCall(t *testing.T) {
	t.Parallel()
	own := []string{"N0CALL", "n0demo-l"}
	for call, want := range map[string]bool{
		"N0CALL": true, "n0call": true, " N0CALL ": true, "N0CALL/P": true, "N0CALL-L": true, "N0CALL-7": true, "VE3/N0CALL": true,
		"VE3/N0CALL/P": true, "N0DEMO": true, "K1ABC": false, "N0CALLX": false, "K1ABC/N0": false, "": false,
	} {
		if got := isOwnCall(call, own); got != want {
			t.Errorf("isOwnCall(%q) = %v, want %v", call, got, want)
		}
	}
	if isOwnCall("N0CALL", nil) {
		t.Error("no own calls: nothing is own")
	}
}

func TestOwnIdentity(t *testing.T) {
	t.Parallel()
	st := node.Station{Callsign: "n0call", DMRID: 3100001, NXDNID: 4321}
	modes := []node.ModeInfo{
		{Name: mode.BM, Settings: mode.Settings{Values: map[string]string{"dmr_id": "3100002", "callsign": "N0CALL-B"}}},
		{Name: mode.Beacon, Settings: mode.Settings{Values: map[string]string{"dmr_id": "3100003"}}},
		{Name: mode.NXDN, Settings: mode.Settings{Values: map[string]string{"nxdn_id": "4322", "dmr_id": "3100001"}}},
		{Name: mode.TGIF, Settings: mode.Settings{Values: map[string]string{"dmr_id": "bad"}}},
	}
	calls, ids := ownIdentity(st, modes)
	if want := []string{"N0CALL", "N0CALL-B"}; !slices.Equal(calls, want) {
		t.Errorf("calls %v, want %v", calls, want)
	}
	if want := []string{"3100001", "4321", "3100002", "3100003", "4322"}; !slices.Equal(ids, want) {
		t.Errorf("ids %v, want %v", ids, want)
	}
}
