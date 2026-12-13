package network

import "testing"

func TestCallHeaderCallsign(t *testing.T) {
	for _, tc := range []struct {
		h    CallHeader
		want string
	}{
		{CallHeader{Src: "1234567", SrcID: 1234567}, ""},
		{CallHeader{Src: "N0CALL", SrcID: 1234567}, "N0CALL"},
		{CallHeader{Src: "", SrcID: 1234567}, ""},
		{CallHeader{Src: "N0CALL"}, "N0CALL"},
		{CallHeader{Src: "7654321", SrcID: 1234567}, "7654321"},
	} {
		if got := tc.h.Callsign(); got != tc.want {
			t.Errorf("%+v: %q, want %q", tc.h, got, tc.want)
		}
	}
}

func TestStaticsHas(t *testing.T) {
	s := Statics{Known: true, Slot: [3][]uint32{0: {9}, 1: {262}, 2: {91}}}
	for _, c := range []struct {
		slot int
		tg   uint32
		want bool
	}{
		{2, 91, true}, {1, 91, false}, {1, 262, true}, {2, 262, false},
		{1, 9, true}, {2, 9, true}, {0, 262, true}, {0, 91, true}, {2, 3100, false}, {2, 0, false},
	} {
		if got := s.Has(c.slot, c.tg); got != c.want {
			t.Errorf("Has(%d, %d) = %v", c.slot, c.tg, got)
		}
	}
	if (Statics{Slot: s.Slot}).Has(2, 91) {
		t.Error("unknown statics count")
	}
}
