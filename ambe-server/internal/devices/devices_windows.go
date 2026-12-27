package devices

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	// stick is what the USB chips of AMBE sticks call themselves.
	stick = regexp.MustCompile(`(?i)^FT23[01]X |ThumbDV|DVstick|DV3000|AMBE`)
	// stickID is what Windows calls the FT230X and the FT231X, for when what
	// they call themselves cannot be found out.
	stickID = regexp.MustCompile(`(?i)^(FTDIBUS|USB)\\VID_0403[+&]PID_6015`)

	portName = regexp.MustCompile(`^COM[1-9][0-9]{0,3}$`)
)

// Tidy is path as it is best written, if it can be that of a serial port.
func Tidy(path string) (string, bool) {
	path = strings.ToUpper(strings.TrimSpace(path))
	return path, portName.MatchString(path)
}

// resolve is the device that path stands for.
func resolve(path string) (string, error) {
	path, _ = Tidy(path)
	return path, nil
}

var (
	portsClass = windows.GUID{Data1: 0x4d36e978, Data2: 0xe325, Data3: 0x11ce, Data4: [8]byte{0xbf, 0xc1, 0x08, 0x00, 0x2b, 0xe1, 0x03, 0x18}}

	// parentKey is the instance ID of the device that a device hangs on.
	parentKey = windows.DEVPROPKEY{
		FmtID: windows.DEVPROPGUID{Data1: 0x4340a6c5, Data2: 0x93fa, Data3: 0x4706, Data4: [8]byte{0x97, 0x2c, 0x7b, 0x64, 0x80, 0x08, 0xa5, 0xa7}},
		PID:   8,
	}
	// reportedKey is what a USB device calls itself. Windows shows the name in
	// the driver's file instead.
	reportedKey = windows.DEVPROPKEY{
		FmtID: windows.DEVPROPGUID{Data1: 0x540b947e, Data2: 0x8b40, Data3: 0x45bc, Data4: [8]byte{0xa8, 0xa2, 0x6a, 0x0b, 0x89, 0x4c, 0xbd, 0xa2}},
		PID:   4,
	}
)

// ports is the serial ports.
func (f *Finder) ports() []Port {
	out := []Port{}
	seen := map[string]bool{}
	var reported map[string]string // by the ID of the USB device
	each(&portsClass, "", windows.DIGCF_PRESENT, func(set windows.DevInfo, dev *windows.DevInfoData) {
		path, ok := Tidy(comName(set, dev))
		if !ok || seen[path] { // a printer port
			return
		}
		seen[path] = true
		id, _ := set.DeviceInstanceID(dev)
		if reported == nil {
			reported = usbNames()
		}
		called := reported[strings.ToUpper(id)]
		if called == "" { // the driver of FTDI has a device of its own for the port
			called = reported[strings.ToUpper(property(set, dev, &parentKey))]
		}
		name, _ := set.DeviceRegistryProperty(dev, windows.SPDRP_FRIENDLYNAME)
		out = append(out, port(path, id, called, text(name)))
	})
	// Drivers for ports that are not real ones may put them elsewhere.
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\DEVICEMAP\SERIALCOMM`, registry.QUERY_VALUE); err == nil {
		defer k.Close()
		names, _ := k.ReadValueNames(0)
		for _, n := range names {
			v, _, _ := k.GetStringValue(n)
			if path, ok := Tidy(v); ok && !seen[path] {
				seen[path] = true
				out = append(out, port(path, "", "", ""))
			}
		}
	}
	number := func(p Port) int { n, _ := strconv.Atoi(p.Path[len("COM"):]); return n }
	slices.SortFunc(out, func(a, b Port) int { return cmp.Compare(number(a), number(b)) })
	return out
}

// port describes the port at path. id is its instance ID, reported what the
// USB device calls itself, and friendly what Windows calls the port; each may
// be empty.
func port(path, id, reported, friendly string) Port {
	name := reported
	if name == "" {
		name = strings.TrimSpace(strings.TrimSuffix(friendly, "("+path+")"))
	}
	if name == "" {
		name = path
	} else {
		name += " (" + path + ")"
	}
	is := stick.MatchString(reported)
	if reported == "" {
		is = stickID.MatchString(id)
	}
	return Port{path, name, is}
}

// comName is the name of a port, such as COM3.
func comName(set windows.DevInfo, dev *windows.DevInfoData) string {
	h, err := set.OpenDevRegKey(dev, windows.DICS_FLAG_GLOBAL, 0, windows.DIREG_DEV, windows.KEY_QUERY_VALUE)
	if err != nil {
		return ""
	}
	k := registry.Key(h)
	defer k.Close()
	name, _, _ := k.GetStringValue("PortName")
	return name
}

// usbNames is what the USB devices call themselves, by their instance IDs.
func usbNames() map[string]string {
	out := map[string]string{}
	each(nil, "USB", windows.DIGCF_PRESENT|windows.DIGCF_ALLCLASSES, func(set windows.DevInfo, dev *windows.DevInfoData) {
		if id, err := set.DeviceInstanceID(dev); err == nil {
			out[strings.ToUpper(id)] = strings.TrimSpace(property(set, dev, &reportedKey))
		}
	})
	return out
}

func each(class *windows.GUID, enumerator string, flags windows.DIGCF, f func(windows.DevInfo, *windows.DevInfoData)) {
	set, err := windows.SetupDiGetClassDevsEx(class, enumerator, 0, flags, 0, "")
	if err != nil {
		return
	}
	defer set.Close()
	for i := 0; ; i++ {
		dev, err := set.EnumDeviceInfo(i)
		if err == windows.ERROR_NO_MORE_ITEMS {
			return
		} else if err == nil {
			f(set, dev)
		} else if i > 1000 {
			return
		}
	}
}

func property(set windows.DevInfo, dev *windows.DevInfoData, key *windows.DEVPROPKEY) string {
	v, _ := windows.SetupDiGetDeviceProperty(set, dev, key)
	return text(v)
}

func text(v any) string { s, _ := v.(string); return s }
