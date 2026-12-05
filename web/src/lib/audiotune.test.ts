import { test } from 'node:test';
import assert from 'node:assert/strict';
import { TUNE_STEPS, referenceHelp, blockerText, changeLines, offMicNote, rowDetail, speechSoFar, takeTitle, dbText, endedText, modesText, needsPolling, playLabel, pollMs, rowText, running, stepOf, takeLine, takesHint, takesOf, talkHeadline, introText, edgeText, hatTrialText, hatChangeLines, summaryLines, hatOutLines, appliedText } from './audiotune.ts';
import type { TuneRow, TuneStatus } from './types.ts';

const st = (o: Partial<TuneStatus> = {}): TuneStatus => ({ state: 'taking', take: 1, takesNeeded: 2, recording: false, speechSec: 0, minSpeechSec: 2, takes: [], inDb: 0, inPeakDb: 0, refAgc: true, refAnswers: 0, refComfortable: false, refNextStepDb: 3, ...o });
const row = (o: Partial<TuneRow> = {}): TuneRow => ({ codec: 'ambe', modes: ['BrandMeister', 'DMR', 'TGIF'], path: 'vocoder', available: true, agc: true, targetDb: -25, sentDb: -27.2, sentPeakDb: -8, diffDb: -2.2, codecShiftDb: 1.5, trimDb: -1.5, expectedDb: -25.7, ...o });

test('the steps are in order: volume, listen, talk, results, summary', () => {
  assert.deepEqual([...TUNE_STEPS], ['Set volume', 'Listen', 'Talk', 'Results', 'Summary']);
});

test('the step follows the state', () => {
  assert.equal(stepOf(null), 0);
  assert.equal(stepOf(st({ state: 'idle' })), 0);
  assert.equal(stepOf(st({ state: 'reference' })), 1);
  assert.equal(stepOf(st({ state: 'taking' })), 2);
  assert.equal(stepOf(st({ state: 'measuring' })), 2);
  assert.equal(stepOf(st({ state: 'results' })), 3);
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

test('takes: null is empty, lines show the level or the reason', () => {
  assert.deepEqual(takesOf(st({ takes: null })), []);
  assert.equal(takeLine({ n: 1, usable: true, message: '', p56Db: -24.4, peakDb: -6, speechSec: 4 }), 'Take 1: ✓ -24 dB');
  assert.equal(takeLine({ n: 2, usable: false, reason: 'short', message: 'Too short: I heard 0.5 seconds of speech and need 2.', p56Db: -90, peakDb: -40, speechSec: 0.5 }), 'Take 2: ✗ Too short: I heard 0.5 seconds of speech and need 2.');
});

test('take title and live speech', () => {
  assert.equal(takeTitle(st()), 'Take 1 of 2');
  assert.equal(takeTitle(st({ take: 2 })), 'Take 2 of 2');
  assert.equal(speechSoFar(st({ speechSec: 1.4 })), 'Speech so far: 1.4 s of 2 s');
  assert.equal(speechSoFar(st({ speechSec: 0 })), 'Speech so far: 0.0 s of 2 s');
  assert.equal(speechSoFar(st({ speechSec: 3.3 })), 'Speech so far: 2.0 s of 2 s');
});

test('the talk headline and hints', () => {
  assert.match(talkHeadline(st()), /Key up and talk/);
  assert.match(talkHeadline(st({ recording: true })), /Listening/);
  assert.match(talkHeadline(st({ take: 2, takes: [{ n: 1, usable: true, message: '', p56Db: -24, peakDb: -6, speechSec: 4 }] })), /talk again/);
  assert.match(talkHeadline(st({ state: 'measuring' })), /Working out/);
  const good = { n: 1, usable: true, message: '', p56Db: -24, peakDb: -6, speechSec: 4 };
  assert.equal(takesHint(st({ takes: [good] })), '1 more good take to go.');
  assert.equal(takesHint(st({ takes: [good, good] })), '');
  assert.equal(takesHint(st()), '');
});

test('the off-mic note shows only when the takes differ', () => {
  assert.equal(offMicNote(st()), '');
  assert.equal(offMicNote(st({ offMic: false, spreadDb: 2 })), '');
  assert.match(offMicNote(st({ offMic: true, spreadDb: 7.4 })), /7 dB apart.*one take may have been off-mic/);
});

test('the listen help keeps the volume at half and has one answer for all clips', () => {
  const first = referenceHelp(st());
  assert.match(first, /Keep your radio's volume at half/);
  assert.match(first, /one answer covers all the clips/);
  assert.doesNotMatch(first, /turn your radio/i);
  assert.doesNotMatch(first, /next change/);
  assert.match(referenceHelp(st({ refAnswers: 1, refNextStepDb: 1.5 })), /The next change will be about 1\.5 dB\.$/);
  assert.doesNotMatch(referenceHelp(st({ refAnswers: 1, refNextStepDb: 0 })), /next change/);
});

test('the main texts never use the technical words', () => {
  const texts = [talkHeadline(st()), talkHeadline(st({ recording: true })), takeTitle(st()), speechSoFar(st()), offMicNote(st({ offMic: true, spreadDb: 8 })), referenceHelp(st()),
    rowText(row()), rowText(row({ trimDb: 0 })), ...changeLines({ rxLevelDb: 0, txLevelDb: 0, rxAgcTargetDb: 0, txAgcTargetDb: 0 }, { rxLevelDb: 1, txLevelDb: 0, rxAgcTargetDb: 0, txAgcTargetDb: 0, levelTrimDb: { ambe: 1 } }, true, true)];
  for (const t of texts) assert.doesNotMatch(t, /dBov|dBFS|P\.56|AGC|codec/i, t);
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
  assert.equal(rowText(row()), 'You went out at -27 dB. A -1.5 dB fix brings it to -26 dB.');
  assert.equal(rowText(row({ trimDb: 0 })), 'You went out at -27 dB. Right on target.');
  assert.match(rowText(row({ agc: false })), /not automatic/);
  assert.equal(rowText(row({ available: false, note: 'Not available: the vocoder is not installed.' })), 'Not available: the vocoder is not installed.');
  assert.match(rowDetail(row()), /^AMBE: target -25 dBFS, sent at -27.2 dBov/);
  assert.equal(rowDetail(row({ available: false })), '');
  assert.equal(playLabel(row(), 'ambe'), 'Stop');
  assert.equal(playLabel(row(), undefined), 'Play');
});

test('change lines list only what changes', () => {
  const cur = { rxLevelDb: 0, txLevelDb: 0, rxAgcTargetDb: 0, txAgcTargetDb: 0 };
  assert.deepEqual(changeLines(cur, { ...cur }), []);
  assert.deepEqual(changeLines(undefined, cur), []);
  assert.deepEqual(changeLines(cur, { ...cur, txLevelDb: 1.5, levelTrimDb: { ambe: -1.5 } }), ['Network on your radio: 0 dB to +1.5 dB', 'AMBE modes fix: 0 dB to -1.5 dB']);
  assert.deepEqual(changeLines({ ...cur, levelTrimDb: { gsm: 2 } }, { ...cur }, true, false), ['EchoLink fix: +2 dB to 0 dB', 'Your fixed level for your radio on the network is cleared']);
});

test('ended and blocked texts', () => {
  assert.equal(endedText(st({ state: 'aborted', reason: 'A call came in.' })), 'A call came in.');
  assert.equal(endedText(st({ state: 'failed' })), 'The test could not finish.');
  assert.equal(endedText(st({ state: 'results' })), '');
  assert.equal(blockerText(st({ blocker: { code: 'linked', message: 'Disconnect first.' } })), 'Disconnect first.');
  assert.equal(blockerText(null), '');
});

test('the guided test of a hat: steps, words and the summary', () => {
  assert.equal(stepOf(st({ hat: true, state: 'idle' })), 0);
  assert.equal(stepOf(st({ hat: true, state: 'reference' })), 1);
  assert.equal(stepOf(st({ hat: true, state: 'taking' })), 2);
  assert.equal(stepOf(st({ hat: true, state: 'results' })), 3);
  assert.equal(stepOf(st({ hat: true, state: 'summary' })), 4);
  assert.equal(stepOf(st({ hat: true, state: 'applied' })), 4);
  assert.match(introText(true)[0], /DMR call/); assert.match(introText(true)[1], /held back/);
  assert.match(introText(false)[0], /talk twice/);
  assert.equal(edgeText({}), '');
  assert.match(edgeText({ refEdge: 'loudest' }), /Turn up your radio/);
  assert.match(edgeText({ refEdge: 'quietest' }), /Turn down your radio/);
  assert.equal(hatTrialText(undefined), '');
  assert.equal(hatTrialText({ levelerTargetDb: -35, voiceLevelDb: 0, outLevelDb: 0 }), 'Target loudness -35 dBov, Radio volume 0 dB');
  const cur = { levelerTargetDb: -38, voiceLevelDb: 0, outLevelDb: 0 };
  assert.deepEqual(hatChangeLines(cur, { ...cur, levelerTargetDb: -35 }), ['Target loudness: -38 dBov to -35 dBov']);
  assert.deepEqual(hatChangeLines(cur, { ...cur, voiceLevelDb: -4 }), ['Radio volume: 0 dB to -4 dB']);
  assert.deepEqual(hatChangeLines(cur, { ...cur, outLevelDb: 4.5 }), ['Outgoing level: 0 dB to +4.5 dB']);
  assert.deepEqual(hatChangeLines(cur, cur), []);
  assert.deepEqual(hatChangeLines(undefined, cur), []);
  assert.deepEqual(summaryLines(st({ hat: true, state: 'summary', hatCurrent: cur, hatSuggested: { ...cur, levelerTargetDb: -32, outLevelDb: 3 } })), ['Target loudness: -38 dBov to -32 dBov', 'Outgoing level: 0 dB to +3 dB']);
  const hatOut = { diffDb: 4.4, levelDb: -42.4, targetDb: -38, suggestDb: 4.5, tooFar: false, message: 'ok' };
  assert.deepEqual(hatOutLines({ hatOut, hatCurrent: cur }), ['You: -42 dBov \u00b7 Target -38', 'Outgoing level: 0 dB to +4.5 dB']);
  assert.deepEqual(hatOutLines({ hatOut: { ...hatOut, suggestDb: 0 }, hatCurrent: cur }), ['You: -42 dBov \u00b7 Target -38', 'Outgoing level: stays 0 dB']);
  assert.deepEqual(hatOutLines({}), []);
  assert.match(appliedText({ hat: true }), /next call/);
  assert.match(appliedText({ hat: true, parrot: true }), /Parrot/);
  assert.match(appliedText({}), /next transmission/);
  assert.equal(appliedText({ hat: true, undone: true }), 'Your earlier levels are back.');
  assert.match(referenceHelp(st({ hat: true, state: 'reference', refAnswers: 1, refNextStepDb: 1 })), /about 1 dB/);
});
