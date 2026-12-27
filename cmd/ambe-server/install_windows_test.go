package main

import "testing"

func TestServiceSID(t *testing.T) {
	// Windows has this one on every computer.
	if got := serviceSID("TrustedInstaller"); got != "S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464" {
		t.Error(got)
	}
}

func TestPanelURL(t *testing.T) {
	for address, want := range map[string]string{":2460": "http://localhost:2460", "0.0.0.0:80": "http://localhost:80", "192.168.1.50:2460": "http://192.168.1.50:2460", "shack:2460": "http://shack:2460"} {
		if got := panelURL(address); got != want {
			t.Errorf("%s: %s", address, got)
		}
	}
}
