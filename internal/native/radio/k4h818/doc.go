// Package k4h818 drives the Kits 4 Hams K4H818 radio module, the SA818
// replacement on the SHARI RevK boards. It works on the USB board (SHARI RevK
// PiX, reset by DTR, firmware 1.5.19); the PiHat (GPIO 19) has not been tried.
//
// The protocol is not published. Everything here is copied from the vendor's
// reference client, K4H818-prog.py at commit 0dbf8df of
// github.com/Kits4Hams/K4H818_utilities ("P" in the comments, with its line
// numbers), and docs/K4H818.md lists what is assumed and the open questions.
//
// The module is session based, unlike the SA818: after a hardware reset it
// prints K4H818READY once and waits 500 ms for AT+K4H818CONNECT. In the
// session it echoes every command, and only another reset ends the session.
// While the session runs the module is in setup mode and does not work as a
// radio. [Connect] opens a session, [Session] sends the commands, and
// [Session.Close] always ends it with a reset.
package k4h818
