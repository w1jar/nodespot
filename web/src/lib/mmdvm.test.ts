import { test } from 'node:test';
import assert from 'node:assert/strict';
import { CWID_LEVEL_HELP, CALL_GAP_HELP, RADIO_DELAY_HELP, validAirMs, MMDVM_VOICE_LEVEL_HELP, HAT_BRIDGE_TRIM_HELP, MMDVM_VOICE_LEVELS, VOICE_STOP_MAX, voiceStopDb, voiceStopOf, voiceLevelLabel, hatModeOf, savedHatMode, MMDVM_HAT_MODES, hatModeChoices, isMMDVM, mmdvmConfig, mmdvmError, mmdvmForm, mmdvmFreqError, mmdvmModemFreq, withVoiceLevel, voiceLevelBody, withLeveler, levelerBody, withLevelerMemory, withOutLevel, outLevelBody, outLevelLabel, clampOutLevel, validOutLevel, modemBoardText, modemFlagList, modemRXText, modemLastRxText, rfQualityText, modemStateText, prepareText, LEVELER_TARGET_MIN, LEVELER_TARGET_MAX, LEVELER_TARGET_DEFAULT, validLevelerTarget, levelerTargetLabel, withLevelerTarget, levelerTargetBody } from './mmdvm.ts';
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
  assert.equal(f.baud, 115200); assert.equal(f.duplex, true);
  assert.equal(mmdvmError(f), '');
  assert.deepEqual(mmdvmConfig(f), {});
  assert.deepEqual(mmdvmConfig(mmdvmForm({ device: '/dev/serial0', baud: 115200, colorCode: 1 })), {});
});

test('settings round-trip, frequencies in MHz', () => {
  const c = { device: '/dev/ttyAMA0', baud: 460800, duplex: false, rxFreqHz: 441456789, txFreqHz: 441456789,
    dmrRxOffsetHz: -250, rfPower: 0, colorCode: 0, resetGpio: 0 };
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
  assert.match(mmdvmError({ ...mmdvmForm(undefined), voiceLevelDb: -25 }), /radio volume/);
  assert.match(mmdvmError({ ...mmdvmForm(undefined), voiceLevelDb: 3 }), /radio volume/);
  assert.equal(mmdvmError({ ...mmdvmForm(undefined), voiceLevelDb: -24 }), '');
});

test('saving only the DMR receive level', () => {
  const stored = { device: '/dev/ttyAMA0', rxFreqHz: 441456789, txHold: true, txInvert: false, rxLevel: 40, txLevel: 60, voiceLevelDb: -6 };
  assert.deepEqual(withVoiceLevel(stored, -12), { ...stored, voiceLevelDb: -12 });
  const zero = withVoiceLevel(stored, 0);
  assert.equal('voiceLevelDb' in zero, false);
  assert.deepEqual(zero, { device: '/dev/ttyAMA0', rxFreqHz: 441456789, txHold: true, txInvert: false, rxLevel: 40, txLevel: 60 });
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
    [{ nxdnRxOffsetHz: 200000 }, 'NXDN receive offset'], [{ dmrRxOffsetHz: 1.5 }, 'DMR receive offset'], [{ rfPower: 101 }, 'RF power'],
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
  const f = { ...mmdvmForm(undefined), rxMHz: 438.0001, dmrRxOffsetHz: -200 };
  assert.match(mmdvmError(f), /bans/);
  assert.equal(mmdvmError({ ...f, dmrRxOffsetHz: '' }), '');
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

test('hat modes: every one can be chosen and saved', () => {
  assert.deepEqual(MMDVM_HAT_MODES.map((h) => h.label), ['DMR', 'YSF', 'NXDN', 'P25', 'D-Star']);
  const f = mmdvmForm(undefined);
  assert.equal(f.hatMode, 'dmr');
  assert.equal(mmdvmError(f), '');
  for (const h of ['ysf', 'nxdn', 'p25']) {
    assert.equal(mmdvmError({ ...f, hatMode: h }), '', h);
    assert.deepEqual(mmdvmConfig({ ...f, hatMode: h }), { hatMode: h }, h);
  }
  assert.deepEqual([undefined, {}, { hatMode: 'ysf' }, { hatMode: 'nxdn' }, { hatMode: 'p25' }, { hatMode: 'dstar' }].map(savedHatMode), ['dmr', 'dmr', 'ysf', 'nxdn', 'p25', 'dmr']);
  assert.match(mmdvmError({ ...f, hatMode: 'pocsag' }), /MMDVM mode must be/);
});

test('hat modes: D-Star needs Experimental modes', () => {
  const f = mmdvmForm(undefined);
  assert.equal(f.experimentalModes, false);
  assert.deepEqual(hatModeChoices(false).map((h) => h.value), ['dmr', 'ysf', 'nxdn', 'p25']);
  assert.deepEqual(hatModeChoices(true).map((h) => h.value), ['dmr', 'ysf', 'nxdn', 'p25', 'dstar']);
  assert.match(mmdvmError({ ...f, hatMode: 'dstar' }), /D-Star MMDVM mode is experimental/);
  const c = { hatMode: 'dstar', experimentalModes: true, dstarRxOffsetHz: 250, dmrRxOffsetHz: 100 };
  assert.equal(mmdvmError(mmdvmForm(c)), '');
  assert.deepEqual(mmdvmConfig(mmdvmForm(c)), c);
  assert.deepEqual(mmdvmModemFreq({ ...mmdvmForm(c), rxMHz: 441 }), { rx: 441000250, tx: 441000000 });
  assert.equal(savedHatMode(c), 'dstar');
  assert.equal(savedHatMode({ hatMode: 'dstar' }), 'dmr'); // the node runs DMR then
});

test('hat modes: saved settings round-trip', () => {
  const c = { hatMode: 'p25', p25Nac: 1000, nxdnRan: 5 };
  const f = mmdvmForm(c);
  assert.equal(mmdvmError(f), '');
  assert.deepEqual(mmdvmConfig(f), c);
  assert.match(mmdvmError({ ...f, p25Nac: '1000' }), /NAC/);
  assert.match(mmdvmError({ ...f, nxdnRan: 64 }), /RAN/);
  assert.deepEqual(mmdvmConfig({ ...f, p25Nac: '293', nxdnRan: 0 }), { hatMode: 'p25' });
});

test('the P25 NAC is typed in hex and saved as a number', () => {
  const f = mmdvmForm(undefined);
  assert.equal(f.p25Nac, '');
  assert.equal(mmdvmForm({ p25Nac: 1000 }).p25Nac, '3E8');
  assert.equal(mmdvmForm({ p25Nac: 5 }).p25Nac, '005');
  assert.equal(mmdvmForm({ p25Nac: 0 }).p25Nac, '000');
  assert.deepEqual(mmdvmConfig({ ...f, p25Nac: '3e8' }), { p25Nac: 1000 });
  for (const v of ['293', '', ' 293 ']) assert.deepEqual(mmdvmConfig({ ...f, p25Nac: v }), {}, v);
  assert.deepEqual(mmdvmConfig({ ...f, p25Nac: '0' }), { p25Nac: 0 });
  assert.deepEqual(mmdvmConfig({ ...f, p25Nac: 'f7e' }), { p25Nac: 0xf7e });
  for (const v of ['', '0', 'FFF', ' f7e ']) assert.equal(mmdvmError({ ...f, p25Nac: v }), '', v);
  for (const v of ['XYZ', '1000', '0x1', '-1']) assert.equal(mmdvmError({ ...f, p25Nac: v }), 'The P25 NAC must be hex, 000 to FFF', v);
});

test('hat mode receive offsets: each only in its mode, empty is 0', () => {
  const c = { hatMode: 'nxdn', rxFreqHz: 441e6, dmrRxOffsetHz: 200, ysfRxOffsetHz: 300, nxdnRxOffsetHz: 500, p25RxOffsetHz: -400 };
  const f = mmdvmForm(c);
  assert.equal(mmdvmError(f), '');
  assert.deepEqual(mmdvmConfig(f), c);
  for (const [hatMode, off] of [['dmr', 200], ['ysf', 300], ['nxdn', 500], ['p25', -400]] as const) {
    const key = hatModeOf(hatMode).offset;
    const g = { ...f, hatMode };
    assert.equal(mmdvmModemFreq(g)!.rx, 441e6 + off, hatMode);
    assert.equal(mmdvmModemFreq({ ...g, [key]: '' })!.rx, 441e6, hatMode);
    assert.equal(mmdvmModemFreq({ ...g, [key]: 0 })!.rx, 441e6, hatMode);
    assert.equal(mmdvmConfig({ ...g, [key]: 0 })[key], 0, hatMode);
    assert.equal(key in mmdvmConfig({ ...g, [key]: '' }), false, hatMode);
    assert.match(mmdvmError({ ...g, [key]: 1.5 }), new RegExp(`${hatMode.toUpperCase()} receive offset`));
  }
});

test('saving only the DMR leveler', () => {
  // On is the default: a saved config without the field reads as on, and an explicit false is off.
  const stored = { device: '/dev/ttyAMA0', txHold: true, voiceLevelDb: -6, levelerOn: false };
  const on = withLeveler(stored, true);
  assert.equal('levelerOn' in on, false);
  assert.deepEqual(on, { device: '/dev/ttyAMA0', txHold: true, voiceLevelDb: -6 });
  assert.deepEqual(withLeveler(stored, false), stored);
  assert.deepEqual(withLeveler(undefined, true), {});
  assert.deepEqual(withLeveler(undefined, false), { levelerOn: false });
  assert.equal(stored.levelerOn, false); // the input is not changed
  const st = { callsign: 'N0CALL', radio: { preset: 'mmdvm', mmdvm: { ...stored, levelerOn: undefined } }, advanced: {}, id: {} } as unknown as Station;
  assert.deepEqual(levelerBody(st, false).radio.mmdvm, { device: '/dev/ttyAMA0', txHold: true, voiceLevelDb: -6, levelerOn: false });
  assert.deepEqual(levelerBody(st, true).radio.mmdvm, { device: '/dev/ttyAMA0', txHold: true, voiceLevelDb: -6 });
  // The settings form keeps it.
  assert.equal(mmdvmForm(undefined).levelerOn, true);
  assert.equal(mmdvmForm({}).levelerOn, true);
  assert.equal(mmdvmForm({ levelerOn: false }).levelerOn, false);
  assert.equal(mmdvmForm({}).levelerMemoryOn, true);
  assert.equal(mmdvmForm({ levelerMemoryOn: false }).levelerMemoryOn, false);
  assert.deepEqual(mmdvmConfig(mmdvmForm({ levelerMemoryOn: false })), { levelerMemoryOn: false });
  assert.deepEqual(mmdvmConfig(mmdvmForm({ levelerMemoryOn: true })), {});
  assert.deepEqual(withLevelerMemory({ device: '/dev/ttyAMA0', levelerOn: false }, false), { device: '/dev/ttyAMA0', levelerOn: false, levelerMemoryOn: false });
  assert.deepEqual(withLevelerMemory({ levelerMemoryOn: false, txHold: true }, true), { txHold: true });
  assert.deepEqual(mmdvmConfig(mmdvmForm({ levelerOn: false })), { levelerOn: false });
  assert.deepEqual(mmdvmConfig(mmdvmForm({ levelerOn: true })), {});
  assert.deepEqual(mmdvmConfig(mmdvmForm(undefined)), {});
});

test('the outgoing level', () => {
  assert.equal(outLevelLabel(0), 'Unchanged');
  assert.equal(outLevelLabel(3.5), '+3.5 dB');
  assert.equal(outLevelLabel(-6), '\u22126 dB');
  assert.equal(clampOutLevel(2.3), 2.5);
  assert.equal(clampOutLevel(-20), -12);
  assert.equal(clampOutLevel(20), 6);
  assert.equal(clampOutLevel(Number.NaN), 0);
  assert.equal(Object.is(clampOutLevel(-0.2), 0), true);
  assert.equal(validOutLevel(-12), true);
  assert.equal(validOutLevel(6), true);
  assert.equal(validOutLevel(-0.5), true);
  assert.equal(validOutLevel(6.5), false);
  assert.equal(validOutLevel(-12.5), false);
  assert.equal(validOutLevel(1.25), false);
  assert.equal(mmdvmForm(undefined).outLevelDb, 0);
  assert.equal(mmdvmForm({ outLevelDb: -4.5 }).outLevelDb, -4.5);
  assert.deepEqual(mmdvmConfig(mmdvmForm({ outLevelDb: -4.5 })), { outLevelDb: -4.5 });
  assert.deepEqual(mmdvmConfig(mmdvmForm({ outLevelDb: 0 })), {});
  assert.match(mmdvmError({ ...mmdvmForm(undefined), outLevelDb: 7 }), /outgoing level/);
  assert.match(mmdvmError({ ...mmdvmForm(undefined), outLevelDb: 1.25 }), /outgoing level/);
  assert.equal(mmdvmError({ ...mmdvmForm(undefined), outLevelDb: -12 }), '');
  const stored = { device: '/dev/ttyAMA0', txHold: true, voiceLevelDb: -6, levelerOn: false, outLevelDb: 2 };
  assert.deepEqual(withOutLevel(stored, -3), { ...stored, outLevelDb: -3 });
  assert.equal('outLevelDb' in withOutLevel(stored, 0), false); // 0 is the default and is left out
  assert.deepEqual(withOutLevel(undefined, 4), { outLevelDb: 4 });
  assert.deepEqual(withOutLevel(undefined, 0), {});
  assert.deepEqual(withOutLevel({}, 40), { outLevelDb: 6 });
  assert.equal(stored.outLevelDb, 2); // the input is not changed
  const st = { callsign: 'N0CALL', radio: { preset: 'mmdvm', mmdvm: stored }, advanced: {}, id: {} } as unknown as Station;
  assert.deepEqual(outLevelBody(st, 1.5).radio.mmdvm, { ...stored, outLevelDb: 1.5 });
  assert.deepEqual(outLevelBody(st, 0).radio.mmdvm, { device: '/dev/ttyAMA0', txHold: true, voiceLevelDb: -6, levelerOn: false });
});

test('the voice level slider runs from the quietest stop to as received', () => {
  assert.equal(VOICE_STOP_MAX, MMDVM_VOICE_LEVELS.length - 1);
  assert.equal(voiceStopDb(0), -24);
  assert.equal(voiceStopDb(VOICE_STOP_MAX), 0);
  assert.equal(voiceStopOf(0), VOICE_STOP_MAX);
  assert.equal(voiceStopOf(-24), 0);
  for (const db of MMDVM_VOICE_LEVELS) assert.equal(voiceStopDb(voiceStopOf(db)), db);
  assert.equal(voiceStopDb(voiceStopOf(-10)), -9); // not on the list: the nearest stop
  assert.equal(voiceStopDb(99), 0);
});

test('the radio volume is the one knob and the transcoded slider a small trim', () => {
  assert.match(MMDVM_VOICE_LEVEL_HELP, /about half/);
  assert.match(MMDVM_VOICE_LEVEL_HELP, /Every mode is leveled to the same point/);
  assert.match(HAT_BRIDGE_TRIM_HELP, /small trim/);
  assert.match(HAT_BRIDGE_TRIM_HELP, /even with DMR and YSF/);
});

test('the CW ID on the hat is off by default and saved only when on', () => {
  assert.equal(mmdvmForm(undefined).cwId, false);
  assert.deepEqual(mmdvmConfig(mmdvmForm(undefined)), {});
  assert.deepEqual(mmdvmConfig(mmdvmForm({ cwId: true })), { cwId: true });
  assert.equal(mmdvmForm({ cwId: true }).cwId, true);
});

test('the CW ID level: default 50 left out, a set value and 0 saved, range checked', () => {
  assert.equal(mmdvmForm(undefined).cwIdLevel, 50);
  assert.equal(mmdvmForm({ cwIdLevel: 30 }).cwIdLevel, 30);
  assert.deepEqual(mmdvmConfig(mmdvmForm({ cwId: true, cwIdLevel: 50 })), { cwId: true });
  assert.deepEqual(mmdvmConfig(mmdvmForm({ cwId: true, cwIdLevel: 30 })), { cwId: true, cwIdLevel: 30 });
  assert.deepEqual(mmdvmConfig(mmdvmForm({ cwIdLevel: 0 })), { cwIdLevel: 0 });
  const f = mmdvmForm(undefined);
  assert.equal(mmdvmError(f), '');
  for (const bad of [101, -1, 2.5]) assert.match(mmdvmError({ ...f, cwIdLevel: bad }), /CW ID level/);
  assert.equal(mmdvmError({ ...f, cwIdLevel: '' }), '');
  assert.match(CWID_LEVEL_HELP, /reopens the modem/);
});

test('the call gap and radio delay: defaults, range and steps of 50, saved only when changed', () => {
  const f = mmdvmForm(undefined);
  assert.equal(f.callGapMs, 300);
  assert.equal(f.radioDelayMs, 500);
  assert.deepEqual(mmdvmConfig(f), {});
  assert.deepEqual(mmdvmConfig(mmdvmForm({ callGapMs: 0, radioDelayMs: 1250 })), { callGapMs: 0, radioDelayMs: 1250 });
  assert.deepEqual(mmdvmConfig({ ...f, callGapMs: '', radioDelayMs: null }), {}); // an empty field is the default
  assert.equal(mmdvmError({ ...f, callGapMs: 2000, radioDelayMs: 3000 }), '');
  assert.match(mmdvmError({ ...f, callGapMs: 2050 }), /gap between calls/);
  assert.match(mmdvmError({ ...f, callGapMs: 125 }), /gap between calls/);
  assert.match(mmdvmError({ ...f, callGapMs: -50 }), /gap between calls/);
  assert.match(mmdvmError({ ...f, radioDelayMs: 3050 }), /radio delay/);
  assert.match(mmdvmError({ ...f, radioDelayMs: 520 }), /radio delay/);
  assert.equal(validAirMs(0, 2000), true);
  assert.equal(validAirMs(Number.NaN, 2000), false);
  assert.equal(CALL_GAP_HELP, 'Gap between back-to-back calls. Some radios keep the previous caller on screen without it.');
  assert.equal(RADIO_DELAY_HELP, 'How long your radio takes to play audio it receives. Raise it if Now calling clears before the audio ends.');
});

test('leveler target loudness', () => {
  assert.equal(LEVELER_TARGET_MIN, -44); assert.equal(LEVELER_TARGET_MAX, -30); assert.equal(LEVELER_TARGET_DEFAULT, -38);
  assert.equal(validLevelerTarget(-38), true); assert.equal(validLevelerTarget(-44), true); assert.equal(validLevelerTarget(-30), true);
  assert.equal(validLevelerTarget(-29), false); assert.equal(validLevelerTarget(-45), false); assert.equal(validLevelerTarget(-37.5), false);
  assert.equal(levelerTargetLabel(-38), '−38 dBov (default)');
  assert.equal(levelerTargetLabel(-34), '−34 dBov (4 dB louder)');
  assert.equal(levelerTargetLabel(-41), '−41 dBov (3 dB quieter)');
  const f = mmdvmForm(undefined);
  assert.equal(f.levelerTargetDb, -38);
  assert.deepEqual(mmdvmConfig(f), {}, 'the default is left out');
  const g = mmdvmForm({ levelerTargetDb: -33 });
  assert.equal(mmdvmError(g), '');
  assert.deepEqual(mmdvmConfig(g), { levelerTargetDb: -33 });
  assert.match(mmdvmError({ ...g, levelerTargetDb: -20 }), /target loudness must be -44 to -30/);
  assert.deepEqual(withLevelerTarget({ device: '/dev/ttyAMA0', levelerTargetDb: -33 }, -38), { device: '/dev/ttyAMA0' });
  assert.deepEqual(withLevelerTarget(undefined, -35), { levelerTargetDb: -35 });
  const st = { callsign: 'N0CALL', radio: { kind: 'mmdvm', mmdvm: { device: '/dev/ttyAMA0' } } } as unknown as Station;
  assert.deepEqual(levelerTargetBody(st, -32).radio.mmdvm, { device: '/dev/ttyAMA0', levelerTargetDb: -32 });
  assert.equal((levelerTargetBody(st, -32) as unknown as { callsign: string }).callsign, 'N0CALL');
});

test('RF quality text', () => {
  assert.equal(rfQualityText(0.008, 0), 'BER 0.8 % \u00b7 loss 0.0 %');
  assert.equal(rfQualityText(0.0421, 0.125), 'BER 4.2 % \u00b7 loss 12.5 %');
  assert.equal(rfQualityText(0, 0), 'BER 0.0 % \u00b7 loss 0.0 %');
});

test('the receive line carries the quality while it is known', () => {
  const call = { slot: 2, src: 3100001, dst: 91, since: '2026-11-20T10:00:00Z' };
  assert.equal(modemRXText(modem({ rxState: 'receiving', rxCall: call })), 'Receiving a call on slot 2: 3100001 \u2192 91');
  assert.equal(modemRXText(modem({ rxState: 'receiving', rxCall: { ...call, quality: { bursts: 20, ber: 0.008, loss: 0 } } })),
    'Receiving a call on slot 2: 3100001 \u2192 91, BER 0.8 % \u00b7 loss 0.0 %');
});

test('the last RF call line', () => {
  const call = { slot: 2, src: 3100001, dst: 91, since: '2026-11-20T10:00:00Z', end: '2026-11-20T10:00:04.200Z' };
  assert.equal(modemLastRxText(modem({})), '');
  assert.equal(modemLastRxText(modem({ lastRxCall: { ...call, quality: { bursts: 70, ber: 0.008, loss: 0 } } })), 'Last RF call: 3100001 \u2192 91, 4.2 s, BER 0.8 % \u00b7 loss 0.0 %');
  assert.equal(modemLastRxText(modem({ lastRxCall: call })), 'Last RF call: 3100001 \u2192 91, 4.2 s');
  assert.equal(modemLastRxText(modem({ lastRxCall: { ...call, end: undefined, private: true } })), 'Last RF call: 3100001 \u2192 private 91');
});
