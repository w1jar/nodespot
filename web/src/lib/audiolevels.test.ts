import { test } from 'node:test';
import assert from 'node:assert/strict';
import { clearOverride, offsetOf, offsetText, offsetWord, offsetsDirty, offsetsOf, overrideNotice, overrideTarget, speechLevelText, targetText, withOffsets } from './audiolevels.ts';
import type { AudioLevels } from './types.ts';

const lv = (o: Partial<AudioLevels> = {}): AudioLevels => ({ path: 'vocoder', rxTargetDb: -25, txTargetDb: -25, rxOverride: false, txOverride: false, ...o });

test('offsets are whole numbers inside -6 to 6, 0 for anything else', () => {
  assert.equal(offsetOf(3), 3);
  assert.equal(offsetOf('-2'), -2);
  assert.equal(offsetOf(2.6), 3);
  assert.equal(offsetOf(99), 6);
  assert.equal(offsetOf(-99), -6);
  for (const v of [undefined, null, NaN, 'x', '']) assert.equal(offsetOf(v), 0);
  assert.ok(Object.is(offsetOf(-0.2), 0)); // never -0
});

test('offset text and word', () => {
  assert.equal(offsetText(0), '0 dB');
  assert.equal(offsetText(2), '+2 dB');
  assert.equal(offsetText(-3), '-3 dB');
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
