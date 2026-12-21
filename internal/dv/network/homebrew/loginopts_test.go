package homebrew

import "testing"

func TestRedactOptions(t *testing.T) {
	for in, want := range map[string]string{
		"TS2=91;PASS=example1": "TS2=91;PASS=<redacted>",
		"pass=example1":        "pass=<redacted>",
		"TS1=91;TIMER=30;":     "TS1=91;TIMER=30;",
		"":                     "",
		"ForceDMO=1;DashboardToken=s3cret;TalkerAlias=on": "ForceDMO=1;DashboardToken=<redacted>;TalkerAlias=on",
	} {
		if got := RedactOptions(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}
