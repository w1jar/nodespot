// Package radio is the radio hardware layer of the native node: the
// USB sound chip (audio both ways, PTT, COS) and the SA818 module's serial
// programming, behind one [Radio] interface.
//
// Audio is the node contract: signed 16-bit mono PCM at 8000 Hz in 20 ms
// frames. The sound chip runs at 48000 Hz; the alsa subpackage converts.
//
// The interface is one USB driver with presets: the SA818 radio boards (the
// SHARI USB, whose SA818 is on a CH340 USB serial bridge; the SHARI PiHat and
// Pi Zero board, whose SA818 is on the Pi's UART; and a generic SA818 board
// with the port and polarity chosen), the K4H818 radio boards (the SHARI
// RevK PiXX and PiHat, the same sound chip with a Kits 4 Hams K4H818 module
// in place of the SA818; untested on hardware), a generic CM108/CM119 interface wired
// to an external radio (URI-style) and none (radioless). The old preset name
// "shari" is the SHARI USB. A preset fills in the PTT pin, the COS and
// CTCSS inputs and their polarity, and whether the SA818 or K4H818 is programmed;
// [Overrides] change single settings. See [Resolve].
//
// Subpackages: usbsys (sysfs walking), alsa (PCM, mixer, resampler), cm108
// (HID PTT and COS), sa818 (AT programming) and k4h818 (the K4H818's
// session protocol, see [RunK4H818]). [Fake] stands in for tests and
// for a node with no radio.
package radio
