// Package sa818 programs the SA818 radio module (the SHARI and other SA818
// radio boards) with the module's AT commands at 9600 8N1, over the board's
// USB serial bridge (a CH340, USB id 1a86:7523) or the Raspberry Pi's UART
// (/dev/serial0); see [SelectPort]. The module cannot report its settings back, so every
// successful programming run is saved to a JSON file the caller names.
package sa818
