// The guided Audio Tune test on the Audio Tuning page. Pure functions, tested in audiotune.test.ts.
// The node runs the test (internal/native/node/audiotune.go); this file turns its status into plain words and decides what to show.
import type { TuneRow, TuneSettings, TuneStatus, TuneTake } from './types';

/** The five steps of the card: 0 set the volume, 1 talk, 2 results, 3 reference clip, 4 summary. */
export const TUNE_STEPS = ['Set volume', 'Talk', 'Results', 'Listen', 'Summary'] as const;

/** The step a status belongs to (the volume step, 0, is shown before the test starts). */
export function stepOf(st: TuneStatus | null | undefined): number {
  switch (st?.state) {
    case 'taking': case 'measuring': return 1;
    case 'results': return 2;
    case 'reference': return 3;
    case 'summary': case 'applied': return 4;
    default: return 0;
  }
}

/** Whether the page should poll: while the node records or measures, plays something, or the test is on a step that can end by itself. */
export const needsPolling = (st: TuneStatus | null | undefined): boolean =>
  !!st && ['taking', 'measuring', 'results', 'reference', 'summary'].includes(st.state);

/** Poll faster while the node listens or plays. */
export const pollMs = (st: TuneStatus | null | undefined): number =>
  st?.state === 'taking' || st?.state === 'measuring' || st?.playing ? 400 : 1500;

/** Whether a test is on (so Start is replaced by Cancel). */
export const running = (st: TuneStatus | null | undefined): boolean => !!st && ['taking', 'measuring', 'results', 'reference', 'summary'].includes(st.state);

/** The takes, never null. */
export const takesOf = (st: TuneStatus | null | undefined): TuneTake[] => st?.takes ?? [];

/** The headline of the talk step. */
export function talkHeadline(st: TuneStatus): string {
  if (st.state === 'measuring') return 'Working out your levels…';
  if (st.recording) return `Take ${st.take}: listening to you. Keep talking.`;
  const n = takesOf(st).length;
  return n === 0
    ? 'Key up and talk in your normal voice for about 5 seconds. Count to ten or read something aloud.'
    : `Take ${st.take}: key up and talk again, the same way.`;
}

/** The one-line result of a take: "Take 1: good, -24 dBov" or why to try again. */
export function takeLine(t: TuneTake): string {
  const level = Number.isFinite(t.p56Db) && t.p56Db > -90 ? `, ${Math.round(t.p56Db)} dBov` : '';
  return t.usable ? `Take ${t.n}: good${level}` : `Take ${t.n}: try again. ${t.message}`;
}

/** How many more good takes the node may still want, for the hint under the list. */
export function takesHint(st: TuneStatus): string {
  const usable = takesOf(st).filter((t) => t.usable).length;
  if (usable === 0) return '';
  if (st.varied) return 'Your takes were not alike, so the middle one is used.';
  return usable === 1 ? 'One more take to check it.' : '';
}

/** A signed dB text with one decimal only when it is needed: "+1.5 dB", "-3 dB", "0 dB". */
export function dbText(v: number, unit = 'dB'): string {
  const r = Math.round(v * 10) / 10 || 0;
  return `${r > 0 ? '+' : ''}${r} ${unit}`;
}

/** The mode names of a row: "BrandMeister, DMR and TGIF". */
export function modesText(row: TuneRow): string {
  const m = row.modes;
  return m.length < 2 ? m.join('') : `${m.slice(0, -1).join(', ')} and ${m[m.length - 1]}`;
}

/** What a result row says in words. */
export function rowText(row: TuneRow): string {
  if (!row.available) return row.note || 'Not available on this node.';
  if (!row.agc) return `Sent at ${Math.round(row.sentDb)} dBov. The level is not automatic here, so nothing is changed.`;
  const t = row.trimDb;
  if (t === 0) return `Sent at ${Math.round(row.sentDb)} dBov. Right on target.`;
  return `Sent at ${Math.round(row.sentDb)} dBov. A ${dbText(t)} correction brings it to ${Math.round(row.expectedDb)} dBov.`;
}

/** The label of a row's Play button, and the one while it plays. */
export const playLabel = (row: TuneRow, playing: string | undefined): string => (playing === row.codec ? 'Stop' : 'Play');

/** The explanation of the reference step. */
export function referenceHelp(st: TuneStatus): string {
  return st.refNextStepDb > 0
    ? `Say if it is comfortable. If not, the next change will be about ${st.refNextStepDb} dB.`
    : 'Say if it is comfortable.';
}

/** The settings that change, one per line: "Radio on the network: 0 to +1 dB". Unchanged ones are left out. */
export function changeLines(cur: TuneSettings | undefined, sug: TuneSettings | undefined, clearsRx = false, clearsTx = false): string[] {
  if (!cur || !sug) return [];
  const out: string[] = [];
  const one = (label: string, a: number, b: number) => { if (Math.abs(a - b) >= 0.05) out.push(`${label}: ${dbText(a)} to ${dbText(b)}`); };
  one('Your radio on the network', cur.rxLevelDb ?? 0, sug.rxLevelDb ?? 0);
  one('Network on your radio', cur.txLevelDb ?? 0, sug.txLevelDb ?? 0);
  const keys = [...new Set([...Object.keys(cur.levelTrimDb ?? {}), ...Object.keys(sug.levelTrimDb ?? {})])].sort();
  for (const k of keys) one(`${CODEC_NAMES[k] ?? k} correction`, cur.levelTrimDb?.[k] ?? 0, sug.levelTrimDb?.[k] ?? 0);
  if (clearsRx) out.push('Your Audio tab target for your radio on the network is cleared');
  if (clearsTx) out.push('Your Audio tab target for the network on your radio is cleared');
  return out;
}

export const CODEC_NAMES: Record<string, string> = { ambe: 'AMBE', imbe: 'IMBE', codec2: 'Codec 2', gsm: 'GSM', ulaw: 'μ-law' };

/** The reason a test ended on its own, in a sentence. */
export function endedText(st: TuneStatus): string {
  if (st.state === 'aborted') return st.reason || 'The test was stopped.';
  if (st.state === 'failed') return st.reason || 'The test could not finish.';
  return '';
}

/** The sentence for a start that cannot happen. */
export const blockerText = (st: TuneStatus | null | undefined): string => st?.blocker?.message ?? '';
