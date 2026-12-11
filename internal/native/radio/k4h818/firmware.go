package k4h818

import (
	"fmt"
	"regexp"
	"strconv"
)

// Firmware versions (docs/K4H818.md section 8, question 20).
const (
	// MinFirmware is the oldest firmware nodespot works with: 1.5.10
	// introduced the READY and COMMOK handshake and 1.5.11 fixed AT+93
	// reporting zeros in a configuration session.
	MinFirmware = "1.5.11"
	// CurrentFirmware is the vendor's current release.
	CurrentFirmware = "1.5.13"
)

// FirmwareVersion is a firmware version number, major.minor.patch.
type FirmwareVersion [3]int

func (v FirmwareVersion) String() string { return fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2]) }

// Less reports whether v is older than o.
func (v FirmwareVersion) Less(o FirmwareVersion) bool {
	for i := range v {
		if v[i] != o[i] {
			return v[i] < o[i]
		}
	}
	return false
}

var versionRE = regexp.MustCompile(`(\d+)\.(\d+)\.(\d+)`)

// ParseFirmware finds the first x.y.z in the AT+98 reply. The vendor only
// said the reply is "the version line"; its exact format is an assumption,
// so anything around the number is ignored.
func ParseFirmware(reply string) (FirmwareVersion, bool) {
	m := versionRE.FindStringSubmatch(reply)
	if m == nil {
		return FirmwareVersion{}, false
	}
	var v FirmwareVersion
	for i := range v {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return FirmwareVersion{}, false
		}
		v[i] = n
	}
	return v, true
}

// CheckFirmware judges the AT+98 reply. A version below MinFirmware is an
// error that tells the operator to update the firmware. A reply with no
// version in it is only a warning: the session goes on.
func CheckFirmware(reply string) (warning string, err error) {
	v, ok := ParseFirmware(reply)
	if !ok {
		return fmt.Sprintf("could not read the firmware version from %q; continuing, but the firmware should be %s or later", reply, MinFirmware), nil
	}
	min, _ := ParseFirmware(MinFirmware)
	if v.Less(min) {
		return "", fmt.Errorf("%w: it is %s and nodespot needs %s or later; update the firmware (ask Kits4Hams)", ErrFirmwareTooOld, v, MinFirmware)
	}
	return "", nil
}
