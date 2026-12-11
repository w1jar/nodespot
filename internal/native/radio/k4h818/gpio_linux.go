package k4h818

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// The Linux GPIO character device (uapi linux/gpio.h, v2). x/sys/unix has
// no definitions for it.
const (
	gpioGetChipInfoIoctl     = 0x8044B401 // _IOR(0xB4, 0x01, struct gpiochip_info)
	gpioV2GetLineIoctl       = 0xC250B407 // _IOWR(0xB4, 0x07, struct gpio_v2_line_request)
	gpioV2LineSetValuesIoctl = 0xC010B40F // _IOWR(0xB4, 0x0F, struct gpio_v2_line_values)
	gpioV2LineFlagOutput     = 1 << 3
	gpioV2AttrOutputValues   = 2
	gpioMaxNameSize          = 32
	gpioV2LinesMax           = 64
	gpioV2LineNumAttrsMax    = 10
)

type gpioChipInfo struct {
	Name  [gpioMaxNameSize]byte
	Label [gpioMaxNameSize]byte
	Lines uint32
}

type gpioV2LineAttribute struct {
	ID      uint32
	Padding uint32
	Value   uint64 // flags, values or debounce_period_us
}

type gpioV2LineConfigAttribute struct {
	Attr gpioV2LineAttribute
	Mask uint64
}

type gpioV2LineConfig struct {
	Flags    uint64
	NumAttrs uint32
	Padding  [5]uint32
	Attrs    [gpioV2LineNumAttrsMax]gpioV2LineConfigAttribute
}

type gpioV2LineRequest struct {
	Offsets         [gpioV2LinesMax]uint32
	Consumer        [gpioMaxNameSize]byte
	Config          gpioV2LineConfig
	NumLines        uint32
	EventBufferSize uint32
	Padding         [5]uint32
	Fd              int32
}

type gpioV2LineValues struct {
	Bits uint64
	Mask uint64
}

// piGPIOLabels are the labels of the Raspberry Pi's header GPIO controller:
// Pi 3, Pi 4 and Pi 5 (whose RP1 header pins are gpiochip0 on current
// kernels, gpiochip4 on older ones; P L134 and L174-L178 note the same).
var piGPIOLabels = []string{"pinctrl-bcm2835", "pinctrl-bcm2711", "pinctrl-rp1"}

// FindGPIOChip returns the GPIO chip device of the Pi's header pins under
// devRoot (default /dev): the first gpiochip with a known label, else
// gpiochip0, which P uses (P L134).
func FindGPIOChip(devRoot string) (string, error) {
	if devRoot == "" {
		devRoot = "/dev"
	}
	chips, _ := filepath.Glob(filepath.Join(devRoot, "gpiochip*"))
	sort.Strings(chips)
	for _, c := range chips {
		label, err := gpioChipLabel(c)
		if err != nil {
			continue
		}
		for _, l := range piGPIOLabels {
			if label == l {
				return c, nil
			}
		}
	}
	def := filepath.Join(devRoot, "gpiochip0")
	if _, err := os.Stat(def); err != nil {
		return "", fmt.Errorf("no GPIO controller found (%s): %w", def, err)
	}
	return def, nil
}

func gpioChipLabel(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	var info gpioChipInfo
	if err := ioctlPtr(int(f.Fd()), gpioGetChipInfoIoctl, unsafe.Pointer(&info)); err != nil {
		return "", err
	}
	return string(bytes.TrimRight(info.Label[:], "\x00")), nil
}

// GPIOReset is the PiHat reset on one line of chip: the line is requested as
// an output, high, then after ResetSettle driven low for ResetPulse and high
// again, then released (P L196-L208, the libgpiod v2 path). The line is held
// only during the pulse and is high when it is released: the reset is AC
// coupled, so only the falling edge counts and a steady level does not hold
// the module in reset (the vendor, section 8, question 21). It is never left
// driving low.
func GPIOReset(chip string, line int, sleep func(time.Duration)) Resetter {
	if sleep == nil {
		sleep = time.Sleep
	}
	return ResetFunc(func() error {
		if err := pulseGPIO(chip, line, sleep); err != nil {
			if errors.Is(err, os.ErrPermission) || errors.Is(err, unix.EACCES) || errors.Is(err, unix.EPERM) {
				return fmt.Errorf("no permission to use %s (the node's user needs group gpio): %w", chip, err)
			}
			if errors.Is(err, unix.EBUSY) {
				return fmt.Errorf("GPIO %d on %s is in use by another program: %w", line, chip, err)
			}
			return fmt.Errorf("GPIO %d on %s: %w", line, chip, err)
		}
		return nil
	})
}

func pulseGPIO(chip string, line int, sleep func(time.Duration)) error {
	f, err := os.OpenFile(chip, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	var req gpioV2LineRequest
	req.Offsets[0] = uint32(line)
	copy(req.Consumer[:], "nodespot-k4h818")
	req.NumLines = 1
	req.Config.Flags = gpioV2LineFlagOutput
	req.Config.NumAttrs = 1
	req.Config.Attrs[0] = gpioV2LineConfigAttribute{Attr: gpioV2LineAttribute{ID: gpioV2AttrOutputValues, Value: 1}, Mask: 1}
	if err := ioctlPtr(int(f.Fd()), gpioV2GetLineIoctl, unsafe.Pointer(&req)); err != nil {
		return err
	}
	lfd := int(req.Fd)
	defer unix.Close(lfd)
	set := func(high bool) error {
		v := gpioV2LineValues{Mask: 1}
		if high {
			v.Bits = 1
		}
		return ioctlPtr(lfd, gpioV2LineSetValuesIoctl, unsafe.Pointer(&v))
	}
	sleep(ResetSettle)
	if err := set(false); err != nil {
		return err
	}
	sleep(ResetPulse)
	return set(true)
}

func ioctlPtr(fd int, req uintptr, arg unsafe.Pointer) error {
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), req, uintptr(arg))
	if errno != 0 {
		return errno
	}
	return nil
}
