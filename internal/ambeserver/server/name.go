package server

import (
	"bytes"
	"strings"

	"github.com/w1jar/nodespot/internal/ambeserver/dv3k"
)

// Some programs, such as Analog_Bridge 1.6.4, only work with a chip that calls
// itself an AMBE3000R. The AMBE3000F, the same chip with flash memory, does
// all that the R does, so clients are told it is one (Spec.OwnName).
const (
	nameF    = "AMBE3000F"
	nameR    = "AMBE3000R"
	versionR = "V120.E100.XXXX.C106.G514.R009.B0010411.C0020208"
)

// asR is the answer p of an AMBE3000F to a client with the name and version of
// an AMBE3000R, if it has them. Any other packet stays as it is.
func asR(p []byte) []byte {
	if _, _, ok := dv3k.ControlField(p); !ok {
		return p
	}
	body, parity := p[4:], false
	if n := len(body) - 2; n > 0 && body[n] == dv3k.FieldParity && bytes.Equal(dv3k.NewParity(p[3], body[:n]...), p) {
		body, parity = body[:n], true
	}
	var out []byte
	if len(body) > 2 && body[0] == dv3k.FieldChannel0 && body[1] == dv3k.Accepted {
		out, body = append(out, body[:2]...), body[2:]
	}
	changed := false
	for len(body) > 0 {
		var name string
		switch body[0] {
		case dv3k.FieldProductID:
			name = nameR
		case dv3k.FieldVersion:
			name = versionR
		}
		if name == "" {
			out = append(out, body...) // not about the chip's name
			break
		}
		out = append(append(append(out, body[0]), name...), 0)
		end := bytes.IndexByte(body, 0)
		if end < 0 {
			end = len(body) - 1
		}
		body, changed = body[end+1:], true
	}
	if !changed {
		return p
	}
	if parity {
		return dv3k.NewParity(p[3], out...)
	}
	return dv3k.New(p[3], out...)
}

// renamed reports whether clients are told another name than the chip's.
// Called with the server's lock.
func (u *unit) renamed() bool {
	return !u.spec.OwnName && !u.spec.Software && strings.HasPrefix(u.chip, nameF)
}
