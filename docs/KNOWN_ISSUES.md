# Known issues

Problems nodespot has today, with the workaround and, where there is one, the planned fix.

## Replies to DMR+ static talkgroups on an analog node

**Affects:** an analog node (a radio on a sound chip). A node with an MMDVM hat is not affected, simplex or duplex: the DMR radio sends its own talkgroup in every call, and nodespot follows it (see *Wrong slot* and the RF retune in [DV.md](DV.md)).

An analog radio sends no talkgroup, so a key-up always goes to the talkgroup the mode is tuned to (`Send` in `internal/native/mode/dv/dv.go` uses the tuned target). That causes two problems with static talkgroups, which the DMR+ master delivers without any tune:

1. A call heard on a static talkgroup that is not tuned cannot be answered. Your reply goes to the tuned talkgroup, not to the one you heard.
2. With only statics and nothing tuned, a key-up is sent nowhere, and nothing says so.

**Workaround.** Tune the talkgroup you want to talk on. On an analog node, treat static talkgroups as listen-only.

**Planned fix (not done yet).** A reply hang: a key-up within about 10 seconds after a call on another talkgroup ends goes back to that talkgroup, shown as "replying to TG 91". A cold key-up with nothing tuned sends nothing, and the mode card says so.

See also *DMR+ static talkgroups* in [DV.md](DV.md).
