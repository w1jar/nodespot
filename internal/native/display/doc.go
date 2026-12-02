// Package display drives the small I2C OLED many hotspot boards carry: a
// 128x64 SSD1306 (0.96") or SH1106 (1.3"). It is written from the two
// controllers' datasheets (the command set) and uses its own 5x7 font and its
// own screens.
//
// The pieces: Frame is a 128x64 one-bit framebuffer; Panel sends a Frame to
// the controller page by page through a Bus (the real /dev/i2c-N, or a fake in
// tests); the screens (Idle, CallScreen, TestPattern) draw a Snapshot of the
// node; Runner ties them together, follows the node's settings live, and
// keeps trying when the display is missing. A missing display or a NACK is a
// Status, never a crash: nothing here can block or stop the node.
package display
