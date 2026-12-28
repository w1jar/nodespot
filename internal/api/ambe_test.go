package api_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/w1jar/nodespot/internal/ambeserver/app"
	"github.com/w1jar/nodespot/internal/ambeserver/config"
	"github.com/w1jar/nodespot/internal/ambeserver/control"
	"github.com/w1jar/nodespot/internal/ambeserver/devices"
	"github.com/w1jar/nodespot/internal/api"
	"github.com/w1jar/nodespot/internal/demo"
	"github.com/w1jar/nodespot/internal/native/node"
)

const stickPath = "/dev/ttyUSB7"

// fakeAmbe is the demo's AMBE server with two serial ports; err, if set, is
// what it answers.
type fakeAmbe struct {
	demo.Ambe
	err error
}

func (f *fakeAmbe) Status(ctx context.Context) (app.Status, error) {
	st, err := f.Ambe.Status(ctx)
	st.Devices = []devices.Port{{Path: stickPath, Stick: true}, {Path: "/dev/ttyUSB8"}}
	return st, errors.Join(err, f.err)
}

// ambeSys is a fakeSys that can turn the node off.
type ambeSys struct {
	*fakeSys
	file string
	err  error
}

func (a *ambeSys) AmbeOnly(_ context.Context, on bool) error {
	if on {
		return errors.Join(a.err, os.WriteFile(a.file, nil, 0o644))
	}
	return errors.Join(a.err, os.Remove(a.file))
}

func sticks(device ...string) config.Settings {
	s := config.Default()
	for i, d := range device {
		s.Encoders[i].Type, s.Encoders[i].Device = config.Stick, d
	}
	return s
}

func TestAmbeSettings(t *testing.T) {
	t.Parallel()
	cfg := testNodeConfig()
	cfg.Station.Radio = node.RadioConfig{Preset: "sa818", SA818Port: "/dev/ttyUSB8"}
	srv := &fakeAmbe{}
	e := newEnv(t, opts{ambeSrv: srv, nodeCfg: cfg})
	var got api.AmbeJSON
	if c := e.do("admin", "GET", "/api/ambe", nil, &got); c != 200 || !got.Running || got.AmbeOnly || len(got.Settings.Encoders) != 2 ||
		len(got.Uses) != 1 || got.Uses["/dev/ttyUSB8"] != "the SA818" {
		t.Fatalf("%d %+v", c, got)
	}
	in := sticks(stickPath)
	in.Encoders[0].Share = true
	if c := e.do("admin", "PUT", "/api/ambe", in, &got); c != 200 || !got.Settings.Encoders[0].Share || got.Settings.Encoders[1].Share || got.Settings.Encoders[0].Device != stickPath {
		t.Fatalf("%d %+v", c, got.Status)
	}
	// The radio's own port, and what the server itself refuses.
	if c, msg := e.errCode("admin", "PUT", "/api/ambe", sticks("/dev/ttyUSB8")); c != 400 {
		t.Fatalf("the radio's port: %d %s", c, msg)
	}
	in.Idle = 0
	if c, _ := e.errCode("admin", "PUT", "/api/ambe", in); c != 400 {
		t.Fatalf("no idle time: %d", c)
	}
	if st, _ := srv.Status(context.Background()); st.Settings.Idle == 0 || st.Settings.Encoders[0].Device != stickPath {
		t.Fatalf("changed: %+v", st.Settings)
	}
	for _, m := range []string{"GET", "PUT"} {
		if c := e.do("", m, "/api/ambe", in, nil); c != 401 {
			t.Errorf("%s without a login: %d", m, c)
		}
	}
	// A node that does not answer: its radio may be on the port.
	e.stopNode()
	if c, _ := e.errCode("admin", "PUT", "/api/ambe", sticks(stickPath)); c != 503 {
		t.Errorf("a stick without the node's answer: %d", c)
	}
	if c := e.do("admin", "PUT", "/api/ambe", config.Default(), nil); c != 200 {
		t.Errorf("software without the node's answer: %d", c)
	}
	srv.err = control.ErrUnavailable
	if c := e.do("admin", "GET", "/api/ambe", nil, &got); c != 200 || got.Running {
		t.Errorf("the server is down: %d %+v", c, got)
	}
}

func TestAmbeOnly(t *testing.T) {
	t.Parallel()
	sys := &ambeSys{fakeSys: newFakeSys(), file: filepath.Join(t.TempDir(), "ambe-only")}
	e := newEnv(t, opts{ambeSrv: &fakeAmbe{}, sysHost: sys, ambeOnly: sys.file})
	if e.nodeJSON().AmbeOnly {
		t.Fatal("set from the start")
	}
	var got api.AmbeJSON
	if c := e.do("admin", "PUT", "/api/ambe/only", map[string]bool{"on": true}, &got); c != 200 || !got.AmbeOnly || !e.nodeJSON().AmbeOnly {
		t.Fatalf("on: %d %+v", c, got)
	}
	e.stopNode() // no node to ask about its ports
	if c := e.do("admin", "PUT", "/api/ambe", sticks(stickPath), nil); c != 200 {
		t.Fatalf("a stick: %d", c)
	}
	if c := e.do("admin", "PUT", "/api/ambe/only", map[string]bool{"on": false}, &got); c != 200 || got.AmbeOnly {
		t.Fatalf("off: %d %+v", c, got)
	}
	sys.err = errors.New("no")
	if c, _ := e.errCode("admin", "PUT", "/api/ambe/only", map[string]bool{"on": true}); c < 500 {
		t.Fatalf("the helper fails: %d", c)
	}
	if c := e.do("", "PUT", "/api/ambe/only", map[string]bool{"on": true}, nil); c != 401 {
		t.Fatalf("without a login: %d", c)
	}
	e = newEnv(t, opts{sysHost: newFakeSys()})
	if c, m := e.errCode("admin", "GET", "/api/ambe", nil); c != 503 || !strings.Contains(m, "unavailable") {
		t.Fatalf("without a server: %d %s", c, m)
	}
}
