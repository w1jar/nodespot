package mode

import "testing"

func TestDialDigits(t *testing.T) {
	want := map[string]int{YSF: 5, NXDN: 5, P25: 5, M17: 5, AllStar: 6, EchoLink: 6, BM: 0, EchoTest: 0}
	for name, n := range want {
		if got := DialDigits(name); got != n {
			t.Errorf("%s: %d, want %d", name, got, n)
		}
	}
}

func TestMaxDialPrefix(t *testing.T) {
	if got := MaxDialPrefix(5); got != 166 {
		t.Errorf("5 digits: %d", got)
	}
	if got := MaxDialPrefix(6); got != 15 {
		t.Errorf("6 digits: %d", got)
	}
	// The largest prefix and number still fit in 24 bits; one more does not.
	for _, d := range []int{5, 6} {
		hi := MaxDialPrefix(d)
		if _, ok := DialTG(hi, d, uint64(pow10(d)-1)); !ok {
			t.Errorf("%d digits: prefix %d does not fit", d, hi)
		}
		if _, ok := DialTG(hi+1, d, uint64(pow10(d)-1)); ok {
			t.Errorf("%d digits: prefix %d fits", d, hi+1)
		}
	}
}

func TestDialTGAndDialedNumber(t *testing.T) {
	cases := []struct {
		prefix uint32
		digits int
		n      uint64
		tg     uint32
		ok     bool
	}{
		{7, 5, 12345, 712345, true},
		{7, 5, 10, 700010, true},
		{7, 6, 1999, 7001999, true},
		{7, 6, 123456, 7123456, true},
		{7, 5, 123456, 0, false}, // too many digits
		{7, 5, 0, 0, false},
		{0, 5, 1, 0, false},
		{200, 5, 1, 0, false}, // beyond 24 bits
	}
	for _, c := range cases {
		tg, ok := DialTG(c.prefix, c.digits, c.n)
		if ok != c.ok || (ok && tg != c.tg) {
			t.Errorf("DialTG(%d,%d,%d) = %d,%v", c.prefix, c.digits, c.n, tg, ok)
			continue
		}
		if ok {
			if got := DialedNumber(c.prefix, c.digits, tg); uint64(got) != c.n {
				t.Errorf("DialedNumber(%d,%d,%d) = %d, want %d", c.prefix, c.digits, tg, got, c.n)
			}
		}
	}
	if got := DialedNumber(7, 5, 91); got != 0 {
		t.Errorf("TG 91 dials %d", got)
	}
	if got := DialedNumber(7, 5, 4000); got != 0 {
		t.Errorf("TG 4000 dials %d", got)
	}
	if got := DialedNumber(7, 5, 800010); got != 0 {
		t.Errorf("another prefix dials %d", got)
	}
}

func TestParseDialPrefixPerMode(t *testing.T) {
	if p, err := ParseDialPrefix("", 5); err != nil || p != 0 {
		t.Errorf("empty: %d %v", p, err)
	}
	if p, err := ParseDialPrefix(" 9 ", 6); err != nil || p != 9 {
		t.Errorf("9: %d %v", p, err)
	}
	for _, c := range []struct {
		v string
		d int
	}{{"0", 5}, {"167", 5}, {"16", 6}, {"x", 5}, {"-1", 6}} {
		if _, err := ParseDialPrefix(c.v, c.d); err == nil {
			t.Errorf("%q with %d digits accepted", c.v, c.d)
		}
	}
}

func TestParseUnlinkTG(t *testing.T) {
	if u, err := ParseUnlinkTG("4000", 7, 5); err != nil || u != 4000 {
		t.Errorf("4000: %d %v", u, err)
	}
	for _, c := range []struct {
		v      string
		prefix uint32
		d      int
	}{{"0", 7, 5}, {"16777216", 7, 5}, {"9990", 7, 5}, {"700123", 7, 5}, {"7001999", 7, 6}, {"abc", 7, 5}} {
		if _, err := ParseUnlinkTG(c.v, c.prefix, c.d); err == nil {
			t.Errorf("%q (prefix %d, %d digits) accepted", c.v, c.prefix, c.d)
		}
	}
	// 700123 is outside the 6-digit range of prefix 7 (7000000 and up).
	if _, err := ParseUnlinkTG("700123", 7, 6); err != nil {
		t.Errorf("700123 with 6 digits: %v", err)
	}
}

func TestDMRRadioDefaultsAndSettings(t *testing.T) {
	for _, name := range []string{YSF, NXDN, AllStar, EchoLink, P25, M17} {
		if p, u := DMRRadio(name, Settings{}); p != DefaultDialPrefix || u != DefaultUnlinkTG {
			t.Errorf("%s defaults %d %d", name, p, u)
		}
		s := Settings{Values: map[string]string{KeyDMRDialPrefix: "9", KeyDMRUnlinkTG: "4100"}}
		if p, u := DMRRadio(name, s); p != 9 || u != 4100 {
			t.Errorf("%s set %d %d", name, p, u)
		}
		if errs := CheckDMRRadio(name, s); len(errs) != 0 {
			t.Errorf("%s: %v", name, errs)
		}
	}
	// A prefix too large for six digits is fine for five.
	s := Settings{Values: map[string]string{KeyDMRDialPrefix: "100"}}
	if errs := CheckDMRRadio(YSF, s); len(errs) != 0 {
		t.Errorf("ysf: %v", errs)
	}
	if errs := CheckDMRRadio(AllStar, s); len(errs) != 1 {
		t.Errorf("allstar: %v", errs)
	}
	// The unlink talkgroup may not be inside the dial range.
	s = Settings{Values: map[string]string{KeyDMRUnlinkTG: "712345"}}
	if errs := CheckDMRRadio(P25, s); len(errs) != 1 {
		t.Errorf("p25 unlink in range: %v", errs)
	}
}

func TestDialTargetPerMode(t *testing.T) {
	ok := []struct {
		name string
		n    uint32
		id   string
	}{
		{AllStar, 1999, "1999"},
		{AllStar, 123456, "123456"},
		{EchoLink, 123456, "123456"},
		{EchoLink, 1, "1"},
		{P25, 10100, "10100"},
		{P25, 65535, "65535"},
		{M17, 12302, "M17-123 B"},
		{M17, 1, "M17-000 A"},
		{M17, 12326, "M17-123 Z"},
	}
	for _, c := range ok {
		tg, err := DialTarget(c.name, c.n)
		if err != nil || tg.ID != c.id {
			t.Errorf("%s %d: %q %v, want %q", c.name, c.n, tg.ID, err, c.id)
		}
	}
	bad := []struct {
		name string
		n    uint32
	}{
		{AllStar, 12}, {AllStar, 999}, {EchoLink, 0}, {P25, 0}, {P25, 65536}, {P25, 99999},
		{M17, 12300}, {M17, 12327}, {BM, 91}, {EchoTest, 1},
	}
	for _, c := range bad {
		if tg, err := DialTarget(c.name, c.n); err == nil {
			t.Errorf("%s %d: %q accepted", c.name, c.n, tg.ID)
		}
	}
}

func TestDialFields(t *testing.T) {
	for _, name := range []string{YSF, NXDN, AllStar, EchoLink, P25, M17} {
		p, u := DialPrefixField(name), UnlinkTGField(name)
		if p.Key != KeyDMRDialPrefix || u.Key != KeyDMRUnlinkTG {
			t.Errorf("%s keys %q %q", name, p.Key, u.Key)
		}
		if !p.HatOnly || !p.Advanced || !u.HatOnly || !u.Advanced {
			t.Errorf("%s: fields must be hat-only and advanced", name)
		}
		if p.Help == "" || u.Help == "" {
			t.Errorf("%s: no help", name)
		}
	}
}
