package sa818

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestNormalizeAndCheckPortChoice(t *testing.T) {
	for in, want := range map[string]string{" USB ": "usb", "Uart": "uart", "AUTO": "auto", "": "", " /dev/ttyUSB1 ": "/dev/ttyUSB1", "/dev/ttyAMA0": "/dev/ttyAMA0"} {
		if got := NormalizePortChoice(in); got != want {
			t.Errorf("NormalizePortChoice(%q) = %q, want %q", in, got, want)
		}
	}
	for _, ok := range []string{"", "auto", "usb", "uart", "/dev/ttyUSB0", "/dev/serial0", "/dev/serial/by-id/usb-1a86_x-if00-port0"} {
		if err := CheckPortChoice(ok); err != nil {
			t.Errorf("%q rejected: %v", ok, err)
		}
	}
	for _, bad := range []string{"ttyUSB0", "/tmp/x", "/dev/../etc/passwd", "/dev/", "USB", "/dev//ttyS0"} {
		if err := CheckPortChoice(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

var errNoBridge = errors.New("no bridge")

func TestSelectPort(t *testing.T) {
	have := map[string]bool{}
	usbErr := errNoBridge
	env := PortEnv{
		DevRoot: "/fake",
		FindUSB: func() (string, error) {
			if usbErr != nil {
				return "", usbErr
			}
			return "/fake/ttyUSB0", nil
		},
		Exists: func(p string) bool { return have[p] },
	}
	// No bridge, no UART.
	if _, err := SelectPort("", env); !errors.Is(err, errNoBridge) {
		t.Errorf("empty with no bridge: %v", err)
	}
	if _, err := SelectPort(PortUART, env); !errors.Is(err, ErrNoUART) {
		t.Errorf("uart with none: %v", err)
	}
	if _, err := SelectPort(PortAuto, env); err == nil {
		t.Error("auto with nothing found")
	}
	// The UART order is serial0, ttyAMA0, ttyS0.
	have["/fake/ttyS0"] = true
	if got, err := SelectPort(PortUART, env); err != nil || got.Path != "/fake/ttyS0" || got.Kind != KindUART {
		t.Errorf("uart ttyS0: %+v, %v", got, err)
	}
	have["/fake/ttyAMA0"] = true
	if got, _ := SelectPort(PortUART, env); got.Path != "/fake/ttyAMA0" {
		t.Errorf("uart prefers ttyAMA0 over ttyS0: %+v", got)
	}
	have["/fake/serial0"] = true
	if got, _ := SelectPort(PortUART, env); got.Path != "/fake/serial0" {
		t.Errorf("uart prefers serial0: %+v", got)
	}
	if got, err := SelectPort(PortAuto, env); err != nil || got.Kind != KindUART {
		t.Errorf("auto without a bridge: %+v, %v", got, err)
	}
	// With a bridge, usb and auto use it, uart still the UART.
	usbErr = nil
	for _, c := range []string{"", PortUSB, PortAuto} {
		if got, err := SelectPort(c, env); err != nil || got.Path != "/fake/ttyUSB0" || got.Kind != KindUSB {
			t.Errorf("%q with a bridge: %+v, %v", c, got, err)
		}
	}
	if got, _ := SelectPort(PortUART, env); got.Kind != KindUART {
		t.Errorf("uart with a bridge: %+v", got)
	}
	// A path is used as given; a UART path is a UART.
	if got, err := SelectPort("/dev/ttyUSB3", env); err != nil || got.Path != "/dev/ttyUSB3" || got.Kind != KindPath {
		t.Errorf("path: %+v, %v", got, err)
	}
	if got, _ := SelectPort("/dev/ttyAMA0", env); got.Kind != KindUART {
		t.Errorf("UART path: %+v", got)
	}
	if _, err := SelectPort("COM3", env); err == nil {
		t.Error("bad path accepted")
	}
}

func TestIsUARTName(t *testing.T) {
	for n, want := range map[string]bool{"serial0": true, "serial1": true, "ttyAMA0": true, "ttyAMA10": true, "ttyS0": true,
		"ttyUSB0": false, "ttyS": false, "serial": false, "ttySX": false, "ttyACM0": false} {
		if IsUARTName(n) != want {
			t.Errorf("IsUARTName(%q) = %v", n, !want)
		}
	}
}

func TestConsoleOnUART(t *testing.T) {
	const base = "coherent_pool=1M 8250.nr_uarts=1 snd_bcm2835.enable_headphones=0 console=tty1 root=PARTUUID=0000-02 rootfstype=ext4 fsck.repair=yes rootwait"
	tests := []struct {
		cmdline, target, want string
	}{
		{base, "", ""},
		{base, "ttyAMA0", ""},
		{"console=serial0,115200 " + base, "", "console=serial0,115200"},
		{"console=serial0,115200 " + base, "ttyS0", "console=serial0,115200"},
		{base + " console=ttyAMA0,115200", "", "console=ttyAMA0,115200"},
		{base + " console=ttyS0", "", "console=ttyS0"},
		// serial0 is the PL011: a console on the mini UART is not on it.
		{base + " console=ttyS0,115200", "ttyAMA0", ""},
		{base + " console=ttyAMA0", "/dev/ttyAMA0", "console=ttyAMA0"},
		{"consoleblank=0 xconsole=serial0", "", ""},
		{"console=ttyUSB0,115200", "", ""},
		// The Pi 5's debug UART.
		{base + " console=ttyAMA10,115200", "", "console=ttyAMA10,115200"},
	}
	for _, tc := range tests {
		got, on := ConsoleOnUART(tc.cmdline, tc.target)
		if got != tc.want || on != (tc.want != "") {
			t.Errorf("ConsoleOnUART(%q, %q) = %q, %v; want %q", tc.cmdline, tc.target, got, on, tc.want)
		}
	}
}

func TestProbe(t *testing.T) {
	clk := &fakeClock{now: time.Unix(0, 0)}
	f := &fakeSerial{reply: okModule}
	if err := probe(f, 300*time.Millisecond, clk); err != nil {
		t.Fatalf("answering module: %v", err)
	}
	if len(f.sent) != 1 || f.sent[0] != "AT+DMOCONNECT" {
		t.Errorf("probe sent %q, want only AT+DMOCONNECT", f.sent)
	}
	// Silence: one command, then give up after the timeout, without retries.
	f = &fakeSerial{reply: func(string) string { return "" }}
	start := clk.now
	if err := probe(f, 300*time.Millisecond, clk); !errors.Is(err, ErrNoReply) {
		t.Errorf("silent port: %v", err)
	}
	if len(f.sent) != 1 || clk.now.Sub(start) > time.Second {
		t.Errorf("silent port: sent %q, waited %v", f.sent, clk.now.Sub(start))
	}
	// Something else on the port (a GPS, say) is not an SA818.
	f = &fakeSerial{reply: func(string) string { return "$GPGGA,,,,,,0,00,,,M,,M,,*66\r\n" }}
	if err := probe(f, 300*time.Millisecond, clk); err == nil || !strings.Contains(err.Error(), "no SA818") {
		t.Errorf("other device: %v", err)
	}
	f = &fakeSerial{reply: func(string) string { return "+DMOCONNECT:1\r\n" }}
	if err := probe(f, 300*time.Millisecond, clk); err == nil {
		t.Error("refusal counted as an answer")
	}
}

func TestFindUARTPi5(t *testing.T) {
	have := map[string]bool{"/fake/serial0": true, "/fake/ttyAMA10": true, "/fake/ttyS0": true}
	env := PortEnv{DevRoot: "/fake", Pi5: true, Exists: func(p string) bool { return have[p] }}
	// serial0 is the debug UART on a Pi 5: it is never the answer.
	if _, err := env.FindUART(); err == nil {
		t.Error("the Pi 5's debug UART or the mini UART was used")
	}
	if got, err := (PortEnv{DevRoot: "/fake", Exists: func(p string) bool { return have[p] }}).FindUART(); err != nil || got != "/fake/serial0" {
		t.Errorf("other Pi: %q, %v", got, err)
	}
	have["/fake/ttyAMA0"] = true
	if got, err := env.FindUART(); err != nil || got != "/fake/ttyAMA0" {
		t.Errorf("Pi 5 with uart0 on: %q, %v", got, err)
	}
	if got, _ := SelectPort(PortUART, env); got.Path != "/fake/ttyAMA0" || got.Kind != KindUART {
		t.Errorf("uart on a Pi 5: %+v", got)
	}
}

func TestIsPi5Model(t *testing.T) {
	for m, want := range map[string]bool{"Raspberry Pi 5 Model B Rev 1.0": true, "Raspberry Pi 500 Rev 1.0": true, "Raspberry Pi Compute Module 5 Rev 1.0": true,
		"Raspberry Pi 4 Model B Rev 1.5": false, "Raspberry Pi Zero 2 W Rev 1.0": false, "": false} {
		if IsPi5Model(m) != want {
			t.Errorf("IsPi5Model(%q) = %v", m, !want)
		}
	}
}
