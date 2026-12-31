// SPDX-License-Identifier: GPL-3.0-or-later

package dstar

import "testing"

func TestParseCommand(t *testing.T) {
	for ur, want := range map[string]string{
		"REF001CL": "REF001 C", "XRF757AL": "XRF757 A", "XLX307DL": "XLX307 D", "DCS001ZL": "DCS001 Z",
	} {
		c, ok := ParseCommand(ur)
		if !ok || c.Unlink || c.Target.String() != want {
			t.Errorf("%q: %+v %v", ur, c, ok)
		}
	}
	if c, ok := ParseCommand("       U"); !ok || !c.Unlink {
		t.Errorf("unlink: %+v %v", c, ok)
	}
	for _, ur := range []string{CQ, "", "U", "U       ", "       E", "       I", "       L", "N0CALL  ", "N0CALL L",
		"REF001C ", "REF001 L", "REF0011L", "REF001cL", "ref001CL", "ABC001CL", "/N0CALLL", "REF001CLL"} {
		if c, ok := ParseCommand(ur); ok {
			t.Errorf("%q taken as %v", ur, c)
		}
	}
}
