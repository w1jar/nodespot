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

func TestKeypadCode(t *testing.T) {
	for in, want := range map[string]string{
		"123": "123", "XOR": "967", "xor": "967", "ABC": "222", "BAC": "222",
		"PQRS": "7777", "TUV": "888", "WXYZ": "9999", "JKL": "555", "GHI": "444", "DEF": "333", "MNO": "666",
		"A-B": "", "": "",
	} {
		if got := KeypadCode(in); got != want {
			t.Errorf("KeypadCode(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDialM17(t *testing.T) {
	known := []string{"M17-XOR", "m17-abc", "M17-BAC B", "M17-123", "M17-ABC"}
	ok := []struct {
		n    uint32
		list []string
		id   string
	}{
		{96702, known, "M17-XOR B"}, // letters, one match
		{96726, known, "M17-XOR Z"}, // module Z
		{12302, known, "M17-123 B"}, // all digits
		{45601, nil, "M17-456 A"},   // numeric, no list
		{12302, []string{"M17-123"}, "M17-123 B"},
	}
	for _, c := range ok {
		tg, err := DialM17(c.n, c.list)
		if err != nil || tg.ID != c.id {
			t.Errorf("%d: %q %v, want %q", c.n, tg.ID, err, c.id)
		}
	}
	_, err := DialM17(22201, known)
	if err == nil || err.Error() != "M17 code 222 matches M17-ABC and M17-BAC: dial plan cannot pick one" {
		t.Errorf("collision: %v", err)
	}
	if tg, err := DialM17(77701, known); err != nil || tg.ID != "M17-777 A" {
		t.Errorf("no match: %q %v", tg.ID, err)
	}
	if _, err := DialM17(96700, known); err == nil {
		t.Error("module 00 accepted")
	}
}
