package rf

import (
	"testing"

	"github.com/w1jar/nodespot/internal/dv/dstar"
	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/radio"
)

func TestDStarCommandReachesHook(t *testing.T) {
	h := start(t, 1, Config{})
	c, _ := dstar.ParseCommand("REF001CL")
	h.sink.(radio.DStarSink).DStarCommand("N0CALL", c) // no hook: ignored
	h.sync()
	got := make(chan string, 1)
	h.e.SetDStarCommand(func(from string, c dstar.Command) { got <- from + " " + c.String() })
	h.sink.(radio.DStarSink).DStarCommand("N0CALL", c)
	h.sync()
	if s := recv(t, got, "command"); s != "N0CALL link to REF001 C" {
		t.Error(s)
	}
}

type textRadio struct {
	*fakeRadio
	got chan string
}

func (r *textRadio) SetTXText(call uint64, text string) bool {
	r.got <- text
	return call != 0
}

// A D-Star network's call put on the air is reported with its caller; the
// Parrot's and other modes' are not.
func TestCallText(t *testing.T) {
	for name, want := range map[string]bool{mode.DStar: true, mode.EchoTest: false} {
		h := start(t, 1, Config{})
		h.m[0].name = name
		r := &textRadio{fakeRadio: h.r, got: make(chan string, 1)}
		h.e.do(h.ctx, func() { h.e.r = r })
		srcs := make(chan string, 1)
		h.e.SetCallText(func(src string, set func(string) bool) {
			srcs <- src
			go set("Sam, Ohio")
		})
		h.netOnAir(1, 7, 1234567)
		if !want {
			none(t, srcs, "report")
			continue
		}
		recv(t, srcs, "report")
		if s := recv(t, r.got, "SetTXText"); s != "Sam, Ohio" {
			t.Errorf("text %q", s)
		}
	}
}
