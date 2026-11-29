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
