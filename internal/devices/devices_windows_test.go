package devices

import "testing"

func TestPort(t *testing.T) {
	const ftdi = `FTDIBUS\VID_0403+PID_6015+DN0123ABA\0000`
	for _, c := range []struct {
		id, reported, friendly string
		name                   string
		stick                  bool
	}{
		{ftdi, "FT230X Basic UART", "USB Serial Port (COM5)", "FT230X Basic UART (COM5)", true},
		{ftdi, "", "USB Serial Port (COM5)", "USB Serial Port (COM5)", true},
		{ftdi, "Weather station", "USB Serial Port (COM5)", "Weather station (COM5)", false},
		{`FTDIBUS\VID_0403+PID_6001+DN0123ABA\0000`, "DVstick-33", "USB Serial Port (COM5)", "DVstick-33 (COM5)", true},
		{`FTDIBUS\VID_0403+PID_6001+DN0123ABA\0000`, "", "USB Serial Port (COM5)", "USB Serial Port (COM5)", false},
		{`ACPI\PNP0501\1`, "", "Communications Port (COM5)", "Communications Port (COM5)", false},
		{"", "", "", "COM5", false},
	} {
		if got := port("COM5", c.id, c.reported, c.friendly); got != (Port{"COM5", c.name, c.stick}) {
			t.Errorf("%+v: %+v", c, got)
		}
	}
}

func TestTidy(t *testing.T) {
	for path, want := range map[string]string{" com7 ": "COM7", "COM12": "COM12", "COM0": "", "COM": "", `\\.\COM3`: "", "COM3:": "", "LPT1": ""} {
		if got, ok := Tidy(path); ok != (want != "") || ok && got != want {
			t.Errorf("%q: %q %v", path, got, ok)
		}
	}
}

func TestClaim(t *testing.T) {
	var f Finder
	f.List() // must work, whatever is there
	if real, err := f.claim("com7", nil); err != nil || real != "COM7" {
		t.Fatalf("%q %v", real, err)
	}
	if _, err := f.claim("COM7", nil); err != errInUse {
		t.Errorf("%v", err)
	}
	f.release("COM7")
	if _, err := f.claim("COM7", nil); err != nil {
		t.Error(err)
	}
}
