package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/w1jar/nodespot/internal/ambeserver/config"
	"github.com/w1jar/nodespot/internal/ambeserver/devices"
	"github.com/w1jar/nodespot/internal/ambeserver/emu"
	"github.com/w1jar/nodespot/internal/ambeserver/softchip"
)

type noSoftware struct{}

func (noSoftware) Installed() bool                 { return false }
func (noSoftware) Open() (softchip.Vocoder, error) { return nil, os.ErrNotExist }

// plug puts a chip on a pseudo-terminal, as the only stick in a folder that
// stands for /dev.
func plug(t *testing.T, chip *emu.Chip) (dir string) {
	m, err := os.OpenFile("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK, 0)
	if err != nil {
		t.Skipf("no pseudo-terminals here: %v", err)
	}
	raw, err := m.SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	var n int
	var ioErr error
	if err := raw.Control(func(fd uintptr) {
		if ioErr = unix.IoctlSetPointerInt(int(fd), unix.TIOCSPTLCK, 0); ioErr == nil {
			n, ioErr = unix.IoctlGetInt(int(fd), unix.TIOCGPTN)
		}
	}); err != nil || ioErr != nil {
		t.Fatal(err, ioErr)
	}
	end := make(chan struct{})
	t.Cleanup(func() { close(end); m.Close() })
	go func() { // until the test ends: the server may open it more than once
		for {
			_ = chip.Serve(m)
			select {
			case <-end:
				return
			case <-time.After(10 * time.Millisecond):
			}
		}
	}()
	dir = t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "serial/by-id"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(fmt.Sprintf("/dev/pts/%d", n), filepath.Join(dir, "serial/by-id/usb-DVSI_DVstick-33_DEMO-if00-port0")); err != nil {
		t.Fatal(err)
	}
	return dir
}

// A stick gets a port for each channel of its chip, in the settings file too,
// where the node finds them.
func TestPortsOfTheChannels(t *testing.T) {
	for _, c := range []struct {
		three      bool
		more, want []int // in the file before, and after
	}{
		{true, nil, []int{42462, 42463}}, // 42461 is the other vocoder's
		{false, []int{42472, 42473}, nil},
	} {
		s := config.Settings{Idle: 5, Encoders: []config.Encoder{
			{Name: "S", Type: config.Stick, Device: devices.Auto, Port: 42460, More: c.more},
			{Name: "V", Type: config.Software, Port: 42461},
		}}
		file := filepath.Join(t.TempDir(), "settings.json")
		if err := s.Save(file); err != nil {
			t.Fatal(err)
		}
		a := &App{opt: Options{File: file, Software: noSoftware{}, MayFind: func() bool { return true }}}
		a.finder.Dir = plug(t, &emu.Chip{Three: c.three})
		a.start()
		// saved is whether the file and the status have the ports.
		saved := func() bool {
			got, err := config.Load(file)
			return err == nil && slices.Equal(got.Encoders[0].More, c.want) && slices.Equal(a.Status().Settings.Encoders[0].More, c.want)
		}
		for end := time.Now().Add(10 * time.Second); !saved(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("three %v: %+v", c.three, a.Status())
			}
		}
		st := a.Status().Encoders
		if n := len(c.want) + 1; len(st) != n+1 || !st[0].Ready || st[0].Channels != n || st[n-1].Port != append([]int{42460}, c.want...)[n-1] {
			t.Errorf("three %v: %+v", c.three, st)
		}
		// Settings from a page that does not know of them do not take them away.
		if err := a.Change(s); err != nil || !saved() {
			t.Errorf("three %v: after a change: %v %+v", c.three, err, a.Settings())
		}
		a.Close()
	}
}
