# Known issues

Problems nodespot has today, with the workaround and, where there is one, the planned fix.

## M17 reflectors with the same keypad digits cannot be dialed from a radio

**Affects:** an M17 reflector dialed from a DMR radio on an MMDVM hat, or by DTMF on an analog radio.

An M17 reflector is dialed by the phone-keypad digits of its three-letter name followed by a two-digit module (A is 01 to Z is 26). M17-XXX module C is 99903. Two reflectors whose names give the same digits (M17-ABC and M17-BAC are both 222) cannot be told apart from the radio. The node refuses the dial, links neither, and logs both names.

**Workaround.** Link that reflector from the web app (the Modes page), or from a favorite. The other M17 reflectors are not affected.

**Planned fix (not done yet).** None; the keypad code carries no more information than the digits.

See also "DMR radio to ASL, EchoLink, P25 or M17" in [MMDVM.md](MMDVM.md).
