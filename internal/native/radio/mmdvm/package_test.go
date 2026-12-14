package mmdvm

import (
	"strings"
	"testing"
)

func TestPackageName(t *testing.T) {
	long := strings.Repeat("A", 50) + "-v1.0.0 20240101"
	for _, c := range []struct {
		desc   string
		duplex bool
		want   string
	}{
		{"MMDVM_HS-v1.6.1 20231115_WPSD 14.7456MHz dual ADF7021 FW by AUTHORS. GitID #7e16099", true, "MMDVM_MMDVM_HS"},
		{"MMDVM_HS-v1.6.1 20231115 14.7456MHz ADF7021 FW by AUTHORS", false, "MMDVM_MMDVM_HS"},
		{"MMDVM_HS_Hat-v1.4.17 20190529 14.7456MHz ADF7021 FW by CA6JAU GitID #cc451c4", false, "MMDVM_MMDVM_HS_Hat"},
		{"MMDVM_HS_Dual_Hat-v1.4.17 20190529 14.7456MHz dual ADF7021", true, "MMDVM_MMDVM_HS_Dual_Hat"},
		{"ZUMspot-v1.6.0 20220905 14.7456MHz ADF7021 FW by CA6JAU", false, "MMDVM_ZUMspot"},
		{"DVMEGA HR3.26", false, "MMDVM_DVMega"},
		{"Nano_hotSPOT-v1.5.2 20201108", false, "MMDVM_Nano_hotSPOT"},
		{"Nano_DV-v1.4.3", false, "MMDVM_Nano_DV"},
		{"D2RG_MMDVM_HS-v1.4.17", false, "MMDVM_D2RG_MMDVM_HS"},
		{"OpenGD77_HS v0.1", false, "MMDVM_OpenGD77_HS"},
		{"SkyBridge-v1.5.2", false, "MMDVM_SkyBridge"},
		{"MMDVM 20200101 TCXO (D-Star/DMR/System Fusion/P25/NXDN/POCSAG/FM/AX.25)", true, "MMDVM"},
		{"MMDVM 20200101 TCXO", false, "MMDVM_DMO"},
		{"LoneStar_MMDVM-v1.0.0 20240101", false, "MMDVM_LoneStar_MMDVM"},
		{long, false, "MMDVM_" + strings.Repeat("A", 34)},
		{"", true, "MMDVM"},
		{"  ", false, "MMDVM"},
		{"Böard-v1.0", false, "MMDVM"},
	} {
		got := PackageName(c.desc, c.duplex)
		if got != c.want {
			t.Errorf("PackageName(%q, %v) = %q, want %q", c.desc, c.duplex, got, c.want)
		}
		if len(got) > 40 || !strings.HasPrefix(got, "MMDVM") {
			t.Errorf("PackageName(%q) = %q: longer than 40 or not MMDVM", c.desc, got)
		}
	}
}
