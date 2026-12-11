package k4h818

// The tables below are copied from P as text (never run). Do not edit them
// by hand; they must stay identical to the vendor's.

// ctcssX100 is the 38 CTCSS tones of P's codelookup (P L45-L84), in Hz
// times 100 as AT+09 and AT+11 take them (P L1185: "100.0" is sent as 10000).
var ctcssX100 = [...]int{
	6700, 7190, 7440, 7700, 7970, 8250, 8540, 8850, 9150, 9480,
	9740, 10000, 10350, 10720, 11090, 11480, 11880, 12300, 12730, 13180,
	13650, 14130, 14620, 15140, 15670, 16220, 16790, 17380, 17990, 18620,
	19280, 20350, 21070, 21810, 22570, 23360, 24180, 25030,
}

// dcsCodes is the 83 DCS codes of P's dcs_codes (P L86-L94).
var dcsCodes = [...]string{
	"023", "025", "026", "031", "032", "043", "047", "051", "054", "065",
	"071", "072", "073", "074", "114", "115", "116", "125", "131", "132",
	"134", "143", "152", "155", "156", "162", "165", "172", "174", "205",
	"223", "226", "243", "244", "245", "251", "261", "263", "265", "271",
	"306", "311", "315", "331", "343", "346", "351", "364", "365", "371",
	"411", "412", "413", "423", "431", "432", "445", "464", "465", "466",
	"503", "506", "516", "532", "546", "565", "606", "612", "624", "627",
	"631", "632", "654", "662", "664", "703", "712", "723", "731", "732",
	"734", "743", "754",
}

// dcsNormal is the raw value sent for each DCS code (P L98-L109), whatever
// the polarity: P always sends dcs_normal[i] and the polarity separately
// (P L430-L440, L1513-L1527). P's dcs_inverted table is never sent.
var dcsNormal = [...]int{
	0x640E37, 0x540F6B, 0x340DD3, 0x4C0FC5, 0x2C0D7D, 0x620B6D, 0x720DF8,
	0x4A0A9F, 0x1A097B, 0x560C5D, 0x4E0CF3, 0x2E0E4B, 0x6E0B3A, 0x1E0F17,
	0x190BD6, 0x590EA7, 0x390C1F, 0x550EF0, 0x4D0E5E, 0x2D0CE6, 0x1D0DBA,
	0x630AF6, 0x2B09BC, 0x5B0D91, 0x3B0F29, 0x2709EB, 0x570DC6, 0x2F0FD0,
	0x1F0E8C, 0x508CBB, 0x648B8B, 0x34886F, 0x628ED1, 0x128AFC, 0x528F8D,
	0x4A8F23, 0x468F74, 0x6688BD, 0x5689E1, 0x4E894F, 0x318F98, 0x498D8E,
	0x598B1B, 0x4D8BE2, 0x638F4A, 0x338CAE, 0x4B8EB8, 0x178D0B, 0x57887A,
	0x4F88D4, 0x484B77, 0x2849CF, 0x684CBE, 0x644CE9, 0x4C4D1B, 0x2C4FA3,
	0x5248EF, 0x164BF2, 0x564E83, 0x364C3B, 0x614B1E, 0x3148FA, 0x394EC1,
	0x2D4E38, 0x334BCC, 0x574F18, 0x30CCDD, 0x28CC73, 0x14CD78, 0x74CFC0,
	0x4CC8A7, 0x2CCA1F, 0x1ACE19, 0x26CF12, 0x16CE4E, 0x61CEA2, 0x29CDE8,
	0x65C8CE, 0x4DC93C, 0x2DCB84, 0x1DCAD8, 0x63CD94, 0x1BCF82,
}

// volume1 and volume2 map the friendly RX volume 0-39 to the AT+14 and
// AT+15 values (P L127-L128, L834-L838).
var volume1 = [...]int{
	3, 5, 5, 6, 5, 6, 6, 8, 6, 5, 7, 10, 8, 10, 8, 9, 8, 9, 11, 10,
	11, 10, 11, 9, 11, 9, 12, 9, 12, 15, 12, 15, 12, 15, 12, 15, 13, 15, 15, 15,
}

var volume2 = [...]int{
	8, 4, 5, 4, 6, 5, 6, 4, 7, 9, 7, 5, 7, 6, 8, 8, 9, 9, 8, 9,
	9, 10, 10, 12, 11, 13, 11, 14, 12, 9, 13, 10, 14, 11, 15, 12, 15, 13, 14, 15,
}
