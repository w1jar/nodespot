import { test } from 'node:test';
import assert from 'node:assert/strict';
import { adviceText, hintVisible, levelsText, otherText, nextDismissed, shortText, tooShort, trendText, verdictLabel, resultText, HAT_NOTE } from './hatlevel.ts';
import type { HatLevel, RxSummary } from './types.ts';

test('advice words', () => {
  assert.equal(adviceText({ verdict: 'hot', deltaDb: 7.4 }), 'Your radio is about 7 dB louder than other stations. Lower its mic gain one step, then talk again.');
  assert.equal(adviceText({ verdict: 'quiet', deltaDb: -6.6 }), 'Your radio is about 7 dB quieter than other stations. Raise its mic gain one step, then talk again.');
  assert.equal(adviceText({ verdict: 'ok', deltaDb: 1 }), "Your radio's level is good.");
});
test('labels, result text and the note', () => {
  assert.equal(verdictLabel('hot'), 'Too loud');
  assert.equal(verdictLabel('quiet'), 'Too quiet');
  assert.equal(verdictLabel('ok'), 'Good');
  assert.equal(resultText({ p56Db: -20.4, speechSec: 4.25 }), '-20 dBov, 4.3 s of speech');
  assert.match(HAT_NOTE, /BrandMeister, TGIF, DMR\+, YSF and NXDN/);
  assert.match(HAT_NOTE, /ASL, EchoLink, P25 and M17/);
});
test('trend text', () => {
  assert.match(trendText('hot'), /Lower its mic gain/);
  assert.match(trendText('quiet'), /Raise its mic gain/);
  assert.equal(trendText(''), '');
  assert.equal(trendText(undefined), '');
});
test('dismissal', () => {
  assert.equal(hintVisible('hot', ''), true);
  assert.equal(hintVisible('hot', 'hot'), false);
  assert.equal(hintVisible('quiet', 'hot'), true);
  assert.equal(hintVisible(undefined, ''), false);
  assert.equal(nextDismissed('hot', 'hot'), 'hot');
  assert.equal(nextDismissed('', 'hot'), '');
});
test('a short call is one newer than the history', () => {
  const hat = { targetDb: -38, refDb: -38, refCalls: 0, refReady: false, refDefault: true, okDb: 3, minSpeechSec: 2, history: [{ at: '2026-12-02T10:00:00Z', p56Db: -20, speechSec: 4, deltaDb: 6, verdict: 'hot' }] } as HatLevel;
  const last = (at: string, source = 'dmr') => ({ at, source } as RxSummary);
  assert.equal(tooShort(hat, last('2026-12-02T10:05:00Z')), true);
  assert.equal(tooShort(hat, last('2026-12-02T10:00:00Z')), false);
  assert.equal(tooShort(hat, last('2026-12-02T10:05:00Z', '')), false);
  assert.equal(tooShort({ ...hat, history: [] }, last('2026-12-02T10:05:00Z')), true);
  assert.equal(tooShort(undefined, last('2026-12-02T10:05:00Z')), false);
  assert.match(shortText(hat), /at least 2 seconds/);
});
test('the other stations line, estimated and learned', () => {
  const est = { refDb: -38, refCalls: 1, refDefault: true };
  assert.equal(otherText(est), 'Other stations: about -38 dBov (estimated until 3 calls from other stations are heard)');
  assert.equal(levelsText({ p56Db: -42.3 }, est), 'You: -42 dBov · Other stations: about -38 dBov (estimated until 3 calls from other stations are heard)');
  assert.equal(otherText({ refDb: -37.6, refCalls: 7, refDefault: false }), 'Other stations: -38 dBov (from 7 calls)');
  assert.equal(otherText({ refDb: -37.6, refCalls: 1, refDefault: false }), 'Other stations: -38 dBov (from 1 call)');
  assert.equal(levelsText({ p56Db: -42.3 }, { refDb: -37.6, refCalls: 4, refDefault: false }), 'You: -42 dBov · Other stations: -38 dBov (from 4 calls)');
});
test('the trend hint compares with other stations', () => {
  assert.match(trendText('hot'), /louder than other stations/);
  assert.match(trendText('quiet'), /quieter than other stations/);
});
