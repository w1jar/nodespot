package config

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/w1jar/nodespot/internal/ambeserver/devices"
)

// ports are paths of two serial ports.
var ports = [2]string{"/dev/serial/by-id/usb-FTDI_FT230X_Basic_UART_DA0123-if00-port0", "/dev/ttyUSB1"}

func TestDefault(t *testing.T) {
	s, err := Load(filepath.Join(t.TempDir(), "none.json"))
	if err != nil || !reflect.DeepEqual(s, Default()) {
		t.Fatalf("%+v %v", s, err)
	}
	if err := s.Check(); err != nil {
		t.Error(err)
	}
	if want := []Channel{{Port: 2460, Type: Software}, {Port: 2461, Type: Software}}; s.Encoders[0].Share || s.Encoders[1].Share || !reflect.DeepEqual(s.Channels(), want) {
		t.Errorf("not a software encoder for each timeslot, for this machine only: %+v", s)
	}
}

func TestSaveAndLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	s := Settings{Idle: 3, Encoders: []Encoder{
		{Name: "A", Type: Stick, Port: 2460, Device: ports[0], Baud: 230400, More: []int{2461, 2462}},
		{Name: "B", Type: Software, Port: 2470, Share: true},
	}}
	if err := s.Save(path); err != nil {
		t.Fatal(err)
	}
	if got, err := Load(path); err != nil || !reflect.DeepEqual(got, s) {
		t.Errorf("%+v %v", got, err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Error("a broken file was taken")
	}
}

func TestCheck(t *testing.T) {
	for want, change := range map[string]func(*Settings){
		"idle":           func(s *Settings) { s.Idle = 0 },
		"at most":        func(s *Settings) { s.Encoders = make([]Encoder, MaxEncoders+1) },
		"no name":        func(s *Settings) { s.Encoders[0].Name = "  " },
		"longer":         func(s *Settings) { s.Encoders[0].Name = strings.Repeat("x", 41) },
		"cannot be show": func(s *Settings) { s.Encoders[0].Name = "a\nb" },
		"are called":     func(s *Settings) { s.Encoders[1].Name = s.Encoders[0].Name },
		"UDP port":       func(s *Settings) { s.Encoders[0].Port = 80 },
		"baud":           func(s *Settings) { s.Encoders[0].Baud = 9600 },
		"unknown type":   func(s *Settings) { s.Encoders[0].Type = "" },
		"same serial":    func(s *Settings) { s.Encoders[1].Device = s.Encoders[0].Device },
		`"/etc/passwd"`:  func(s *Settings) { s.Encoders[0].Device = "/etc/passwd" },
		`"/dev/../etc`:   func(s *Settings) { s.Encoders[0].Device = "/dev/../etc/passwd" },
		`"/dev/serial/`:  func(s *Settings) { s.Encoders[0].Device = "/dev/serial/by-id/../../sda" },
		"both or neith":  func(s *Settings) { s.Encoders[1].Share = true },
		`"" is not`:      func(s *Settings) { s.Encoders[0].Device = "" },
	} {
		s := Settings{Idle: 5, Encoders: []Encoder{
			{Name: "A", Type: Stick, Port: 2460, Device: ports[0]},
			{Name: "B", Type: Stick, Port: 2460, Device: ports[1]},
		}}
		if err := s.Check(); err != nil {
			t.Fatal(err)
		}
		change(&s)
		if err := s.Check(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

// Builds before 1.9.0 shared all encoders or none.
func TestShareFromBefore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	old := `{"share":true,"idle":10,"encoders":[{"name":"A","type":"software","port":2460},{"name":"B","type":"software","port":2461}]}`
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Load(path)
	if err != nil || s.Share || !s.Encoders[0].Share || !s.Encoders[1].Share {
		t.Errorf("%+v %v", s, err)
	}
}

// The names of the first 1.9 builds.
func TestOldNames(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	old := `{"idle":10,"encoders":[{"name":"Encoder 1","type":"software","port":2460},{"name":"Encoder 2","type":"software","port":2461},{"name":"Vocoder 2","type":"software","port":2462}]}`
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Load(path)
	if err != nil || s.Encoders[0].Name != "Vocoder 1" || s.Encoders[1].Name != "Encoder 2" { // that name is taken
		t.Errorf("%+v %v", s, err)
	}
}

func TestChannels(t *testing.T) {
	s := Settings{Encoders: []Encoder{
		{Type: Stick, Port: 2460, More: []int{2461, 2462}},
		{Type: Software, Port: 2470},
		{Type: Stick, Port: 2470}, // a pool
		{Type: Software, Port: 2461},
	}}
	want := []Channel{{Port: 2460, Type: Stick}, {Port: 2461, Type: Stick}, {Port: 2462, Type: Stick}, {Port: 2470, Type: Software}}
	if got := s.Channels(); !reflect.DeepEqual(got, want) {
		t.Errorf("%v", got)
	}
}

func TestFit(t *testing.T) {
	three, one := map[string]int{"S": 3}, map[string]int{"S": 1}
	for name, tt := range map[string]struct {
		port   int
		more   []int
		others []int // the ports of software encoders
		has    map[string]int
		want   []int
	}{
		"found":                    {2460, nil, nil, three, []int{2461, 2462}},
		"another has one":          {2460, nil, []int{2461}, three, []int{2462, 2463}},
		"all good":                 {2460, []int{2470, 2480}, []int{2461}, three, []int{2470, 2480}},
		"one channel after all":    {2460, []int{2461, 2462}, nil, one, nil},
		"not known: as it was":     {2460, []int{2461, 2462}, nil, nil, []int{2461, 2462}},
		"another took one":         {2460, []int{2461, 2462}, []int{2462}, nil, []int{2461, 2463}},
		"at the end":               {65535, nil, []int{65534}, three, []int{65533, 65532}},
		"not a port, or the first": {2460, []int{80, 2460}, nil, nil, []int{2461, 2462}},
		"twice":                    {2460, []int{2461, 2461}, nil, nil, []int{2461, 2462}},
		"too many":                 {2460, []int{2461, 2462, 2463}, nil, nil, []int{2461, 2462}},
	} {
		s := Settings{Idle: 5, Encoders: []Encoder{{Name: "S", Type: Stick, Device: ports[0], Port: tt.port, More: tt.more}}}
		for i, p := range tt.others {
			s.Encoders = append(s.Encoders, Encoder{Name: string(rune('a' + i)), Type: Software, Port: p})
		}
		changed := s.Fit(tt.has)
		if got := s.Encoders[0].More; !slices.Equal(got, tt.want) || changed == slices.Equal(tt.more, tt.want) {
			t.Errorf("%s: %v, changed %v", name, got, changed)
		}
		if s.Fit(tt.has) {
			t.Errorf("%s: changed again", name)
		}
		if err := s.Check(); err != nil || !slices.Equal(s.Encoders[0].More, tt.want) {
			t.Errorf("%s: %v %v", name, err, s.Encoders[0].More)
		}
	}
	// Two sticks do not get the same ones, and software has none.
	s := Settings{Encoders: []Encoder{{Name: "S", Type: Stick, Port: 2460}, {Name: "T", Type: Stick, Port: 2461}, {Name: "U", Type: Software, Port: 2470, More: []int{2471}}}}
	s.Fit(map[string]int{"S": 3, "T": 3, "U": 3})
	if a, b, c := s.Encoders[0].More, s.Encoders[1].More, s.Encoders[2].More; !slices.Equal(a, []int{2462, 2463}) || !slices.Equal(b, []int{2464, 2465}) || c != nil {
		t.Errorf("%v %v %v", a, b, c)
	}
}

// Earlier 1.9 builds let the owner say that a stick has three channels: now
// the chip says so.
func TestOldSplit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	old := `{"idle":10,"encoders":[{"name":"S","type":"stick","device":"/dev/ttyUSB1","port":2460,"split":true}]}`
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	if s, err := Load(path); err != nil || s.Encoders[0].More != nil {
		t.Errorf("%+v %v", s, err)
	}
}

func TestImport(t *testing.T) {
	for name, tt := range map[string]struct {
		node string
		want []Encoder
	}{
		"software": {`{"version":1,"station":{"callsign":"N0CALL","advanced":{}}}`, Default().Encoders},
		"no radio": {`{}`, Default().Encoders},
		"stick": {`{"station":{"advanced":{"vocoder":"usb","ambeDevice":"/dev/ttyUSB1","ambeBaud":230400}}}`,
			[]Encoder{{Name: "Stick 1", Type: Stick, Port: 2460, Device: "/dev/ttyUSB1", Baud: 230400}}},
		"server": {`{"station":{"advanced":{"vocoder":"server","ambeServer":"192.0.2.10"}}}`, []Encoder{}},
	} {
		dir := t.TempDir()
		path, node := filepath.Join(dir, "settings.json"), filepath.Join(dir, "node.json")
		if err := os.WriteFile(node, []byte(tt.node), 0o600); err != nil {
			t.Fatal(err)
		}
		if done, err := Import(path, node); !done || err != nil {
			t.Errorf("%s: %v %v", name, done, err)
		}
		s, err := Load(path)
		if err != nil || !reflect.DeepEqual(s.Encoders, tt.want) {
			t.Errorf("%s: %+v %v", name, s, err)
		}
		if b, _ := os.ReadFile(node); string(b) != tt.node {
			t.Errorf("%s: the node's file has changed", name)
		}
		// Only once: what the owner changes after that stays.
		if done, err := Import(path, node); done || err != nil {
			t.Errorf("%s, again: %v %v", name, done, err)
		}
	}
	path := filepath.Join(t.TempDir(), "settings.json")
	if done, err := Import(path, path+".none"); done || err != nil {
		t.Errorf("no node.json: %v %v", done, err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("settings without a node.json")
	}
}

func TestForOthers(t *testing.T) {
	all := func(e []Encoder) []Encoder {
		e = slices.Clone(e)
		for i := range e {
			e[i].Share = true
		}
		return e
	}
	if s := Default().ForOthers(nil); !reflect.DeepEqual(s.Encoders, all(Default().Encoders)) {
		t.Errorf("no sticks: %+v", s)
	}
	found := []devices.Port{{Path: ports[0], Stick: true}, {Path: ports[1], Stick: true}, {Path: "/dev/ttyAMA0"}}
	s := Default().ForOthers(nil).ForOthers(found) // again, with the sticks plugged in
	if err := s.Check(); err != nil || !s.Encoders[0].Share || !s.Encoders[1].Share ||
		!reflect.DeepEqual(s.Channels(), []Channel{{2460, Stick, true}, {2461, Stick, true}}) {
		t.Errorf("two sticks: %+v %v", s, err)
	}
	mine := Settings{Idle: 5, Encoders: []Encoder{{Name: "A", Type: Software, Port: 3000}}}
	if s := mine.ForOthers(found); mine.Encoders[0].Share || !reflect.DeepEqual(s.Encoders, all(mine.Encoders)) {
		t.Errorf("the owner's own: %+v", s)
	}
}
