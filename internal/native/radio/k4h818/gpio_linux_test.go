package k4h818

import (
	"testing"
	"unsafe"
)

// The structs must match linux/gpio.h byte for byte.
func TestGPIOStructLayout(t *testing.T) {
	var req gpioV2LineRequest
	if s := unsafe.Sizeof(req); s != 592 {
		t.Errorf("gpio_v2_line_request is %d bytes, want 592", s)
	}
	if o := unsafe.Offsetof(req.Config); o != 288 {
		t.Errorf("config at %d, want 288", o)
	}
	if o := unsafe.Offsetof(req.Fd); o != 588 {
		t.Errorf("fd at %d, want 588", o)
	}
	if s := unsafe.Sizeof(gpioChipInfo{}); s != 68 {
		t.Errorf("gpiochip_info is %d bytes, want 68", s)
	}
	if s := unsafe.Sizeof(gpioV2LineValues{}); s != 16 {
		t.Errorf("gpio_v2_line_values is %d bytes, want 16", s)
	}
	// The ioctl numbers encode the sizes.
	for name, c := range map[string]struct{ req, size uintptr }{
		"chipinfo": {gpioGetChipInfoIoctl, unsafe.Sizeof(gpioChipInfo{})},
		"getline":  {gpioV2GetLineIoctl, unsafe.Sizeof(req)},
		"setvals":  {gpioV2LineSetValuesIoctl, unsafe.Sizeof(gpioV2LineValues{})},
	} {
		if got := (c.req >> 16) & 0x3fff; got != c.size {
			t.Errorf("%s: ioctl size %d, struct %d", name, got, c.size)
		}
	}
}

func TestFindGPIOChipFallsBack(t *testing.T) {
	if _, err := FindGPIOChip(t.TempDir()); err == nil {
		t.Fatal("found a chip in an empty dir")
	}
}
