package server

import (
	"bytes"
	"testing"

	"github.com/w1jar/nodespot/internal/ambeserver/dv3k"
)

// A client's fresh start turns the noise suppressor on after FieldInit, which
// puts it back to the board's pin.
func TestRestoreNoiseSuppressor(t *testing.T) {
	fields, ok := dv3k.Parse(dv3k.New(dv3k.Control, restore...))
	if !ok || len(fields) < 2 {
		t.Fatalf("% x", restore)
	}
	init, mode := fields[len(fields)-2], fields[len(fields)-1]
	if init.ID != dv3k.FieldInit || mode.ID != dv3k.FieldECMode || !bytes.Equal(mode.Data, []byte{0x10, 0x40}) {
		t.Errorf("ends with %+v %+v", init, mode)
	}
}
