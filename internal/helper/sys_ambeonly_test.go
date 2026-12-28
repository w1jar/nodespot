package helper

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/w1jar/nodespot/internal/ambeserver/app"
	"github.com/w1jar/nodespot/internal/ambeserver/control"
	"github.com/w1jar/nodespot/internal/ambeserver/softchip"
)

type noSoftware struct{}

func (noSoftware) Installed() bool                 { return false }
func (noSoftware) Open() (softchip.Vocoder, error) { return nil, errors.New("not installed") }

func TestAmbeOnly(t *testing.T) {
	dir := t.TempDir()
	o, f := sysOpsWith(map[string]resp{"systemctl": {}})
	o.AmbeOnlyFile, o.AmbeSocket = filepath.Join(dir, "etc", "ambe-only"), filepath.Join(dir, "s")
	a := app.Start(app.Options{File: filepath.Join(dir, "settings.json"), Software: noSoftware{}})
	defer a.Close()
	web := control.Server(a)
	defer web.Close()
	go func() { // it starts a little later
		time.Sleep(50 * time.Millisecond)
		if l, err := net.Listen("unix", o.AmbeSocket); err == nil {
			_ = web.Serve(l)
		}
	}()
	there := func() bool { _, err := os.Stat(o.AmbeOnlyFile); return err == nil }
	ctx := context.Background()
	for range 2 {
		if err := o.AmbeOnly(ctx, true); err != nil || !there() || !a.Settings().Encoders[0].Share {
			t.Fatalf("on: %v, file %v, %+v", err, there(), a.Settings())
		}
	}
	for range 2 {
		if err := o.AmbeOnly(ctx, false); err != nil || there() {
			t.Fatalf("off: %v, file %v", err, there())
		}
	}
	if want := []string{"systemctl stop nodespot-node.service", "systemctl stop nodespot-node.service",
		"systemctl start nodespot-node.service", "systemctl start nodespot-node.service"}; !slices.Equal(f.calls, want) {
		t.Fatalf("%q", f.calls)
	}

	old := ambeWait
	ambeWait = time.Millisecond
	defer func() { ambeWait = old }()
	o.AmbeSocket = filepath.Join(dir, "none")
	if err := o.AmbeOnly(ctx, true); !errors.Is(err, control.ErrUnavailable) || !there() {
		t.Fatalf("without the server: %v, file %v", err, there())
	}
}
