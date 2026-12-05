import { test } from 'node:test';
import assert from 'node:assert/strict';
import { PARAM_FIELDS, REC_HELP, REVIEW_EXPORT_NOTE, REVIEW_PRIVACY, cleanNote, clampRecord, corrText, countsText, dbovText, didText, durationText, emptyText, heldText, limitedText, lastRating, recorderText, sameParams, setParam, sizeText, startText, statsText, callerText, tgText } from './levelreview.ts';
import { mmdvmConfig, mmdvmForm, recorderBody, withRecorder } from './mmdvm.ts';
import type { LevelParams, RecorderStatus, Station } from './types.ts';

const live: LevelParams = { targetDb: -38, followDbPerSec: 6, windowSec: 2, limitDb: 6, limitReleaseSec: 0.3, maxCutDb: 18, holdSpeechSec: 1, memoryOn: true };
const rec = (o: Partial<RecorderStatus> = {}): RecorderStatus => ({ available: true, on: true, calls: 42, bytes: 12_400_000, maxMb: 200, days: 7, written: 50, dropped: 0, queueLen: 0, ...o });

test('the caller and the talkgroup', () => {
  assert.equal(callerText({ caller: 'N0CALL', callerId: 1234567 }), 'N0CALL (1234567)');
  assert.equal(callerText({ caller: '1234567', callerId: 1234567 }), '1234567');
  assert.equal(callerText({ caller: 'N1CALL' }), 'N1CALL');
  assert.equal(callerText({ caller: '', callerId: 1234567 }), '1234567');
  assert.equal(callerText({ caller: '' }), 'Unknown caller');
  assert.equal(tgText(3100), 'TG 3100');
  assert.equal(tgText(0), '');
});

test('numbers read as the page shows them', () => {
  assert.equal(durationText(4200), '4.2 s');
  assert.equal(dbovText(-38.04), '-38 dBov');
  assert.equal(dbovText(undefined), 'n/a');
  assert.equal(corrText(3), '+3 dB');
  assert.equal(corrText(-12.04), '-12 dB');
  assert.equal(corrText(-0.01), '0 dB');
  assert.equal(heldText(0), '');
  assert.equal(heldText(800), 'held 0.8 s');
  assert.equal(limitedText(0), '');
  assert.equal(limitedText(300), 'limited 0.3 s');
  assert.equal(startText('held'), 'held for its level');
  assert.equal(startText('decoded'), 'decoded audio'); // an old recording
  assert.equal(sizeText(12_400_000), '12.4 MB');
  assert.equal(sizeText(830_000), '830 KB');
  assert.equal(sizeText(0), '0 B');
});

test('what the leveler did, in one line', () => {
  assert.equal(didText({ decided: true, start: 'held', avgGainDb: -6, heldMs: 800, limitedMs: 300, outDbov: -38 }), 'mean -6 dB, held for its level, held 0.8 s, limited 0.3 s, out -38 dBov');
  assert.equal(didText({ decided: true, start: 'memory', avgGainDb: 3, heldMs: 0 }), 'mean +3 dB, from memory, out n/a');
  assert.equal(didText({ decided: false, heldMs: 0, outDbov: -40 }), 'left alone, out -40 dBov');
  assert.equal(didText({ decided: true, failed: 'the vocoder did not decode its frames', start: 'none', heldMs: 0, outDbov: -40 }), 'not leveled (the vocoder failed), out -40 dBov');
  // A recording of the older leveler keeps its numbers.
  assert.equal(didText({ decided: true, by: 'decoded', correctionDb: -6, heldMs: 800, outDbov: -38 }), '-6 dB, decoded audio, held 0.8 s, out -38 dBov');
});

test('summary lines', () => {
  assert.equal(statsText({ mode: 'dmr', calls: 12, meanDbov: -38.2, stdDb: 2.14, minDbov: -44, maxDbov: -33 }), 'DMR: mean -38.2 dBov, std 2.1 dB, -44 to -33 (12 calls)');
  assert.equal(statsText({ mode: 'ysf', calls: 1, meanDbov: -38, stdDb: 0, minDbov: -38, maxDbov: -38 }), 'YSF: mean -38 dBov, std 0.0 dB, -38 to -38 (1 call)');
  assert.equal(countsText({ good: 3, quiet: 1, loud: 0 }), '3 good, 1 quiet, 0 loud');
});

test('the recorder line and the empty texts', () => {
  assert.equal(recorderText(rec()), 'Recording: 42 calls, 12.4 MB of 200 MB, kept 7 days');
  assert.equal(recorderText(rec({ on: false, calls: 1, days: 1 })), 'Recording is off: 1 call, 12.4 MB of 200 MB, kept 1 day');
  assert.match(recorderText(rec({ dropped: 3 })), /3 skipped when busy/);
  assert.match(recorderText(rec({ available: false })), /no place to keep recordings/);
  assert.match(emptyText(rec({ on: false })), /Recording is off/);
  assert.match(emptyText(rec()), /No recorded calls/);
});

test('settings: same as live, clamped entries', () => {
  assert.equal(sameParams(live, { ...live }), true);
  assert.equal(sameParams(live, { ...live, limitDb: 8 }), false);
  assert.equal(setParam(live, 'targetDb', '-30').targetDb, -30);
  assert.equal(setParam(live, 'targetDb', '5').targetDb, -10);
  assert.equal(setParam(live, 'followDbPerSec', 0).followDbPerSec, 0.5);
  assert.equal(setParam(live, 'targetDb', '').targetDb, -38);
  assert.equal(setParam(live, 'targetDb', 'abc').targetDb, -38);
  assert.equal(live.targetDb, -38); // the input is not changed
  for (const f of PARAM_FIELDS) assert.ok(f.min < f.max && f.step > 0, f.key);
});

test('size and retention entries are clamped', () => {
  assert.equal(clampRecord('500', 10, 2000, 200), 500);
  assert.equal(clampRecord('5', 10, 2000, 200), 10);
  assert.equal(clampRecord(9999, 10, 2000, 200), 2000);
  assert.equal(clampRecord('', 10, 2000, 200), 200);
  assert.equal(clampRecord('x', 1, 90, 7), 7);
});

test('ratings and notes', () => {
  assert.equal(lastRating({ ratings: [] }), '');
  const r = (verdict: 'good' | 'quiet' | 'loud') => ({ id: 'a', callId: 'c', at: '', verdict, params: live, mode: 'dmr', caller: 'N0CALL', result: { avgGainDb: 0, heldMs: 0 } });
  assert.equal(lastRating({ ratings: [r('good'), r('loud')] }), 'Loud');
  assert.equal(cleanNote('  hi  '), 'hi');
  assert.equal(cleanNote('x'.repeat(500)).length, 200);
});

test('the words say what stays on the node and what the export holds', () => {
  assert.match(REC_HELP, /stays on this node/);
  assert.match(REC_HELP, /other stations' voices/);
  assert.match(REVIEW_PRIVACY, /who called/);
  assert.match(REVIEW_PRIVACY, /stay on this node/);
  assert.match(REVIEW_EXPORT_NOTE, /callers and talkgroups, and your ratings/);
  assert.match(REVIEW_EXPORT_NOTE, /no audio/);
});

test('the recorder settings: off and the defaults are left out, the form keeps them', () => {
  assert.deepEqual(withRecorder(undefined, false, 200, 7), {});
  assert.deepEqual(withRecorder({ device: '/dev/ttyAMA0' }, true, 200, 7), { device: '/dev/ttyAMA0', recordCalls: true });
  assert.deepEqual(withRecorder({ recordCalls: true, recordMaxMb: 50 }, false, 200, 3), { recordDays: 3 });
  const st = { callsign: 'N0CALL', radio: { preset: 'mmdvm', mmdvm: { allowTx: true } }, advanced: {}, id: {} } as unknown as Station;
  assert.deepEqual(recorderBody(st, true, 100, 14).radio.mmdvm, { allowTx: true, recordCalls: true, recordMaxMb: 100, recordDays: 14 });
  assert.deepEqual(st.radio.mmdvm, { allowTx: true });
  const f = mmdvmForm({ recordCalls: true, recordMaxMb: 50, recordDays: 3 });
  assert.equal(f.recordCalls, true);
  assert.deepEqual(mmdvmConfig(f), { recordCalls: true, recordMaxMb: 50, recordDays: 3 });
  assert.deepEqual(mmdvmConfig(mmdvmForm({})), {});
  assert.equal(mmdvmForm(undefined).recordMaxMb, 200);
  assert.equal(mmdvmForm(undefined).recordDays, 7);
});
