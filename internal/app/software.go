package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/w1jar/ambe-server/internal/md380"
	"github.com/w1jar/ambe-server/internal/softchip"
)

// Software is where software vocoders come from.
type Software interface {
	Installed() bool
	// Unavailable says why Install cannot be used; it is empty if it can.
	Unavailable() string
	// Install starts the installation. Progress is how it goes.
	Install() error
	Progress() Progress
	// Open starts a vocoder.
	Open() (softchip.Vocoder, error)
}

// Progress is how an installation goes.
type Progress struct {
	State  string `json:"state"` // "", "running", "done" or "failed"
	Output string `json:"output"`
}

// Package is md380-emu from its Debian package, run in qemu.
//
// The installation takes root, and this program has no rights. It leaves a
// file; ambe-server-install.path sees it and starts a service that runs a
// fixed script. The script takes nothing from the file: that it is there is
// all it says.
type Package struct {
	Dir     string // of md380-emu
	Script  string // what the service runs
	Request string // the file to leave
	State   string // the directory where the script says how it goes
}

// NewPackage is the one that goes with this program's Debian package.
func NewPackage(dir string) Package {
	return Package{
		Dir:     dir,
		Script:  "/usr/lib/ambe-server/install-vocoder",
		Request: "/run/ambe-server/install-vocoder",
		State:   "/run/ambe-server-install",
	}
}

// Installed implements Software.
func (p Package) Installed() bool { return md380.Installed(p.Dir) }

// Open implements Software.
func (p Package) Open() (softchip.Vocoder, error) {
	v, err := md380.Dial(p.Dir)
	if err != nil {
		return nil, err
	}
	return v, nil
}

// Unavailable implements Software.
func (p Package) Unavailable() string {
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		return "It needs a 64-bit system (amd64 or arm64)."
	}
	for _, path := range []string{p.Script, filepath.Dir(p.Request)} {
		if _, err := os.Stat(path); err != nil {
			return "It can be installed from here only where ambe-server runs as the service of its Debian package."
		}
	}
	return ""
}

// Install implements Software.
func (p Package) Install() error { return os.WriteFile(p.Request, nil, 0o644) }

// Progress implements Software.
func (p Package) Progress() Progress {
	if _, err := os.Stat(p.Request); err == nil {
		return Progress{State: "running"}
	}
	state, err := os.ReadFile(filepath.Join(p.State, "state"))
	if err != nil {
		return Progress{}
	}
	out, _ := os.ReadFile(filepath.Join(p.State, "log"))
	if len(out) > 8000 {
		out = out[len(out)-8000:]
	}
	return Progress{strings.TrimSpace(string(state)), strings.ToValidUTF8(string(out), "")}
}
