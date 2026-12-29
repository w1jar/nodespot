package server

import (
	"bytes"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/ambeserver/dv3k"
)

func TestSoftResets(t *testing.T) {
	rate := dv3k.New(dv3k.Control, rateP...)
	for _, x := range []struct {
		name     string
		in, want []byte
	}{
		{"plain", dv3k.New(dv3k.Control, dv3k.FieldReset), dv3k.New(dv3k.Control, packetMode...)},
		{"parity", dv3k.NewParity(dv3k.Control, dv3k.FieldReset), dv3k.NewParity(dv3k.Control, packetMode...)},
		{"more fields", dv3k.NewParity(dv3k.Control, dv3k.FieldReset, dv3k.FieldProductID), dv3k.NewParity(dv3k.Control, append(bytes.Clone(packetMode), dv3k.FieldProductID)...)},
		{"its own", dv3k.New(dv3k.Control, dv3k.FieldSoftReset, 1, 2, 3, 4, 5, 6), nil},
		{"rate", rate, nil},
		{"voice", encode, nil},
		{"damaged", []byte{0x61, 0, 3, dv3k.Control, dv3k.FieldReset, dv3k.FieldParity, 0}, nil},
	} {
		if x.want == nil {
			x.want = x.in
		}
		if got := softResets(x.in); !bytes.Equal(got, x.want) {
			t.Errorf("%s: % x, want % x", x.name, got, x.want)
		}
		// The packets around it stay.
		if got, want := softResets(append(append(bytes.Clone(rate), x.in...), encode...)), append(append(bytes.Clone(rate), x.want...), encode...); !bytes.Equal(got, want) {
			t.Errorf("%s between others: % x, want % x", x.name, got, want)
		}
	}
	// The bytes that other AMBEservers send.
	if got := dv3k.New(dv3k.Control, packetMode...); !bytes.Equal(got, []byte{0x61, 0, 7, 0, 0x34, 5, 0, 0, 0x0F, 0, 0}) {
		t.Errorf("% x", got)
	}
}

// A board whose pins say codec mode works, also after a client's plain reset
// and for the next client.
func TestCodecModeBoard(t *testing.T) {
	const idle = 200 * time.Millisecond
	k := &stick{}
	k.chip.Codec = true
	r := startSticks(t, idle, k)
	for n := range 2 {
		c := r.client()
		if _, ok := c.coded(); !ok {
			t.Fatalf("client %d: no voice", n)
		}
		if a := c.ask(dv3k.New(dv3k.Control, dv3k.FieldReset)); len(a) < 5 || a[4] != dv3k.FieldReady {
			t.Fatalf("client %d: reset answered % x", n, a)
		}
		if a := c.ask(encode); len(a) < 5 || a[3] != dv3k.Channel { // with parity now
			t.Fatalf("client %d: no voice after its reset: % x", n, a)
		}
		time.Sleep(idle + 50*time.Millisecond)
	}
}

// A chip that does not take the reset with a configuration works as before,
// and a client's plain reset reaches it.
func TestNoSoftReset(t *testing.T) {
	k := &stick{}
	k.chip.NoSoftReset = true
	r := startSticks(t, time.Minute, k)
	c := r.client()
	if a := c.ask(dv3k.New(dv3k.Control, dv3k.FieldReset)); len(a) < 5 || a[4] != dv3k.FieldReady {
		t.Fatalf("reset answered % x", a)
	}
	if a := c.ask(encode); len(a) < 5 || a[3] != dv3k.Channel {
		t.Fatalf("encode answered % x", a)
	}
	if r.opened() != 1 {
		t.Errorf("opened %d times", r.opened())
	}
}
