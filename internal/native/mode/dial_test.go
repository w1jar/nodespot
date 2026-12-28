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

func TestParseUnlinkTG(t *testing.T) {
	if u, err := ParseUnlinkTG("4000"); err != nil || u != 4000 {
		t.Errorf("4000: %d %v", u, err)
	}
	if u, err := ParseUnlinkTG(" "); err != nil || u != 0 {
		t.Errorf("empty: %d %v", u, err)
	}
	// With no prefix, a number in the old 7xxxxx range is a fine unlink TG.
	if u, err := ParseUnlinkTG("712345"); err != nil || u != 712345 {
		t.Errorf("712345: %d %v", u, err)
	}
	for _, v := range []string{"0", "16777216", "9990", "abc", "-1"} {
		if _, err := ParseUnlinkTG(v); err == nil {
			t.Errorf("%q accepted", v)
		}
	}
}

func TestDGID(t *testing.T) {
	for id, want := range map[string]struct {
		refl string
		dgid int
		id   string
	}{
		"12345":              {"12345", 0, "12345"},
		" 12345#22 ":         {"12345", 22, "12345#22"},
		"12345#07":           {"12345", 7, "12345#7"},
		"12345#0":            {"12345", 0, "12345"},
		"192.0.2.9:42000#99": {"192.0.2.9:42000", 99, "192.0.2.9:42000#99"},
		"12345#100":          {"12345#100", 0, "12345#100"},
		"12345#":             {"12345#", 0, "12345#"},
		"12345#-1":           {"12345#-1", 0, "12345#-1"},
		"#22":                {"#22", 0, "#22"},
	} {
		refl, dgid := SplitDGID(id)
		if refl != want.refl || dgid != want.dgid || JoinDGID(refl, dgid) != want.id {
			t.Errorf("%q: %q, %d, %q", id, refl, dgid, JoinDGID(refl, dgid))
		}
	}
	if tg, ok := TargetTG(YSF, "12345#22"); !ok || tg != 12345 {
		t.Errorf("YSF: %d %v", tg, ok)
	}
	if _, ok := TargetTG(NXDN, "12345#22"); ok {
		t.Error("NXDN has no DG-ID")
	}
}

func TestTargetTG(t *testing.T) {
	ok := []struct {
		name, id string
		tg       uint32
	}{
		{YSF, "12345", 12345},
		{YSF, "00012", 12},
		{NXDN, "10100", 10100},
		{P25, "10100", 10100},
		{AllStar, "1999", 1999},
		{EchoLink, " 123456 ", 123456},
		{M17, "M17-123 B", 12302},
		{M17, "M17-XOR C", 96703},
		{M17, "m17-xor z", 96726},
		{M17, "M17-000 A", 1},
	}
	for _, c := range ok {
		if tg, got := TargetTG(c.name, c.id); !got || tg != c.tg {
			t.Errorf("%s %q: %d %v, want %d", c.name, c.id, tg, got, c.tg)
		}
		if tg := ReceiveTG(c.name, c.id); tg != c.tg {
			t.Errorf("ReceiveTG %s %q = %d", c.name, c.id, tg)
		}
	}
	// A dialed number maps to the same TG it was dialed on.
	for _, c := range []struct {
		name string
		n    uint32
	}{{AllStar, 1999}, {EchoLink, 123456}, {P25, 10100}, {M17, 12302}} {
		tg, err := DialTarget(c.name, c.n)
		if err != nil {
			t.Fatal(err)
		}
		if got, ok := TargetTG(c.name, tg.ID); !ok || got != c.n {
			t.Errorf("%s %d: round trip %d %v", c.name, c.n, got, ok)
		}
	}
	bad := []struct{ name, id string }{
		{AllStar, "n/a"}, {AllStar, "0"}, {AllStar, "16777216"}, {EchoLink, ""}, {YSF, "abc"},
		{M17, "M17-XOR"}, {M17, "M17-A_B C"}, {M17, "M17-XOR 1"}, {M17, "M17-LONG C"}, {BM, "91"}, {EchoTest, "1"},
	}
	for _, c := range bad {
		if tg, ok := TargetTG(c.name, c.id); ok {
			t.Errorf("%s %q: %d accepted", c.name, c.id, tg)
		}
		if tg := ReceiveTG(c.name, c.id); tg != FallbackTG {
			t.Errorf("%s %q: receive TG %d, want the fallback %d", c.name, c.id, tg, FallbackTG)
		}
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
		{AllStar, 12}, {AllStar, 999}, {AllStar, 1000000}, {EchoLink, 0}, {EchoLink, 1000000}, {P25, 0}, {P25, 65536}, {P25, 99999}, {P25, 100000},
		{M17, 12300}, {M17, 12327}, {M17, 100001}, {BM, 91}, {EchoTest, 1},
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
