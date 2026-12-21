# P25 test vectors

`mmdvmhost.txt` holds synthetic vectors (no recorded traffic). They were
generated once by a throwaway C++ harness linked against unmodified g4klx
MMDVMHost sources (commit 0b8f573a, 2026-12-19: P25NID, BCH, P25Data,
P25Audio, P25LowSpeedData, P25Utils, Hamming, RS634717, Golay24128,
AMBEFEC), so they do not come from this package's own encoder.

Lines:

- `nid <NAC> <DUID> <9 bytes>`: CP25NID(nac).encode(frame, duid), frame
  bytes 6 to 14: the 64-bit NID from frame bit 48, with the status symbol
  at frame bits 70 and 71 (left 0) inside it, then 6 bits of zeros.
- `hamming1063 <64 codewords>`: CHamming::encode1063 of the data values
  0 to 63 (data bits first, most significant first), 10 bits each.
- `ldu1 <216 bytes>`: a whole LDU1 on NAC 0x293: sync, NID, the nine
  IMBE frames `imbe(i)` for i = 0..8 through CP25Audio::encode (byte j of
  frame i is `i*29 + j*3 + 1`), link control from CP25Data::encodeLDU1
  (group call, MFId 0, source 1234567, destination 2002) and low speed data
  0x17 0x42 from CP25LowSpeedData::encode. Status symbols are left 0.
- `ldu2 <216 bytes>`: the same for an LDU2 with `imbe(9..17)`, encryption
  sync from CP25Data::encodeLDU2 (message indicator zeros, algorithm 0x80,
  key 0) and low speed data 0xA5 0x3C.

The harness and the reference clone are not part of the repository.
