import { test } from 'node:test';
import assert from 'node:assert/strict';
import { blockerText, changeLines, dbText, endedText, modesText, needsPolling, playLabel, pollMs, rowText, running, stepOf, takeLine, takesHint, takesOf, talkHeadline } from './audiotune.ts';
import type { TuneRow, TuneStatus } from './types.ts';

const st = (o: Partial<TuneStatus> = {}): TuneStatus => ({ state: 'taking', take: 1, maxTakes: 5, recording: false, takes: [], chosen: 0, inDb: 0, inPeakDb: 0, refAgc: true, refAnswers: 0, refComfortable: false, refNextStepDb: 3, ...o });
const row = (o: Partial<TuneRow> = {}): TuneRow => ({ codec: 'ambe', modes: ['BrandMeister', 'DMR', 'TGIF'], path: 'vocoder', available: true, agc: true, targetDb: -25, sentDb: -27.2, sentPeakDb: -8, diffDb: -2.2, codecShiftDb: 1.5, trimDb: -1.5, expectedDb: -25.7, ...o });

test('the step follows the state', () => {
  assert.equal(stepOf(null), 0);
  assert.equal(stepOf(st({ state: 'idle' })), 0);
  assert.equal(stepOf(st({ state: 'taking' })), 1);
  assert.equal(stepOf(st({ state: 'measuring' })), 1);
  assert.equal(stepOf(st({ state: 'results' })), 2);
  assert.equal(stepOf(st({ state: 'reference' })), 3);
  assert.equal(stepOf(st({ state: 'summary' })), 4);
  assert.equal(stepOf(st({ state: 'applied' })), 4);
  assert.equal(stepOf(st({ state: 'aborted' })), 0);
});

test('polling runs while a test is on, faster while it listens or plays', () => {
  assert.equal(needsPolling(null), false);
  assert.equal(needsPolling(st({ state: 'idle' })), false);
  assert.equal(needsPolling(st({ state: 'applied' })), false);
  assert.equal(needsPolling(st({ state: 'results' })), true);
  assert.equal(running(st({ state: 'aborted' })), false);
  assert.equal(pollMs(st()), 400);
  assert.equal(pollMs(st({ state: 'results' })), 1500);
  assert.equal(pollMs(st({ state: 'results', playing: 'ambe' })), 400);
});

test('takes: null is empty, lines say why to retry', () => {
  assert.deepEqual(takesOf(st({ takes: null })), []);
  assert.equal(takeLine({ n: 1, usable: true, message: '', p56Db: -24.4, peakDb: -6, speechSec: 4 }), 'Take 1: good, -24 dBov');
  assert.equal(takeLine({ n: 2, usable: false, reason: 'short', message: 'That was too short. Talk for at least 2 seconds.', p56Db: -90, peakDb: -40, speechSec: 0.5 }), 'Take 2: try again. That was too short. Talk for at least 2 seconds.');
});

test('the talk headline and hints', () => {
  assert.match(talkHeadline(st()), /Key up and talk/);
  assert.match(talkHeadline(st({ recording: true })), /Take 1: listening/);
  assert.match(talkHeadline(st({ take: 2, takes: [{ n: 1, usable: true, message: '', p56Db: -24, peakDb: -6, speechSec: 4 }] })), /Take 2: key up/);
  assert.match(talkHeadline(st({ state: 'measuring' })), /Working out/);
  const good = { n: 1, usable: true, message: '', p56Db: -24, peakDb: -6, speechSec: 4 };
  assert.equal(takesHint(st({ takes: [good] })), 'One more take to check it.');
  assert.match(takesHint(st({ takes: [good, good], varied: true })), /middle one/);
  assert.equal(takesHint(st()), '');
});

test('dB text', () => {
  assert.equal(dbText(1.5), '+1.5 dB');
  assert.equal(dbText(-3), '-3 dB');
  assert.equal(dbText(0), '0 dB');
  assert.equal(dbText(-0.04), '0 dB');
});

test('rows in words', () => {
  assert.equal(modesText(row()), 'BrandMeister, DMR and TGIF');
  assert.equal(modesText(row({ modes: ['P25'] })), 'P25');
  assert.equal(rowText(row()), 'Sent at -27 dBov. A -1.5 dB correction brings it to -26 dBov.');
  assert.equal(rowText(row({ trimDb: 0 })), 'Sent at -27 dBov. Right on target.');
  assert.match(rowText(row({ agc: false })), /not automatic/);
  assert.equal(rowText(row({ available: false, note: 'Not available: the vocoder is not installed.' })), 'Not available: the vocoder is not installed.');
  assert.equal(playLabel(row(), 'ambe'), 'Stop');
  assert.equal(playLabel(row(), undefined), 'Play');
});

test('change lines list only what changes', () => {
  const cur = { rxLevelDb: 0, txLevelDb: 0, rxAgcTargetDb: 0, txAgcTargetDb: 0 };
  assert.deepEqual(changeLines(cur, { ...cur }), []);
  assert.deepEqual(changeLines(undefined, cur), []);
  assert.deepEqual(changeLines(cur, { ...cur, txLevelDb: 1.5, levelTrimDb: { ambe: -1.5 } }), ['Network on your radio: 0 dB to +1.5 dB', 'AMBE correction: 0 dB to -1.5 dB']);
  assert.deepEqual(changeLines({ ...cur, levelTrimDb: { gsm: 2 } }, { ...cur }, true, false), ['GSM correction: +2 dB to 0 dB', 'Your Audio tab target for your radio on the network is cleared']);
});

test('ended and blocked texts', () => {
  assert.equal(endedText(st({ state: 'aborted', reason: 'A call came in.' })), 'A call came in.');
  assert.equal(endedText(st({ state: 'failed' })), 'The test could not finish.');
  assert.equal(endedText(st({ state: 'results' })), '');
  assert.equal(blockerText(st({ blocker: { code: 'linked', message: 'Disconnect first.' } })), 'Disconnect first.');
  assert.equal(blockerText(null), '');
});
