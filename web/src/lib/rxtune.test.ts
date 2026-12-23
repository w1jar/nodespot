import { test } from 'node:test';
import assert from 'node:assert/strict';
import { berText, chartOf, edgeText, introText, mhzText, offsetText, closeText, progressPct, progressText, resultLine, setupText, stateText } from './rxtune.ts';

test('frequency and offset text', () => {
  assert.equal(mhzText(438012500), '438.0125 MHz');
  assert.equal(mhzText(438000000), '438.0000 MHz');
  assert.equal(mhzText(438000125), '438.000125 MHz');
  assert.equal(offsetText(300), '+300 Hz');
  assert.equal(offsetText(-1250), '-1,250 Hz');
  assert.equal(offsetText(0), '0 Hz');
  assert.equal(berText(0.012), '1.2 %');
  assert.equal(berText(0.25), '25 %');
});
test('state words', () => {
  assert.equal(stateText({ state: 'opening' }), 'Opening the hat…');
  assert.equal(stateText({ state: 'listening' }), 'Key up the handheld and hold PTT until it says done.');
  assert.equal(stateText({ state: 'measuring' }), 'Measuring… keep holding PTT.');
  assert.equal(stateText({ state: 'waiting' }), 'The handheld stopped. Key up again and hold PTT to carry on.');
  assert.equal(stateText(null), '');
  assert.equal(stateText({ state: 'measuring', undecodedHz: 500 }), 'Nothing decoded at +500 Hz: too far off. Checking the handheld… keep holding PTT.');
  assert.equal(stateText({ state: 'done' }), 'Done, release PTT.');
});
test('progress and time left', () => {
  assert.equal(progressPct({ measured: 5, planned: 20 }), 25);
  assert.equal(progressPct({ measured: 5, planned: 0 }), 0);
  assert.equal(progressPct({ measured: 30, planned: 20 }), 100);
  assert.equal(progressText({ measured: 3, planned: 11, offsetHz: 200 }), '3 of 11 offsets, now at +200 Hz');
  const now = Date.parse('2026-01-01T00:00:00Z');
  assert.equal(closeText('2026-01-01T00:03:05Z', now), "Closes by itself in 4 min if you don't save");
  assert.equal(closeText('2026-01-01T00:00:40Z', now), "Closes by itself in 40 s if you don't save");
  assert.equal(closeText('2025-12-31T23:59:00Z', now), '');
  assert.equal(closeText(undefined, now), '');
});
test('result line', () => {
  assert.equal(resultLine({ offsetHz: 300, loHz: 200, hiHz: 400, bestHz: 300, bestBer: 0.01 }, -100), 'Suggested DMR offset: +300 Hz (good range +200 Hz to +400 Hz; was -100 Hz)');
});
test('chart scaling', () => {
  const c = chartOf([{ offsetHz: -2000, ber: 0, bursts: 0, deaf: true }, { offsetHz: 0, ber: 0.04, bursts: 20 }, { offsetHz: 2000, ber: 0.12, bursts: 20 }], 100, 0);
  assert.equal(c.yMaxPct, 20);
  assert.equal(c.dots.length, 3);
  assert.equal(c.dots[0].deaf, true);
  assert.equal(c.dots[0].y, c.deafY);
  assert.ok(c.dots[0].x < c.dots[1].x && c.dots[1].x < c.dots[2].x);
  assert.ok(c.dots[2].y < c.dots[1].y);
  assert.ok(c.savedX !== null && c.bestX !== null && c.bestX < c.savedX);
  assert.ok(chartOf([], 0, undefined).xTicks.length > 0);
});

test('the texts follow the hat mode', () => {
  const t = { colorCode: 3, p25Nac: 0x29 };
  assert.deepEqual(setupText({ ...t, mode: 'dmr' }), { before: 'Key a DMR handheld once on a simplex channel on', after: 'with color code 3, near the hat.' });
  assert.equal(setupText({ ...t, mode: 'ysf' }).after, 'with any DG-ID, near the hat.');
  assert.deepEqual(setupText({ ...t, mode: 'nxdn' }), { before: 'Key an NXDN handheld once on a simplex channel on', after: 'with any RAN, near the hat.' });
  assert.equal(setupText({ ...t, mode: 'p25' }).after, 'with NAC 029, near the hat.');
  assert.equal(setupText({ ...t, mode: 'p25', p25Nac: 0xf7e }).after, 'with any NAC, near the hat.');
  assert.match(introText('ysf'), /YSF receive offset automatically: key a YSF handheld/);
  assert.match(introText(undefined), /DMR receive offset/);
  assert.match(edgeText(1000), /±1,000 Hz/);
  assert.match(edgeText(undefined), /±500 Hz/);
  assert.match(resultLine({ offsetHz: 650, loHz: 500, hiHz: 800, bestHz: 600, bestBer: 0.01 }, 0, 'nxdn'), /^Suggested NXDN offset: \+650 Hz/);
});
