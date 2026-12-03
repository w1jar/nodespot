import { test } from 'node:test';
import assert from 'node:assert/strict';
import { FIXED_LEVEL_HINT, automaticText, clearedText, linkedNotice, parrotAvailable, parseCleared, replacementText, restoreOverride, clearOverride, offsetOf, offsetText, offsetWord, offsetsDirty, offsetsOf, overrideNotice, overrideTarget, speechLevelText, targetText, transmissionText, withOffsets } from './audiolevels.ts';
import type { AudioLevels } from './types.ts';

const lv = (o: Partial<AudioLevels> = {}): AudioLevels => ({ path: 'vocoder', rxTargetDb: -25, txTargetDb: -25, rxOverride: false, txOverride: false, ...o });

test('offsets are halves inside -6 to 6, 0 for anything else', () => {
  assert.equal(offsetOf(3), 3);
  assert.equal(offsetOf('-2'), -2);
  assert.equal(offsetOf(2.6), 2.5);
  assert.equal(offsetOf(-1.5), -1.5);
  assert.equal(offsetOf(1.2), 1);
  assert.equal(offsetOf(99), 6);
  assert.equal(offsetOf(-99), -6);
  for (const v of [undefined, null, NaN, 'x', '']) assert.equal(offsetOf(v), 0);
  assert.ok(Object.is(offsetOf(-0.2), 0)); // never -0
});

test('offset text and word', () => {
  assert.equal(offsetText(0), '0 dB');
  assert.equal(offsetText(2), '+2 dB');
  assert.equal(offsetText(-3), '-3 dB');
  assert.equal(offsetText(1.5), '+1.5 dB');
  assert.equal(offsetText(-0.5), '-0.5 dB');
  assert.deepEqual([-1, 0, 1].map(offsetWord), ['Quieter', 'Normal', 'Louder']);
});

test('target text names the path, or the Audio tab when it overrides', () => {
  assert.equal(targetText(lv(), 'rx'), 'Target now: -25 dBFS (vocoder)');
  assert.equal(targetText(lv({ path: 'analog', rxTargetDb: -22 }), 'rx'), 'Target now: -22 dBFS (analog)');
  assert.equal(targetText(lv({ path: 'echolink', rxTargetDb: -22 }), 'rx'), 'Target now: -22 dBFS (EchoLink)');
  assert.equal(targetText(lv({ path: 'analog' }), 'tx'), 'Target now: -25 dBFS (every mode)');
  assert.equal(targetText(lv({ rxOverride: true, rxTargetDb: -20 }), 'rx'), 'Target now: -20 dBFS (set on the Audio tab)');
  assert.equal(targetText(lv({ txOverride: true }), 'tx'), 'Target now: -25 dBFS (set on the Audio tab)');
  assert.equal(targetText(undefined, 'rx'), '');
});

test('override detection and notice', () => {
  assert.equal(overrideTarget({}, 'rx'), undefined);
  assert.equal(overrideTarget({ rxAgcTargetDb: 0 }, 'rx'), undefined);
  assert.equal(overrideTarget({ rxAgcTargetDb: -25 }, 'rx'), -25);
  assert.equal(overrideTarget({ rxAgcTargetDb: -25 }, 'tx'), undefined);
  assert.equal(overrideNotice({ txAgcTargetDb: -25 }, 'tx'), 'Your Audio tab target of -25 dBFS is used in every mode.');
  assert.equal(overrideNotice({ txAgcTargetDb: -25 }, 'rx'), '');
});

test('speech level text needs a P.56 level', () => {
  const rx = { at: '', durationMs: 1, peakDb: 0, speechDb: 0, agcGainDb: 0, outDb: 0, agcAtMax: false, clipped: 0 };
  assert.equal(speechLevelText({ ...rx, p56Db: -26.2 }), 'Speech level: -26 dBov (ITU-T P.56)');
  assert.equal(speechLevelText({ ...rx, p56Db: -90 }), '');
  assert.equal(speechLevelText(rx), '');
  assert.equal(speechLevelText(undefined), '');
});

test('saving offsets leaves 0 out and keeps every other key', () => {
  const adv = { hangMs: 600, rxLevelDb: 2, rxAgcTargetDb: -25 };
  assert.deepEqual(withOffsets(adv, { rx: 0, tx: -3 }), { hangMs: 600, txLevelDb: -3, rxAgcTargetDb: -25 });
  assert.deepEqual(withOffsets({}, { rx: 0, tx: 0 }), {});
  assert.deepEqual(withOffsets({}, { rx: 40, tx: -40 }), { rxLevelDb: 6, txLevelDb: -6 });
  assert.deepEqual(offsetsOf(adv), { rx: 2, tx: 0 });
});

test('clearing the old target removes only that key', () => {
  const adv = { rxAgcTargetDb: -25, txAgcTargetDb: -20, agcMaxDb: 12 };
  assert.deepEqual(clearOverride(adv, 'rx'), { txAgcTargetDb: -20, agcMaxDb: 12 });
  assert.deepEqual(clearOverride(adv, 'tx'), { rxAgcTargetDb: -25, agcMaxDb: 12 });
  assert.deepEqual(adv, { rxAgcTargetDb: -25, txAgcTargetDb: -20, agcMaxDb: 12 }); // not changed in place
});

test('dirty compares the offsets only', () => {
  assert.equal(offsetsDirty({ rxLevelDb: 2 }, { rx: 2, tx: 0 }), false);
  assert.equal(offsetsDirty({}, { rx: 0, tx: 0 }), false);
  assert.equal(offsetsDirty({}, { rx: 1, tx: 0 }), true);
  assert.equal(offsetsDirty({ txLevelDb: -1 }, { rx: 0, tx: 0 }), true);
});

test('the replacement text lists what the node picks by mode', () => {
  assert.equal(replacementText({ rxAgcTargetDb: -25 }, 'rx'), 'Your -25 dBFS is replaced by a level picked for each mode: -25 on BrandMeister, DMR, TGIF, YSF, NXDN, P25 and M17; -22 on ASL and EchoLink.');
  assert.equal(replacementText({ txAgcTargetDb: -20 }, 'tx'), 'Your -20 dBFS is replaced by a level picked for each mode: -25 in every mode.');
  assert.equal(replacementText({}, 'rx'), '');
});

test('the replacement text includes the offset and joins equal targets', () => {
  assert.equal(automaticText('rx', { rxLevelDb: 3 }), '-22 on BrandMeister, DMR, TGIF, YSF, NXDN, P25 and M17; -19 on ASL and EchoLink.');
  assert.equal(automaticText('rx', { rxLevelDb: -3 }), '-28 on BrandMeister, DMR, TGIF, YSF, NXDN, P25 and M17; -25 on ASL and EchoLink.');
  assert.equal(automaticText('tx', { txLevelDb: 2 }), '-23 in every mode.');
});

test('cleared targets survive storage and restore the exact value', () => {
  assert.deepEqual(parseCleared('{"rx":-25,"tx":-18.5}'), { rx: -25, tx: -18.5 });
  assert.deepEqual(parseCleared('{"rx":0,"tx":"x"}'), {});
  for (const v of [null, undefined, '', 'nope']) assert.deepEqual(parseCleared(v), {});
  assert.deepEqual(restoreOverride({ hangMs: 1 }, 'tx', -18.5), { hangMs: 1, txAgcTargetDb: -18.5 });
  assert.deepEqual(restoreOverride(clearOverride({ rxAgcTargetDb: -25 }, 'rx'), 'rx', -25), { rxAgcTargetDb: -25 });
  assert.equal(clearedText(-25), 'The Audio tab target of -25 dBFS is cleared.');
  assert.match(FIXED_LEVEL_HINT, /Audio tab/);
});

test('the linked notice shows only while linked', () => {
  assert.equal(linkedNotice('bm', 'connected', 'BrandMeister', ['TG 91']), "You're linked to BrandMeister TG 91. Level changes apply to this link at once. To try levels without an audience, disconnect or switch to the Parrot.");
  assert.match(linkedNotice('ysf', 'connecting', 'YSF', ['A', 'B']), /^You're linked to YSF A, B\./);
  assert.equal(linkedNotice('', 'connected', 'X', ['1']), '');
  assert.equal(linkedNotice('bm', 'idle', 'BrandMeister', ['91']), '');
  assert.equal(linkedNotice('bm', 'connected', 'BrandMeister', []), '');
  assert.equal(linkedNotice('echotest', 'connected', 'Parrot', ['']), '');
});

test('the Parrot is available when the node lists it as ready', () => {
  assert.equal(parrotAvailable([{ name: 'echotest', configured: true }]), true);
  assert.equal(parrotAvailable([{ name: 'echotest', configured: false }]), false);
  assert.equal(parrotAvailable([{ name: 'bm', configured: true }]), false);
  assert.equal(parrotAvailable(undefined), false);
});

test('the last transmission readout shows both levels', () => {
  const rx = { at: '', durationMs: 4000, peakDb: -6, speechDb: -30, agcGainDb: 4, outDb: -26, agcAtMax: false, clipped: 0, p56Db: -29.6, p56OutDb: -25.8 };
  assert.equal(transmissionText(rx), 'Into the node: -30 dBov · Sent to the network: -26 dBov');
  assert.equal(transmissionText({ ...rx, p56OutDb: undefined }), 'Into the node: -30 dBov');
  assert.equal(transmissionText({ ...rx, p56Db: -90 }), '');
  assert.equal(transmissionText(undefined), '');
});
