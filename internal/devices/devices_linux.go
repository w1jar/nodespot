package devices

import (
	"path/filepath"
	"regexp"
)

// stick is what udev calls the USB chips that AMBE sticks have.
var stick = regexp.MustCompile(`(?i)^usb-(FTDI_FT23[01]X_|.*(ThumbDV|DVstick|DV3000|AMBE))`)

var devicePath = regexp.MustCompile(`^/dev/(serial/by-(id|path)/)?[A-Za-z0-9_][A-Za-z0-9_.:@+-]*$`)

// Tidy is path as it is best written, if it can be that of a serial port.
func Tidy(path string) (string, bool) { return path, devicePath.MatchString(path) }

// resolve is the device that path stands for.
func resolve(path string) (string, error) { return filepath.EvalSymlinks(path) }

// ports is the serial ports. A USB port comes with the name that stays the
// same wherever it is plugged in.
func (f *Finder) ports() []Port {
	dir := f.Dir
	if dir == "" {
		dir = "/dev"
	}
	out := []Port{}
	named := map[string]bool{}
	byID, _ := filepath.Glob(filepath.Join(dir, "serial/by-id/*"))
	for _, path := range byID {
		real, err := resolve(path)
		if err != nil {
			continue
		}
		named[real] = true
		name := filepath.Base(path)
		out = append(out, Port{path, name + " (" + filepath.Base(real) + ")", stick.MatchString(name)})
	}
	for _, pattern := range []string{"ttyUSB*", "ttyACM*", "ttyAMA*"} {
		paths, _ := filepath.Glob(filepath.Join(dir, pattern))
		for _, path := range paths {
			if !named[path] {
				out = append(out, Port{path, filepath.Base(path), false})
			}
		}
	}
	return out
}
