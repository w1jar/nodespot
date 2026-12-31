import { test } from 'node:test';
import assert from 'node:assert/strict';
import { GAIN_MAX, agcOnFor, gainDbText, gainFor, gainKey, sheetRows, BRIDGE_GROUPS, PASS_GROUPS, groupsLabel, hatGroups, linkedNotice, parrotAvailable, offsetOf, offsetText, offsetWord, offsetsDirty, offsetsOf, fixedLevelText, totalText, totalWithVolume, overrideTarget, radioVolumeShown, speechLevelText, targetText, transmissionDetail, transmissionText, withOffsets, levelsNow, levelSnapshot, levelsAreDefault, resetLevels, restoreLevels, signedText, tunedAtText } from './audiolevels.ts';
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

test('target text names the path, or the fixed level when it overrides', () => {
  assert.equal(targetText(lv(), 'rx'), 'Target now: -25 dBFS (vocoder)');
  assert.equal(targetText(lv({ path: 'analog', rxTargetDb: -22 }), 'rx'), 'Target now: -22 dBFS (analog)');
  assert.equal(targetText(lv({ path: 'echolink', rxTargetDb: -22 }), 'rx'), 'Target now: -22 dBFS (EchoLink)');
  assert.equal(targetText(lv({ path: 'analog' }), 'tx'), 'Target now: -25 dBFS (every mode)');
  assert.equal(targetText(lv({ rxOverride: true, rxTargetDb: -20 }), 'rx'), 'Target now: -20 dBFS (fixed in Advanced)');
  assert.equal(targetText(lv({ txOverride: true }), 'tx'), 'Target now: -25 dBFS (fixed in Advanced)');
  assert.equal(targetText(undefined, 'rx'), '');
});

test('override detection and notice', () => {
  assert.equal(overrideTarget({}, 'rx'), undefined);
  assert.equal(overrideTarget({ rxAgcTargetDb: 0 }, 'rx'), undefined);
  assert.equal(overrideTarget({ rxAgcTargetDb: -25 }, 'rx'), -25);
  assert.equal(overrideTarget({ rxAgcTargetDb: -25 }, 'tx'), undefined);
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

test('dirty compares the offsets only', () => {
  assert.equal(offsetsDirty({ rxLevelDb: 2 }, { rx: 2, tx: 0 }), false);
  assert.equal(offsetsDirty({}, { rx: 0, tx: 0 }), false);
  assert.equal(offsetsDirty({}, { rx: 1, tx: 0 }), true);
  assert.equal(offsetsDirty({ txLevelDb: -1 }, { rx: 0, tx: 0 }), true);
});

test('the fixed level text names Advanced and its value', () => {
  assert.equal(fixedLevelText({ txAgcTargetDb: -25 }, 'tx'), 'Fixed in Advanced at -25 dB');
  assert.equal(fixedLevelText({ txAgcTargetDb: -25 }, 'rx'), '');
});

test('the total of a direction is one value or a range', () => {
  assert.equal(totalText(levelsNow({}).tx), '-25 dB');
  assert.equal(totalText(levelsNow({}).rx), '-25 to -22 dB');
  assert.equal(totalText(levelsNow({ rxAgcTargetDb: -20 }).rx), '-20 dB');
  assert.equal(totalText([]), '');
});

test('the radio volume follows the total only when it lowers the audio', () => {
  assert.equal(totalWithVolume('-19 dB', -9), '-19 dB, then \u22129 dB radio volume');
  assert.equal(totalWithVolume('-19 dB', 0), '-19 dB');
  assert.equal(totalWithVolume('', -9), '');
});

test('the linked notice shows only while linked', () => {
  assert.equal(linkedNotice('bm', 'connected', 'BrandMeister', ['TG 91']), "You're linked to BrandMeister TG 91. Level changes apply to this link at once. To try levels without an audience, disconnect or switch to the Parrot.");
  assert.match(linkedNotice('ysf', 'connecting', 'YSF', ['A', 'B']), /^You're linked to YSF A, B\./);
  assert.equal(linkedNotice('', 'connected', 'X', ['1']), '');
  assert.equal(linkedNotice('bm', 'idle', 'BrandMeister', ['91']), '');
  assert.equal(linkedNotice('bm', 'connected', 'BrandMeister', []), '');
  assert.equal(linkedNotice('echotest', 'connected', 'Parrot', ['']), '');
  assert.equal(linkedNotice('echotest', 'connected', 'Parrot', ['echo']), '');
});

test('the Parrot is available when the node lists it as ready', () => {
  assert.equal(parrotAvailable([{ name: 'echotest', configured: true }]), true);
  assert.equal(parrotAvailable([{ name: 'echotest', configured: false }]), false);
  assert.equal(parrotAvailable([{ name: 'bm', configured: true }]), false);
  assert.equal(parrotAvailable(undefined), false);
});

test('the last transmission readout shows both levels', () => {
  const rx = { at: '', durationMs: 4000, peakDb: -6, speechDb: -30, agcGainDb: 4, outDb: -26, agcAtMax: false, clipped: 0, p56Db: -29.6, p56OutDb: -25.8 };
  assert.equal(transmissionText(rx), 'You went out at -26 dB');
  assert.equal(transmissionText({ ...rx, p56OutDb: undefined }), 'You came in at -30 dB');
  assert.equal(transmissionDetail(rx), 'Into the node: -30 dBov · Sent to the network: -26 dBov');
  assert.equal(transmissionDetail({ ...rx, p56OutDb: undefined }), 'Into the node: -30 dBov');
  assert.doesNotMatch(transmissionText(rx), /dBov|P\.56|AGC/);
  assert.equal(transmissionText({ ...rx, p56Db: -90, p56OutDb: undefined }), '');
  assert.equal(transmissionDetail({ ...rx, p56Db: -90 }), '');
  assert.equal(transmissionText(undefined), '');
});

test('the Parrot never gets the linked banner', () => {
  assert.equal(linkedNotice('echotest', 'connected', 'Parrot', ['Parrot']), '');
  assert.equal(linkedNotice('echotest', 'connecting', 'Parrot', ['x']), '');
  assert.notEqual(linkedNotice('bm', 'connected', 'BrandMeister', ['TG 91']), '');
});

test('levelsNow adds the target, your adjustment and the correction per group', () => {
  const n = levelsNow({ rxLevelDb: 1, txLevelDb: -2, levelTrimDb: { ambe: 2.5, codec2: -1, ulaw: 0.5 } });
  assert.deepEqual(n.rx.map((r) => r.label), ['AMBE modes', 'P25', 'M17', 'EchoLink', 'AllStarLink']);
  assert.deepEqual(n.rx[0], { label: 'AMBE modes', target: -25, adjust: 1, correction: 2.5, total: -21.5, fixed: false });
  assert.equal(n.rx[1].total, -24);
  assert.equal(n.rx[2].total, -25);
  assert.deepEqual([n.rx[3].target, n.rx[3].total], [-22, -21]);
  assert.equal(n.rx[4].total, -20.5);
  assert.deepEqual(n.tx, [{ label: 'All networks', target: -25, adjust: -2, correction: 0, total: -27, fixed: false }]);
});

test('levelsNow with nothing set is the targets, and clamps', () => {
  const n = levelsNow({});
  assert.deepEqual(n.rx.map((r) => r.total), [-25, -25, -25, -22, -22]);
  assert.equal(n.tx[0].total, -25);
  assert.equal(levelsNow({ rxLevelDb: 6, levelTrimDb: { gsm: 6 } }).rx[3].total, -10);
});

test('levelsNow shows a fixed level as the total', () => {
  const n = levelsNow({ rxAgcTargetDb: -20, txAgcTargetDb: -18, rxLevelDb: 3, levelTrimDb: { ambe: 2 } });
  assert.ok(n.rx.every((r) => r.fixed && r.total === -20 && r.adjust === 0 && r.correction === 0));
  assert.deepEqual([n.tx[0].fixed, n.tx[0].total], [true, -18]);
});

test('signedText and tunedAtText', () => {
  assert.equal(signedText(1.5), '+1.5');
  assert.equal(signedText(-2), '-2');
  assert.equal(signedText(0), '0');
  assert.equal(signedText(-0.04), '0');
  assert.equal(tunedAtText('2026-12-02T10:11:12Z'), 'Guided test applied 2026-12-02');
  assert.equal(tunedAtText(undefined), 'The guided test has not been applied yet.');
  assert.equal(tunedAtText('nonsense'), 'The guided test has not been applied yet.');
});

test('resetLevels clears the offsets, corrections and date, and keeps the AGC targets and the rest', () => {
  const adv = { rxLevelDb: 1, txLevelDb: -1, levelTrimDb: { ambe: 2 }, levelTunedAt: '2026-12-02T10:00:00Z', rxAgcTargetDb: -20, txAgcTargetDb: -22, hangMs: 400, md380: { a: 1 } };
  const r = resetLevels(adv);
  assert.deepEqual(r, { rxAgcTargetDb: -20, txAgcTargetDb: -22, hangMs: 400, md380: { a: 1 } });
  assert.equal(adv.rxLevelDb, 1);
  assert.equal(levelsAreDefault(adv), false);
  assert.equal(levelsAreDefault(r), true);
  assert.equal(levelsAreDefault({ levelTrimDb: { ambe: 0 } }), true);
});

test('levelSnapshot and restoreLevels undo a reset', () => {
  const adv = { rxLevelDb: 1, levelTrimDb: { gsm: -1 }, levelTunedAt: '2026-12-02T10:00:00Z', txAgcTargetDb: -22 };
  const snap = levelSnapshot(adv);
  assert.deepEqual(snap, { rxLevelDb: 1, levelTrimDb: { gsm: -1 }, levelTunedAt: '2026-12-02T10:00:00Z' });
  assert.deepEqual(restoreLevels(resetLevels(adv), snap), adv);
  assert.deepEqual(levelSnapshot({}), {});
  snap.levelTrimDb!.gsm = 5;
  assert.equal(adv.levelTrimDb.gsm, -1);
});

test('a row is titled by the groups of modes that are set up', () => {
  const m = (...names: string[]) => names.map((name) => ({ name, configured: true }));
  assert.equal(groupsLabel(PASS_GROUPS, m('bm', 'ysf', 'nxdn', 'echotest')), 'DMR, YSF, NXDN');
  assert.equal(groupsLabel(PASS_GROUPS, m('tgif', 'nxdn')), 'DMR, NXDN');
  assert.equal(groupsLabel(BRIDGE_GROUPS, m('allstar', 'echolink', 'p25', 'm17')), 'AllStar, EchoLink, P25, M17');
  assert.equal(groupsLabel(BRIDGE_GROUPS, [...m('echolink'), { name: 'p25', configured: false }]), 'EchoLink');
  assert.equal(groupsLabel(BRIDGE_GROUPS, m('bm', 'ysf')), '');
  assert.equal(groupsLabel(PASS_GROUPS, []), 'DMR, YSF, NXDN'); // not listed yet: nothing is hidden
  assert.equal(groupsLabel(PASS_GROUPS, undefined), 'DMR, YSF, NXDN');
  for (const h of [undefined, 'dmr', 'ysf', 'nxdn']) assert.equal(groupsLabel(hatGroups(h).bridge, undefined), 'AllStar, EchoLink, P25, M17');
  assert.equal(groupsLabel(hatGroups('p25').pass, undefined), 'P25');
  assert.equal(groupsLabel(hatGroups('p25').bridge, undefined), 'AllStar, EchoLink, M17, DMR, YSF, NXDN');
});

test('the Radio volume shows on a DMR and a P25 hat only', () => {
  assert.equal(radioVolumeShown(true, true, 'dmr'), true);
  assert.equal(radioVolumeShown(true, false, 'dmr'), false); // an analog radio, or the hat not reported yet
  assert.equal(radioVolumeShown(true, true, 'p25'), true);
  assert.equal(radioVolumeShown(true, false, 'p25'), false);
  for (const m of ['ysf', 'nxdn']) assert.equal(radioVolumeShown(true, true, m), false, m);
});

test('sheetRows: only the rows of the modes that are on', () => {
  const P = { pass: true, bridge: false }, B = { pass: false, bridge: true }, both = { pass: true, bridge: true };
  for (const m of [[], ['bm'], ['allstar'], ['dstar'], ['echotest']]) assert.deepEqual(sheetRows(false, undefined, m), B); // an analog radio: one row for all
  for (const m of ['bm', 'tgif', 'beacon', 'dmr', 'ysf', 'nxdn', 'echotest']) assert.deepEqual(sheetRows(true, 'dmr', [m]), P, m);
  for (const m of ['allstar', 'echolink', 'p25', 'm17']) assert.deepEqual(sheetRows(true, 'dmr', [m]), B, m);
  assert.deepEqual(sheetRows(true, 'p25', ['p25']), P);
  assert.deepEqual(sheetRows(true, 'p25', ['bm']), B);
  assert.deepEqual(sheetRows(true, 'dmr', ['bm', 'allstar']), both); // Split
  assert.deepEqual(sheetRows(true, 'dmr', []), both);
  assert.deepEqual(sheetRows(true, 'dstar', ['dstar']), { pass: false, bridge: false }); // a D-Star hat has no levels
  assert.deepEqual(sheetRows(true, 'dmr', ['dstar']), both); // never an empty sheet
});

test('agcOnFor: on by default, each direction has its own switch', () => {
  assert.equal(agcOnFor({}, 'rx'), true);
  assert.equal(agcOnFor({ radioAgc: false }, 'rx'), false);
  assert.equal(agcOnFor({ radioAgc: false }, 'tx'), true);
  assert.equal(agcOnFor({ modeAgc: false }, 'tx'), false);
});

test('gainFor: the fixed gain of each direction, 0 when unset', () => {
  assert.equal(gainKey('rx'), 'rxGainDb');
  assert.equal(gainKey('tx'), 'txGainDb');
  assert.equal(gainFor({}, 'rx'), 0);
  assert.equal(gainFor({ rxGainDb: 6, txGainDb: -2.5 }, 'rx'), 6);
  assert.equal(gainFor({ rxGainDb: 6, txGainDb: -2.5 }, 'tx'), -2.5);
  assert.equal(gainFor({ txGainDb: 99 }, 'tx'), GAIN_MAX);
  assert.deepEqual([6, -2.5, 0].map(gainDbText), ['+6 dB', '-2.5 dB', '0 dB']);
});
