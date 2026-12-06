package mode

import "testing"

func TestBaseOfAndIsDMRPlus(t *testing.T) {
	for id, want := range map[string]string{
		"dmr": "dmr", "dmr:k3x9a2": "dmr", "bm": "bm", "tgif": "tgif", "dmr-other": "dmr-other", "dmr:": "dmr:", "ysf": "ysf",
	} {
		if got := BaseOf(id); got != want {
			t.Errorf("BaseOf(%q) = %q, want %q", id, got, want)
		}
	}
	for id, want := range map[string]bool{"dmr": true, "dmr:abc-1": true, "dmr:": false, "dmr:A B": false, "bm": false, "dmrx": false, "": false} {
		if got := IsDMRPlus(id); got != want {
			t.Errorf("IsDMRPlus(%q) = %v, want %v", id, got, want)
		}
	}
}

func TestNextConnectionCodeAndValidateFor(t *testing.T) {
	conns := []Connection{{ID: "dmr", Name: "A"}, {ID: "dmr:b", Name: "B"}}
	p := DialPlan{Codes: map[string]uint32{"dmr": 9003, "dmr:b": FirstConnectionCode}}
	if c := p.NextConnectionCode(); c != FirstConnectionCode+1 {
		t.Errorf("next code %d", c)
	}
	if errs := p.ValidateFor(conns); len(errs) != 0 {
		t.Errorf("valid plan: %v", errs)
	}
	// A code used twice is refused.
	p.Codes["dmr:b"] = 9003
	if errs := p.ValidateFor(conns); len(errs) == 0 {
		t.Error("a duplicate code passed")
	}
	// A code for a connection that does not exist is refused by Validate.
	p.Codes["dmr:b"] = FirstConnectionCode
	if errs := p.ValidateFor(conns[:1]); len(errs) == 0 {
		t.Error("a code of an unknown connection passed")
	}
	if c, ok := p.ModeOfCode(FirstConnectionCode); !ok || c != "dmr:b" {
		t.Errorf("ModeOfCode = %q %v", c, ok)
	}
}
