package mode

// KeySlot is the Timeslot setting. A DMR network (TGIF, DMR+) uses it as the
// slot of its connection; the other modes a DMR radio on a DMR-mode hat
// reaches (YSF, NXDN, ASL, EchoLink, P25, M17 and Parrot) use it as the slot
// the radio talks on: a duplex hat links the mode to that slot, and a simplex
// hat marks its calls with it (direct mode TS1 or TS2).
const KeySlot = "slot"

// DefaultRadioSlot is the hotspot convention: TS2.
const DefaultRadioSlot = 2

// RadioSlotField is the Timeslot setting of a mode a DMR radio reaches
// without the mode being a DMR network.
func RadioSlotField() Field {
	return Field{Key: KeySlot, Label: "Timeslot", Kind: FieldSelect, Options: []string{"1", "2"},
		Default: "2", HatOnly: true, Advanced: true,
		Help: "The timeslot the DMR radio uses for this mode on the hat. 2 is the hotspot convention."}
}

// RadioSlot is the slot a DMR radio uses for a mode with settings s: 1 or 2,
// 2 when the setting is unset or not 1.
func RadioSlot(s Settings) int {
	if s.Get(KeySlot, "") == "1" {
		return 1
	}
	return DefaultRadioSlot
}
