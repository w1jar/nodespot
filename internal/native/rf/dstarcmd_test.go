package rf

import (
	"testing"

	"github.com/w1jar/nodespot/internal/dv/dstar"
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
