import { test } from 'node:test';
import assert from 'node:assert/strict';
import { HAT_LEVELER_FAILED, levelerErrorText, adviceText, hintVisible, leveledText, levelsText, otherText, targetText, nextDismissed, shortText, tooShort, trendText, verdictLabel, resultText, HAT_NOTE, HAT_EXPERIMENT_NOTE, framesText, gapSummaryText, medianGapText, memoryText, otherWho, signed, outTuneStep, outTakeTitle, outTakeText, outResultLine, outApplyText, outAppliedText, OUT_TUNE_STEPS, HAT_OUT_HELP, HAT_LEVELER_HELP, HAT_LEVELER_NO_VOCODER, ownText } from './hatlevel.ts';
import type { HatLevel, RxSummary } from './types.ts';

test('advice words', () => {
  assert.equal(adviceText({ verdict: 'hot', deltaDb: 7.4 }), 'Your radio is about 7 dB louder than the target. Lower its mic gain one step, then talk again.');
  assert.equal(adviceText({ verdict: 'quiet', deltaDb: -6.6 }), 'Your radio is about 7 dB quieter than the target. Raise its mic gain one step, then talk again.');
  assert.equal(adviceText({ verdict: 'ok', deltaDb: 1 }), "Your radio's level is good.");
});
test('labels, result text and the note', () => {
  assert.equal(verdictLabel('hot'), 'Too loud');
  assert.equal(verdictLabel('quiet'), 'Too quiet');
  assert.equal(verdictLabel('ok'), 'Good');
  assert.equal(resultText({ p56Db: -20.4, speechSec: 4.25 }), '-20 dBov, 4.3 s of speech');
  assert.match(HAT_NOTE, /DMR networks, YSF and NXDN/);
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
  const hat = { targetDb: -38, othersDb: 0, othersCalls: 0, levelerOn: false, okDb: 3, minSpeechSec: 2, history: [{ at: '2026-12-02T10:00:00Z', p56Db: -20, speechSec: 4, deltaDb: 6, verdict: 'hot' }] } as HatLevel;
  const last = (at: string, source = 'dmr') => ({ at, source } as RxSummary);
  assert.equal(tooShort(hat, last('2026-12-02T10:05:00Z')), true);
  assert.equal(tooShort(hat, last('2026-12-02T10:00:00Z')), false);
  assert.equal(tooShort(hat, last('2026-12-02T10:05:00Z', '')), false);
  assert.equal(tooShort({ ...hat, history: [] }, last('2026-12-02T10:05:00Z')), true);
  assert.equal(tooShort(undefined, last('2026-12-02T10:05:00Z')), false);
  assert.match(shortText(hat), /at least 2 seconds/);
});
test('the target and the other stations line', () => {
  const none = { targetDb: -38, othersDb: 0, othersCalls: 0 };
  assert.equal(targetText(none), 'Target: -38 dBov');
  assert.equal(otherText(none), '');
  assert.equal(levelsText({ p56Db: -42.3 }, none), 'You: -42 dBov \u00b7 Target: -38 dBov');
  const some = { targetDb: -38, othersDb: -30.4, othersCalls: 7 };
  assert.equal(otherText(some), 'Other stations: median -30 dBov (for comparison)');
  assert.equal(levelsText({ p56Db: -42.3 }, some), 'You: -42 dBov \u00b7 Target: -38 dBov \u00b7 Other stations: median -30 dBov (for comparison)');
});
test('what the leveler did to a call', () => {
  assert.equal(leveledText({ levelDb: 6 }), 'leveled +6 dB');
  assert.equal(leveledText({ levelDb: -11.6 }), 'leveled -12 dB');
  assert.equal(leveledText({ levelDb: 0 }), '');
  assert.equal(leveledText({ levelDb: 0.3 }), '');
  assert.equal(leveledText({}), '');
  assert.equal(leveledText({ levelDb: -10, fromMemory: true }), 'leveled -10 dB (remembered)');
  assert.equal(leveledText({ levelDb: 0, fromMemory: true }), '');
  assert.equal(leveledText({ levelDb: 6, fromMemory: false }), 'leveled +6 dB');
});
test('the trend hint compares with the target', () => {
  assert.match(trendText('hot'), /louder than the target/);
  assert.match(trendText('quiet'), /quieter than the target/);
});
test('the experiment texts', () => {
  assert.equal(signed(3), '+3.0');
  assert.equal(signed(-1.24), '-1.2');
  assert.equal(signed(-0.04), '0.0');
  assert.equal(signed(0), '0.0');
  assert.equal(framesText({ activePowDb: -35.4, gapDb: 3.04 }), 'frames -35 dB · gap +3.0');
  assert.equal(framesText({ activePowDb: -35.4, gapDb: -2.26 }), 'frames -35 dB · gap -2.3');
  assert.equal(framesText({}), '');
  assert.equal(otherWho({ srcId: 1234567, tg: 91 }), 'ID 1234567 · TG 91');
  assert.equal(otherWho({ mode: 'dmr', srcId: 1234567, tg: 91 }), 'DMR · ID 1234567 · TG 91');
  assert.equal(otherWho({ mode: 'nxdn', srcId: 1234, tg: 10 }), 'NXDN · ID 1234 · TG 10');
  assert.equal(otherWho({ mode: 'ysf', src: 'N0CALL', srcId: 0, tg: 0 }), 'YSF · N0CALL');
  assert.equal(gapSummaryText({ n: 20, meanDb: 3.04, sdDb: 0.96, minDb: 1, maxDb: 5 }), 'Frame reading vs P.56: gap +3.0 dB on average, ±1.0 (20 calls)');
  assert.equal(gapSummaryText({ n: 1, meanDb: -1.5, sdDb: 0, minDb: -1.5, maxDb: -1.5 }), 'Frame reading vs P.56: gap -1.5 dB (1 call)');
  assert.equal(gapSummaryText({ n: 0, meanDb: 0, sdDb: 0, minDb: 0, maxDb: 0 }), '');
  assert.equal(gapSummaryText(undefined), '');
  assert.equal(medianGapText({ n: 20, meanDb: -71.04, sdDb: 0.96, minDb: -73, maxDb: -69 }), 'Median reading vs P.56: gap -71.0 dB on average, ±1.0 (20 calls)');
  assert.equal(medianGapText({ n: 1, meanDb: -71.5, sdDb: 0, minDb: -71.5, maxDb: -71.5 }), 'Median reading vs P.56: gap -71.5 dB (1 call)');
  assert.equal(medianGapText({ n: 0, meanDb: 0, sdDb: 0, minDb: 0, maxDb: 0 }), '');
  assert.equal(medianGapText(undefined), '');
  assert.equal(memoryText(12), '12 stations remembered');
  assert.equal(memoryText(1), '1 station remembered');
  assert.equal(memoryText(0), 'No stations remembered');
  assert.equal(memoryText(undefined), 'No stations remembered');
  assert.match(HAT_EXPERIMENT_NOTE, /^Experiment: the frame readings are free \(no decoding\)\./);
});
test('the outgoing level test wording', () => {
  assert.equal(outTuneStep(undefined), 0);
  assert.deepEqual(['idle', 'running', 'result', 'done'].map((state) => outTuneStep({ state } as { state: 'idle' })), [0, 1, 2, 3]);
  assert.equal(outTakeTitle({ usable: 0, needed: 3 }), 'Take 1 of 3');
  assert.equal(outTakeTitle({ usable: 1, needed: 3 }), 'Take 2 of 3');
  assert.equal(outTakeTitle({ usable: 3, needed: 4 }), 'Take 4 of 4');
  assert.equal(outTakeTitle({ usable: 4, needed: 5 }), 'Take 5 of 5');
  assert.equal(outTakeText({ message: 'Too short: I heard 1.5 s of speech and need 2.' }), 'Too short: I heard 1.5 s of speech and need 2.');
  assert.equal(outResultLine({ levelDb: -42.4 }, { targetDb: -38 }), 'You: -42 dBov \u00b7 Target -38');
  assert.equal(outApplyText({ suggestDb: 4.5 }), 'Apply +4.5 dB');
  assert.equal(outApplyText({ suggestDb: -6 }), 'Apply \u22126 dB');
  assert.equal(outApplyText({ suggestDb: 0 }), 'Apply 0 dB');
  assert.equal(outAppliedText(4.5), 'Outgoing level set to +4.5 dB.');
  assert.equal(outAppliedText(0), 'Outgoing level set to 0 dB.');
  assert.deepEqual([...OUT_TUNE_STEPS], ['Start', 'Talk', 'Result', 'Done']);
  assert.equal(HAT_OUT_HELP, 'Shifts your own DMR, YSF and NXDN transmissions by a fixed amount. Transcoded modes are not changed.');
});

test('own level text for the details', () => {
  assert.equal(ownText({ ownDb: -42.4 }), 'Your own calls: -42 dBov on the target scale, before the outgoing level.');
  assert.equal(ownText({}), 'Your own level is worked out after three of your calls.');
});

test('leveler help describes the real behavior', () => {
  assert.doesNotMatch(HAT_LEVELER_HELP, /keeps adjusting/);
  assert.match(HAT_LEVELER_HELP, /follows each call's level from its decoded audio and moves the volume gradually toward the same point/);
  assert.match(HAT_LEVELER_HELP, /a single loud word is pulled down on its own/);
  assert.match(HAT_LEVELER_HELP, /new stations are held until about a second of their speech is decoded/);
  assert.match(HAT_LEVELER_HELP, /the silence before the first word is dropped/);
  assert.match(HAT_LEVELER_HELP, /leveled by the bridge's own automatic gain/);
  assert.equal(HAT_LEVELER_NO_VOCODER, 'Needs the software vocoder.');
  assert.match(HAT_LEVELER_HELP, /known stations start at their remembered level/);
  assert.match(HAT_LEVELER_HELP, /24 dB/);
  assert.match(HAT_LEVELER_HELP, /AllStar, EchoLink, P25 and M17/);
  assert.match(HAT_LEVELER_HELP, /at most 6 dB/);
  assert.doesNotMatch(HAT_LEVELER_HELP, /refines|three seconds|half a second/);
});
test('the leveler error names the last call it did not level', () => {
  assert.equal(HAT_LEVELER_FAILED, 'Leveler: the vocoder failed, the last call was not leveled');
  const e = { at: '2026-12-05T10:00:00Z', slot: 2, src: '1234567', reason: 'the vocoder did not decode its frames' };
  assert.equal(levelerErrorText(e, '3 min ago'), 'Leveler: the vocoder failed, the last call was not leveled (3 min ago, 1234567)');
  assert.equal(levelerErrorText({ ...e, src: '' }, 'just now'), 'Leveler: the vocoder failed, the last call was not leveled (just now)');
});
