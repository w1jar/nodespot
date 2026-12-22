# Known issues

Problems **nodespot** has today, with the workaround and, where there is one, the planned fix.

## M17 reflectors with the same keypad digits cannot be dialed from a radio

**Affects:** an M17 reflector dialed from a DMR radio on an MMDVM hat, or by DTMF on an analog radio.

An M17 reflector is dialed by the phone-keypad digits of its three-letter name followed by a two-digit module (A is 01 to Z is 26). M17-XXX module C is 99903. Two reflectors whose names give the same digits (M17-ABC and M17-BAC are both 222) cannot be told apart from the radio. The node refuses the dial, links neither, and logs both names.

**Workaround.** Link that reflector from the web app (the tuner, the tile's Connect button), or from a favorite. The other M17 reflectors are not affected.

**Planned fix (not done yet).** None; the keypad code carries no more information than the digits.

See also "DMR radio to ASL, EchoLink, P25 or M17" in [MMDVM.md](MMDVM.md).

## Push-to-talk from the browser: limits

**Affects:** Push-to-talk from the browser (Settings, Station; docs/API.md "Push-to-talk from the browser").

- **Hat announcements are not held back.** On an MMDVM hat the node's own announcements (the spoken mode name, the switch notice) are not held back while a browser transmits, so one can play on the radio during your transmission. **Workaround:** wait for an announcement to end before you key. **Planned fix:** none yet.
- **The now-calling banner shows no local TX.** A browser transmission appears as a talker of the mode (Last heard, "Web") but the banner does not show it as the node's own local transmission. Nothing to work around; the transmission itself is not affected.
- **After denying the microphone, reload the page.** The browser does not ask again until the page is loaded again (or the site's permission is reset in the browser's settings). The button's note says the microphone is blocked.
- **Parrot plays your voice back on the radio.** In **nodespot**'s own Parrot mode a browser transmission is recorded and played back after the playback delay, on the radio and in Listen, like a radio call. This is by design. On a DMR, YSF or NXDN hat it needs the vocoder (without it the key is refused); a D-Star hat's Parrot takes the radio only. The key is also refused while the Parrot records a radio call or plays back. Use another mode if you do not want the playback.
