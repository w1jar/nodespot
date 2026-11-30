import { test } from 'node:test';
import assert from 'node:assert/strict';
import { MMDVM_VOICE_LEVELS, voiceLevelLabel, MMDVM_HAT_NOT_TESTED, hatLabel, hatSelectable, MMDVM_HAT_MODES, isMMDVM, mmdvmConfig, mmdvmError, mmdvmForm, mmdvmFreqError, withVoiceLevel, voiceLevelBody, modemBoardText, modemFlagList, modemRXText, modemStateText, prepareText, dialTG, dialedRef, slotConfig, slotDialText, slotError, slotWarnings, modemSlotText } from './mmdvm.ts';
import type { ModemInfo, Station } from './types.ts';

const flags = { raw: 0, tx: false, rxOverflow: false, txOverflow: false, adcOverflow: false, dacOverflow: false, lockout: false, carrierDetect: false };
const modem = (o: Partial<ModemInfo>): ModemInfo => ({
  configured: true, running: true, connected: true, device: '/dev/serial0', baud: 115200, detectOnly: true,
  duplexCapable: true, duplex: true, flags, rxOverflows: 0, txOverflows: 0, space: [10, 25], reopens: 0, naks: 0, ...o,
});

test('the preset name', () => {
  assert.equal(isMMDVM('mmdvm'), true);
  assert.equal(isMMDVM(' MMDVM '), true);
  assert.equal(isMMDVM('shari'), false);
  assert.equal(isMMDVM(undefined), false);
});

test('defaults round-trip to an empty config', () => {
  const f = mmdvmForm(undefined);
  assert.equal(f.baud, 115200); assert.equal(f.duplex, true); assert.equal(f.allowTx, false);
  assert.equal(mmdvmError(f), '');
  assert.deepEqual(mmdvmConfig(f), {});
  assert.deepEqual(mmdvmConfig(mmdvmForm({ device: '/dev/serial0', baud: 115200, colorCode: 1 })), {});
});

test('settings round-trip, frequencies in MHz', () => {
  const c = { device: '/dev/ttyAMA0', baud: 460800, duplex: false, rxFreqHz: 441456789, txFreqHz: 441456789,
    rxOffsetHz: -250, txOffsetHz: 300, rfPower: 0, colorCode: 0, allowTx: true, resetGpio: 0 };
  const f = mmdvmForm(c);
  assert.equal(f.rxMHz, 441.456789);
  assert.equal(mmdvmError(f), '');
  assert.deepEqual(mmdvmConfig(f), c);
});

test('DMR receive level', () => {
  assert.deepEqual(MMDVM_VOICE_LEVELS, [0, -3, -6, -9, -12, -18, -24]);
  assert.equal(voiceLevelLabel(0), '0 dB (as received)');
  assert.equal(voiceLevelLabel(-6), '\u22126 dB');
  assert.equal(mmdvmForm(undefined).voiceLevelDb, 0);
  assert.equal(mmdvmForm({ voiceLevelDb: -12 }).voiceLevelDb, -12);
  assert.deepEqual(mmdvmConfig(mmdvmForm({ voiceLevelDb: -12 })), { voiceLevelDb: -12 });
  assert.deepEqual(mmdvmConfig(mmdvmForm({ voiceLevelDb: 0 })), {});
  assert.match(mmdvmError({ ...mmdvmForm(undefined), voiceLevelDb: -25 }), /receive level/);
  assert.match(mmdvmError({ ...mmdvmForm(undefined), voiceLevelDb: 3 }), /receive level/);
  assert.equal(mmdvmError({ ...mmdvmForm(undefined), voiceLevelDb: -24 }), '');
});

test('saving only the DMR receive level', () => {
  const stored = { device: '/dev/ttyAMA0', rxFreqHz: 441456789, allowTx: true, txInvert: false, rxLevel: 40, txLevel: 60, voiceLevelDb: -6 };
  assert.deepEqual(withVoiceLevel(stored, -12), { ...stored, voiceLevelDb: -12 });
  const zero = withVoiceLevel(stored, 0);
  assert.equal('voiceLevelDb' in zero, false);
  assert.deepEqual(zero, { device: '/dev/ttyAMA0', rxFreqHz: 441456789, allowTx: true, txInvert: false, rxLevel: 40, txLevel: 60 });
  assert.deepEqual(withVoiceLevel(undefined, -3), { voiceLevelDb: -3 });
  assert.deepEqual(withVoiceLevel(undefined, 0), {});
  assert.equal(stored.voiceLevelDb, -6); // the input is not changed
  const st = { callsign: 'N0CALL', radio: { preset: 'mmdvm', mmdvm: stored }, advanced: { hangMs: 500 }, id: {} } as unknown as Station;
  const b = voiceLevelBody(st, -18);
  assert.deepEqual(b.radio.mmdvm, { ...stored, voiceLevelDb: -18 });
  assert.equal(b.radio.preset, 'mmdvm');
  assert.deepEqual(b.advanced, st.advanced);
  assert.equal(b.callsign, 'N0CALL');
});

test('validation', () => {
  const ok = mmdvmForm(undefined);
  const bad: [Partial<ReturnType<typeof mmdvmForm>>, string][] = [
    [{ device: 'serial0' }, 'serial port'], [{ device: '/dev/../etc/passwd' }, 'serial port'], [{ device: '/dev/..' }, 'serial port'],
    [{ baud: 9600 }, 'baud'], [{ rxMHz: 50 }, 'receive frequency'], [{ rxMHz: 441, txMHz: 436 }, 'bans'], [{ rxMHz: 146 }, 'bans'], [{ rxMHz: 160, duplex: false, txMHz: 160 }, 'none of the bands'], [{ rxMHz: 146.5 }, 'only UHF'], [{ txMHz: 2000 }, 'transmit frequency'],
    [{ txOffsetHz: 200000 }, 'transmit offset'], [{ rxOffsetHz: 1.5 }, 'receive offset'], [{ rfPower: 101 }, 'RF power'],
    [{ colorCode: 16 }, 'color code'], [{ resetGpio: -1 }, 'reset GPIO'],
  ];
  for (const [o, want] of bad) assert.match(mmdvmError({ ...ok, ...o }), new RegExp(want), JSON.stringify(o));
  assert.equal(mmdvmError({ ...ok, rxMHz: '', rfPower: '', colorCode: '' }), '');
});

test('status texts', () => {
  assert.equal(modemStateText(null), 'Unknown');
  assert.equal(modemStateText(modem({ configured: false, running: false })), 'Not in use');
  assert.match(modemStateText(modem({ running: false })), /restarts/);
  assert.equal(modemStateText(modem({ connected: false })), 'Not answering on /dev/serial0');
  assert.equal(modemStateText(modem({ state: 'idle' })), 'Connected, idle');
  assert.deepEqual(modemFlagList({ ...flags, rxOverflow: true, lockout: true }), ['RX buffer overflow', 'Lockout']);
  assert.deepEqual(modemFlagList(undefined), []);
  assert.equal(modemBoardText(modem({ board: 'MMDVM_HS' })), 'MMDVM_HS (duplex capable)');
  assert.equal(modemBoardText(modem({ board: 'ZUMspot', duplexCapable: false })), 'ZUMspot (simplex)');
  assert.equal(modemBoardText(modem({})), 'Unrecognized board');
});

test('prepare texts', () => {
  assert.equal(prepareText({ model: '', changes: ['a', 'b'], units: [], rebootNeeded: true }), 'Prepared the Pi (2 changes). Reboot the Pi to finish.');
  assert.equal(prepareText({ model: '', changes: [], units: [], rebootNeeded: false }), 'The Pi was already prepared.');
});

test('frequency rules mirror the modem firmware', () => {
  const ok = (rx: number, tx: number, duplex = true) => mmdvmFreqError(rx, tx, duplex);
  assert.equal(ok(441e6, 441e6), '');
  assert.equal(ok(444.9e6, 439.9e6), '');
  assert.equal(ok(430e6, 430e6, false), '');
  assert.equal(ok(145e6, 145e6, false), '');
  assert.match(ok(437e6, 441e6), /bans/);
  assert.match(ok(435e6, 441e6), /bans/);
  assert.match(ok(441e6, 438e6), /bans/);
  assert.equal(ok(438.000001e6, 441e6), '');
  assert.match(ok(145.8e6, 145.8e6, false), /bans/);
  assert.match(ok(146e6, 146e6, false), /bans/);
  assert.match(ok(441e6, 480e6), /none of the bands/);
  assert.match(ok(441e6, 200e6, false), /none of the bands/);
  assert.match(ok(145e6, 145e6), /below 420 MHz/);
  assert.match(ok(441e6, 475e6), /none of the bands/);
  assert.equal(ok(841e6 + 1e6, 842e6, false), '');
});

test('offsets count and transmit defaults to receive', () => {
  const f = { ...mmdvmForm(undefined), rxMHz: 438.0001, rxOffsetHz: -200 };
  assert.match(mmdvmError(f), /bans/);
  assert.equal(mmdvmError({ ...f, rxOffsetHz: '' }), '');
  assert.equal(mmdvmError({ ...mmdvmForm(undefined), rxMHz: '', txMHz: 436 }), '');
});

test('receive texts', () => {
  assert.equal(modemRXText(null), '');
  assert.equal(modemRXText(modem({ running: false })), '');
  assert.equal(modemRXText(modem({ rxState: 'listening' })), 'Listening');
  assert.equal(modemRXText(modem({ rxState: 'receiving', rxCall: { slot: 2, src: 1234567, dst: 91, since: '2026-11-28T00:00:00Z' } })), 'Receiving a call on slot 2: 1234567 → 91');
  assert.match(modemRXText(modem({ rxState: 'receiving', rxCall: { slot: 2, src: 1234567, dst: 7654321, private: true, since: '' } })), /private 7654321/);
  assert.match(modemRXText(modem({ rxState: 'detect' })), /no receive frequency/);
});

test('hat modes: YSF, NXDN and P25 say "Not tested yet" and cannot be selected or saved', () => {
  assert.equal(MMDVM_HAT_NOT_TESTED, 'Not tested yet');
  assert.deepEqual(MMDVM_HAT_MODES.map(hatLabel), ['DMR', 'YSF (Not tested yet)', 'NXDN (Not tested yet)', 'P25 (Not tested yet)']);
  const f = mmdvmForm(undefined);
  assert.equal(f.hatMode, 'dmr');
  assert.equal(mmdvmError(f), '');
  for (const h of ['ysf', 'nxdn', 'p25']) {
    assert.equal(hatSelectable(h, false), false, h);
    assert.match(mmdvmError({ ...f, hatMode: h }), /not tested yet/, h);
    assert.deepEqual(mmdvmConfig({ ...f, hatMode: h }), {}, h);
  }
  assert.equal(hatSelectable('dmr', false), true);
  assert.match(mmdvmError({ ...f, hatMode: 'dstar' }), /hat mode/);
});

test('hat modes: saved experimental settings round-trip', () => {
  const c = { hatMode: 'p25', experimentalModes: true, p25Nac: 1000, nxdnRan: 5 };
  const f = mmdvmForm(c);
  assert.equal(mmdvmError(f), '');
  assert.equal(hatSelectable('p25', f.experimental), true);
  assert.deepEqual(mmdvmConfig(f), c);
  assert.match(mmdvmError({ ...f, p25Nac: 4096 }), /NAC/);
  assert.match(mmdvmError({ ...f, nxdnRan: 64 }), /RAN/);
  assert.deepEqual(mmdvmConfig({ ...f, p25Nac: 659, nxdnRan: 0 }), { hatMode: 'p25', experimentalModes: true });
});

test('slots: old configs keep the selected mode on slot 2', () => {
  const f = mmdvmForm({ duplex: true });
  assert.equal(f.slots[0].dest, 'none');
  assert.equal(f.slots[1].dest, 'selected');
  assert.deepEqual(mmdvmConfig(f), {});
});

test('slots round-trip, defaults left out', () => {
  const c = { slot1: { dest: 'tgif', reflectorMode: 'ysf', reflector: '12345', stickS: 30 }, slot2: { dest: 'bm', unlinkTg: 0 } };
  const f = mmdvmForm(c);
  assert.equal(mmdvmError(f), '');
  assert.deepEqual(mmdvmConfig(f), c);
  f.slots[0].reflectorTg = 7; f.slots[0].dialPrefix = 7; f.slots[0].unlinkTg = 4000;
  assert.deepEqual(slotConfig(f.slots[0], 1), c.slot1);
});

test('dial numbers', () => {
  assert.equal(dialTG(7, '12345'), 712345);
  assert.equal(dialTG(7, 10), 700010);
  assert.equal(dialTG(167, '77215'), 16777215);
  assert.equal(dialTG(167, '77216'), 0);
  assert.equal(dialTG(0, '12345'), 0);
  assert.equal(dialedRef(7, 712345), '12345');
  assert.equal(dialedRef(7, 700010), '10');
  assert.equal(dialedRef(7, 7), '');
  const s = mmdvmForm({ slot2: { dest: 'bm', reflectorMode: 'ysf', reflector: '12345' } }).slots[1];
  assert.match(slotDialText(s), /talkgroup 7 to talk on YSF reflector 12345/);
  assert.match(slotDialText(s), /712345 links 12345/);
  assert.match(slotDialText(s), /talkgroup 4000 to drop the link/);
  assert.match(slotDialText(mmdvmForm({ slot2: { dest: 'bm', reflectorMode: 'nxdn' } }).slots[1]), /700010 links 10/);
  assert.equal(slotDialText(mmdvmForm({ slot2: { dest: 'bm' } }).slots[1]), '');
});

test('slot errors mirror the node', () => {
  const s = (o: object, n: 1 | 2 = 2) => slotError(mmdvmForm({ [`slot${n}`]: o }).slots[n - 1], n);
  assert.equal(s({ dest: 'bm', reflectorMode: 'ysf', reflector: '12345' }), '');
  assert.match(s({ dest: 'echolink' }), /pick where/);
  assert.match(s({ dest: 'bm', reflector: '123456' }), /up to 5 digits/);
  assert.match(s({ dest: 'nxdn', reflector: '70000' }), /1 to 65535/);
  assert.match(s({ dest: 'bm', dialPrefix: 167 }), /0 to 166/);
  assert.match(s({ dest: 'bm', stickS: 0 }), /1 to 300/);
  assert.match(s({ dest: 'bm', reflectorTg: 4000 }), /must differ/);
  assert.match(s({ dest: 'bm', unlinkTg: 712345 }), /dial range/);
  assert.match(mmdvmError(mmdvmForm({ slot1: { dest: 'ysf' }, slot2: { dest: 'bm', reflectorMode: 'ysf' } })), /Only one slot can reach YSF/);
  assert.equal(mmdvmError(mmdvmForm({ duplex: false, rxFreqHz: 145500000, slot1: { dest: 'ysf' }, slot2: { dest: 'bm', reflectorMode: 'ysf' } })), '');
});

test('slot warnings mirror the node', () => {
  const s = mmdvmForm({ slot2: { reflectorMode: 'ysf', unlinkTg: 9 } }).slots[1];
  const bm = slotWarnings(s, 'bm').join(' ');
  assert.match(bm, /unlink talkgroup 9 is BrandMeister's local talkgroup/);
  assert.match(bm, /700001 to 799999/);
  assert.match(slotWarnings(s, 'tgif').join(' '), /TG 7 and 700001 to 799999 may be real TGIF talkgroups/);
  assert.deepEqual(slotWarnings(mmdvmForm(undefined).slots[1], 'tgif'), []);
});

test('the modem card slot line', () => {
  assert.equal(modemSlotText({ slot: 1, live: false }), 'Slot 1: not used');
  assert.equal(modemSlotText({ slot: 1, dest: 'tgif', live: false }), 'Slot 1: TGIF (not active)');
  assert.equal(modemSlotText({ slot: 2, dest: 'bm', live: true, reflector: '12345', reflectorMode: 'ysf', linkTg: 7, owner: 'ysf' }),
    'Slot 2: BrandMeister, linked to YSF reflector 12345 on talkgroup 7; busy with YSF');
});
