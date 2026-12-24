// The guided audio test on the Levels page. Pure functions, tested in audiotune.test.ts.
// The node runs the test (internal/native/node/audiotune.go); this file turns its status into plain words and decides what to show.
import { outResultLine } from './hatlevel.ts';
import type { HatTuneSettings, TunePath, TuneRow, TuneSettings, TuneStatus, TuneTake } from './types';

/** The five steps of the card: 0 set the volume, 1 listen to the reference clip, 2 talk, 3 results, 4 summary. */
export const TUNE_STEPS = ['Set volume', 'Listen', 'Talk', 'Results', 'Summary'] as const;

/** The step a status belongs to (the volume step, 0, is shown before the test starts). A sound chip and a hat have the same steps. */
export function stepOf(st: TuneStatus | null | undefined): number {
  switch (st?.state) {
    case 'reference': return 1;
    case 'taking': case 'measuring': return 2;
    case 'results': return 3;
    case 'summary': case 'applied': return 4;
    default: return 0;
  }
}

const ON = ['taking', 'measuring', 'results', 'reference', 'summary'];

/** Whether the page should poll: while the node records or measures, plays something, or the test is on a step that can end by itself. */
export const needsPolling = (st: TuneStatus | null | undefined): boolean => !!st && ON.includes(st.state);

/** Poll faster while the node listens or plays. */
export const pollMs = (st: TuneStatus | null | undefined): number =>
  st?.state === 'taking' || st?.state === 'measuring' || st?.playing ? 400 : 1500;

/** Whether a test is on (so Start is replaced by Cancel). */
export const running = (st: TuneStatus | null | undefined): boolean => !!st && ON.includes(st.state);

/** The takes, never null. */
export const takesOf = (st: TuneStatus | null | undefined): TuneTake[] => st?.takes ?? [];

/** "Take 1 of 2". */
export const takeTitle = (st: TuneStatus): string => `Take ${Math.max(1, st.take)} of ${st.takesNeeded || 2}`;

/** "Speech so far: 1.4 s of 2 s": the live count while the radio is keyed. */
export function speechSoFar(st: TuneStatus): string {
  const need = st.minSpeechSec || 2, so = Math.min(Math.max(st.speechSec || 0, 0), need);
  return `Speech so far: ${so.toFixed(1)} s of ${Math.round(need * 10) / 10} s`;
}

/** The headline of the talk step. */
export function talkHeadline(st: TuneStatus): string {
  if (st.state === 'measuring') return 'Working out your levels…';
  if (st.recording) return 'Listening. Keep talking.';
  return takesOf(st).length === 0
    ? 'Key up and talk in your normal voice. Count to ten or read something aloud.'
    : 'Key up and talk again, the same way.';
}

/** One line of the take list: "Take 1: ✓ -24 dB" or "Take 2: ✗ Too short: I heard 0.9 seconds of speech and need 2." */
export function takeLine(t: TuneTake): string {
  if (!t.usable) return `Take ${t.n}: ✗ ${t.message}`;
  const level = Number.isFinite(t.p56Db) && t.p56Db > -90 ? ` ${Math.round(t.p56Db)} dB` : '';
  return `Take ${t.n}: ✓${level}`;
}

/** The hint under the take list. */
export function takesHint(st: TuneStatus): string {
  const need = st.takesNeeded || 2, usable = takesOf(st).filter((t) => t.usable).length;
  if (usable === 0 || usable >= need) return '';
  return `${need - usable} more good take to go.`;
}

/** The note when the two takes differ a lot ('' when they are close). */
export function offMicNote(st: TuneStatus): string {
  if (!st.offMic) return '';
  const d = Math.round(st.spreadDb ?? 0);
  return `Your two takes were ${d} dB apart, so one take may have been off-mic. You can talk again, or continue with the average.`;
}

/** A signed dB text with one decimal only when it is needed: "+1.5 dB", "-3 dB", "0 dB". */
export function dbText(v: number, unit = 'dB'): string {
  const r = Math.round(v * 10) / 10 || 0;
  return `${r > 0 ? '+' : ''}${r} ${unit}`;
}

/** "A, B and C". */
const andList = (m: string[]): string => (m.length < 2 ? m.join('') : `${m.slice(0, -1).join(', ')} and ${m[m.length - 1]}`);

/** The mode names of a row: "BrandMeister, DMR and TGIF". */
export const modesText = (row: Pick<TuneRow, 'modes'> | TunePath): string => andList(row.modes);

/** What a result row says in words. */
export function rowText(row: TuneRow): string {
  if (!row.available) return row.note || 'Not available on this node.';
  if (!row.agc) return `You went out at ${Math.round(row.sentDb)} dB. The level is not automatic here, so nothing is changed.`;
  const t = row.trimDb;
  if (t === 0) return `You went out at ${Math.round(row.sentDb)} dB. Right on target.`;
  return `You went out at ${Math.round(row.sentDb)} dB. A ${dbText(t)} fix brings it to ${Math.round(row.expectedDb)} dB.`;
}

/** The technical line of a row, for Details. */
export function rowDetail(row: TuneRow): string {
  if (!row.available) return '';
  const pk = Number.isFinite(row.sentPeakDb) ? `, peak ${Math.round(row.sentPeakDb)} dBov` : '';
  return `${row.codec.toUpperCase()}: target ${Math.round(row.targetDb)} dBFS, sent at ${Math.round(row.sentDb * 10) / 10} dBov${pk}, the codec shifts it ${dbText(row.codecShiftDb)}, correction ${dbText(row.trimDb)}.`;
}

/** The label of a row's Play button, and the one while it plays. */
export const playLabel = (row: Pick<TuneRow, 'codec'>, playing: string | undefined): string => (playing === row.codec ? 'Stop' : 'Play');

/** The first step's text: what the test does, then the volume. */
export function introText(hat: boolean): [string, string] {
  return hat
    ? ['This takes a few minutes. The node plays a sample voice on your radio as a DMR call and you say how loud it sounds, then you talk a few times, and the node sets the leveler\'s target loudness, the Radio volume and your outgoing level.',
      'First, turn your radio\'s volume to about half. While the sample plays, network calls on that slot are held back. When you talk, the node is on the Parrot, so nothing you say is passed on to a network.']
    : ['This takes a few minutes. You listen to a sample voice, then talk twice, and the node sets your levels.',
      'First, turn your handheld\'s volume to about half. While the test runs, nothing you say is passed on to a network.'];
}

/** The note when the last answer could not move the setting ('' otherwise). */
export function edgeText(st: Pick<TuneStatus, 'refEdge'>): string {
  if (st.refEdge === 'loudest') return 'This is as loud as the node makes it. Turn up your radio\'s own volume a little.';
  if (st.refEdge === 'quietest') return 'This is as quiet as the node makes it. Turn down your radio\'s own volume a little.';
  return '';
}

/** The Results step of a hat: the level the takes came to and the outgoing level the test would set, then the node's advice. */
export function hatOutLines(st: Pick<TuneStatus, 'hatOut' | 'hatCurrent'>): string[] {
  const r = st.hatOut;
  if (!r) return [];
  const out = [outResultLine(r)];
  const cur = st.hatCurrent?.outLevelDb ?? 0;
  out.push(r.suggestDb === cur ? `Outgoing level: stays ${dbText(cur)}` : `Outgoing level: ${dbText(cur)} to ${dbText(r.suggestDb)}`);
  return out;
}

/** What the hat's sample plays at now: "Target loudness -35 dBov, Radio volume 0 dB". */
export function hatTrialText(s: HatTuneSettings | undefined): string {
  if (!s) return '';
  return `Target loudness ${s.levelerTargetDb} dBov, Radio volume ${dbText(s.voiceLevelDb)}`;
}

/** The hat settings that change, one per line: "Target loudness: -38 dBov to -35 dBov". Unchanged ones are left out. */
export function hatChangeLines(cur: HatTuneSettings | undefined, sug: HatTuneSettings | undefined): string[] {
  if (!cur || !sug) return [];
  const out: string[] = [];
  if (cur.levelerTargetDb !== sug.levelerTargetDb) out.push(`Target loudness: ${cur.levelerTargetDb} dBov to ${sug.levelerTargetDb} dBov`);
  if (cur.voiceLevelDb !== sug.voiceLevelDb) out.push(`Radio volume: ${dbText(cur.voiceLevelDb)} to ${dbText(sug.voiceLevelDb)}`);
  if ((cur.outLevelDb ?? 0) !== (sug.outLevelDb ?? 0)) out.push(`Outgoing level: ${dbText(cur.outLevelDb ?? 0)} to ${dbText(sug.outLevelDb ?? 0)}`);
  return out;
}

/** The lines of the summary for either kind. */
export const summaryLines = (st: TuneStatus): string[] =>
  st.hat ? hatChangeLines(st.hatCurrent, st.hatSuggested) : changeLines(st.current, st.suggested, st.clearsRxOverride, st.clearsTxOverride);

/** The line after Apply (or Undo). */
export function appliedText(st: Pick<TuneStatus, 'hat' | 'undone' | 'parrot'>): string {
  if (st.undone) return 'Your earlier levels are back.';
  if (!st.hat) return 'Applied. The new levels are used from the next transmission.';
  return `Applied. The new levels are used from the next call.${st.parrot ? ' Talk on the Parrot to hear your new outgoing level, then press Done to go back to your mode.' : ''}`;
}

/** The explanation of the listen step. */
export function referenceHelp(st: TuneStatus): string {
  if (st.hat) {
    const h = 'Keep your radio\'s volume at half. Play the sample and say how loud it sounds. Too loud or too quiet changes the level a step and plays it again, until it sounds comfortable.';
    return st.refAnswers > 0 && st.refNextStepDb > 0 ? `${h} The next change will be about ${st.refNextStepDb} dB.` : h;
  }
  const base = 'Keep your radio\'s volume at half. Play a clip and say how loud it sounds: one answer covers all the clips. Too loud or too quiet changes the level a step; play it again until it sounds comfortable.';
  return st.refAnswers > 0 && st.refNextStepDb > 0 ? `${base} The next change will be about ${st.refNextStepDb} dB.` : base;
}

/** The names the user knows each codec setting by. */
export const GROUP_NAMES: Record<string, string> = { ambe: 'AMBE modes', imbe: 'P25', codec2: 'M17', gsm: 'EchoLink', ulaw: 'AllStarLink' };

/** The settings that change, one per line: "Your radio on the network: 0 dB to +1 dB". Unchanged ones are left out. */
export function changeLines(cur: TuneSettings | undefined, sug: TuneSettings | undefined, clearsRx = false, clearsTx = false): string[] {
  if (!cur || !sug) return [];
  const out: string[] = [];
  const one = (label: string, a: number, b: number) => { if (Math.abs(a - b) >= 0.05) out.push(`${label}: ${dbText(a)} to ${dbText(b)}`); };
  one('Your radio on the network', cur.rxLevelDb ?? 0, sug.rxLevelDb ?? 0);
  one('Network on your radio', cur.txLevelDb ?? 0, sug.txLevelDb ?? 0);
  const keys = [...new Set([...Object.keys(cur.levelTrimDb ?? {}), ...Object.keys(sug.levelTrimDb ?? {})])].sort();
  for (const k of keys) one(`${GROUP_NAMES[k] ?? k} fix`, cur.levelTrimDb?.[k] ?? 0, sug.levelTrimDb?.[k] ?? 0);
  if (clearsRx) out.push('Your fixed level for your radio on the network is cleared');
  if (clearsTx) out.push('Your fixed level for the network on your radio is cleared');
  return out;
}

/** The reason a test ended on its own, in a sentence. */
export function endedText(st: TuneStatus): string {
  if (st.state === 'aborted') return st.reason || 'The test was stopped.';
  if (st.state === 'failed') return st.reason || 'The test could not finish.';
  return '';
}

/** The sentence for a start that cannot happen. */
export const blockerText = (st: TuneStatus | null | undefined): string => st?.blocker?.message ?? '';
