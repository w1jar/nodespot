package hostlists

import "testing"

func TestIsBMHost(t *testing.T) {
	items := ParseDMR([]byte("BM_3104_United_States\t\t0000\t\t3104.master.example.net\t\tpassw0rd\t\t62031\n" +
		"FreeDMR_Example\t\t0000\t\tfree.example.net\t\tpassw0rd\t\t62031\n"))
	for host, want := range map[string]bool{"3104.master.example.net": true, "3104.MASTER.example.net": true,
		"free.example.net": false, "other.example.net": false, "": false} {
		if got := IsBMHost(items, host); got != want {
			t.Errorf("IsBMHost(%q) = %v, want %v", host, got, want)
		}
	}
	if IsBMHostFile(t.TempDir(), "3104.master.example.net") {
		t.Error("missing file counts as BM")
	}
}
