package server

import (
	"bytes"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/ambeserver/dv3k"
	"github.com/w1jar/nodespot/internal/ambeserver/emu"
)

func TestAsR(t *testing.T) {
	c, n0 := byte(dv3k.Control), "\x00"
	f, r := "\x30"+nameF+n0, "\x30"+nameR+n0
	v, w := "\x31V121.E100.XXXX.C110.G514.R014.A0030608.C0020208"+n0, "\x31"+versionR+n0
	for _, x := range [][2]string{
		{f, r}, {v, w}, {f + v, r + w}, {v + f, w + r},
		{"\x40\x00" + f, "\x40\x00" + r},
		{"\x30" + nameF, r},              // without the zero at its end
		{f + "\x0a\x00", r + "\x0a\x00"}, // and the answer to a rate
		{"\x39", "\x39"}, {"\x0a\x00", "\x0a\x00"}, {"\x36\x30\x31\x00", "\x36\x30\x31\x00"},
	} {
		if got, want := asR(dv3k.New(c, []byte(x[0])...)), dv3k.New(c, []byte(x[1])...); !bytes.Equal(got, want) {
			t.Errorf("%q: %q, want %q", x[0], got, want)
		}
		if got, want := asR(dv3k.NewParity(c, []byte(x[0])...)), dv3k.NewParity(c, []byte(x[1])...); !bytes.Equal(got, want) {
			t.Errorf("%q with parity: %q, want %q", x[0], got, want)
		}
	}
	for _, typ := range []byte{dv3k.Channel, dv3k.Speech} {
		if p := dv3k.New(typ, []byte(f)...); !bytes.Equal(asR(p), p) {
			t.Errorf("voice of type %d is changed", typ)
		}
	}
}

// Clients are told that an AMBE3000F is an AMBE3000R, unless they are to get
// its own name; the status always has that. Switching it does not disturb the
// chip or its client.
func TestReportsAnF(t *testing.T) {
	for _, x := range []struct{ chip, told, version string }{
		{nameF, nameR, versionR},
		{nameR, nameR, "V0.EMU"},
		{emu.Product, emu.Product, "V0.EMU"},
	} {
		t.Run(x.chip, func(t *testing.T) {
			k := &stick{}
			k.chip.Name = x.chip
			r := startSticks(t, time.Minute, k)
			c := r.client()
			ask := func(name, version string) {
				t.Helper()
				for _, q := range []struct {
					id   byte
					want string
				}{{dv3k.FieldProductID, name}, {dv3k.FieldVersion, version}} {
					want := dv3k.New(dv3k.Control, append([]byte{q.id}, q.want+"\x00"...)...)
					if got := c.ask(dv3k.New(dv3k.Control, q.id)); !bytes.Equal(got, want) {
						t.Errorf("told %q, want %q", got, want)
					}
				}
			}
			ask(x.told, x.version)
			for _, own := range []bool{true, false} {
				specs := r.specs()
				specs[0].OwnName = own
				r.s.Apply(specs, time.Minute)
				if own {
					ask(x.chip, "V0.EMU")
				} else {
					ask(x.told, x.version)
				}
			}
			if st, _ := r.s.Status(); st[0].Chip != x.chip+" V0.EMU" || r.opened() != 1 {
				t.Errorf("status %+v, opened %d times", st[0], r.opened())
			}
		})
	}
}
