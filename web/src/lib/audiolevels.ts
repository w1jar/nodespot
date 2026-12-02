// The Audio Tuning page (Settings, Station): one level control per direction. Pure functions, tested in audiolevels.test.ts.
// The limits match Validate in internal/native/node/config.go: -6 to 6 dB, 0 or unset is none.
import type { AudioLevels, RxSummary, StationAdvanced } from './types';

export type Direction = 'rx' | 'tx';

export const LEVEL_MIN = -6;
export const LEVEL_MAX = 6;
export const LEVEL_STEP = 1;

/** The two controls: the station.advanced key of each offset, the key of the old Audio tab target that overrides it, and the labels. */
export const DIRECTIONS: { dir: Direction; key: 'rxLevelDb' | 'txLevelDb'; oldKey: 'rxAgcTargetDb' | 'txAgcTargetDb'; label: string; help: string }[] = [
  { dir: 'rx', key: 'rxLevelDb', oldKey: 'rxAgcTargetDb', label: 'Your radio on the network', help: 'How loud you sound to other stations.' },
  { dir: 'tx', key: 'txLevelDb', oldKey: 'txAgcTargetDb', label: 'Network on your radio', help: 'How loud other stations sound on your radio.' },
];

/** A level offset from a saved or edited value: a whole number inside the limits, 0 for anything else. */
export function offsetOf(v: unknown): number {
  const n = typeof v === 'number' ? v : Number(v);
  if (!Number.isFinite(n)) return 0;
  return Math.min(LEVEL_MAX, Math.max(LEVEL_MIN, Math.round(n))) || 0;
}

/** The offset as a small dB text: "0 dB", "+2 dB", "-3 dB". */
export function offsetText(n: number): string {
  const v = offsetOf(n);
  return `${v > 0 ? '+' : ''}${v} dB`;
}

/** The word for the slider's position. */
export function offsetWord(n: number): 'Quieter' | 'Normal' | 'Louder' {
  const v = offsetOf(n);
  return v < 0 ? 'Quieter' : v > 0 ? 'Louder' : 'Normal';
}

/** The old Audio tab target of a direction when one is set (non-zero), else undefined. */
export function overrideTarget(adv: StationAdvanced, dir: Direction): number | undefined {
  const v = Number(adv[dir === 'rx' ? 'rxAgcTargetDb' : 'txAgcTargetDb']);
  return Number.isFinite(v) && v !== 0 ? v : undefined;
}

/** The notice shown when a direction is overridden by the Audio tab, or '' when it is not. */
export function overrideNotice(adv: StationAdvanced, dir: Direction): string {
  const t = overrideTarget(adv, dir);
  return t === undefined ? '' : `Your Audio tab target of ${t} dBFS is used in every mode.`;
}

const PATH_NAMES: Record<AudioLevels['path'], string> = { vocoder: 'vocoder', analog: 'analog', echolink: 'EchoLink' };

/** "Target now: -25 dBFS (vocoder)", or the Audio tab as the reason when it overrides; '' until the node has told. */
export function targetText(levels: AudioLevels | undefined, dir: Direction): string {
  if (!levels) return '';
  const v = dir === 'rx' ? levels.rxTargetDb : levels.txTargetDb;
  if (!Number.isFinite(v)) return '';
  const over = dir === 'rx' ? levels.rxOverride : levels.txOverride;
  const why = over ? 'set on the Audio tab' : dir === 'rx' ? (PATH_NAMES[levels.path] ?? levels.path) : 'every mode';
  return `Target now: ${v} dBFS (${why})`;
}

/** "Speech level: -26 dBov (ITU-T P.56)" for the last transmission, or '' when it has no P.56 level (an old node, or no speech). */
export function speechLevelText(rx: RxSummary | undefined | null): string {
  const v = rx?.p56Db;
  if (v === undefined || !Number.isFinite(v) || v <= -90) return '';
  return `Speech level: ${Math.round(v)} dBov (ITU-T P.56)`;
}

/** The offsets as edited, each limited and whole. */
export interface Offsets { rx: number; tx: number }
export const offsetsOf = (adv: StationAdvanced): Offsets => ({ rx: offsetOf(adv.rxLevelDb), tx: offsetOf(adv.txLevelDb) });

/** adv with the offsets set; 0 is left out (the node's default, the same thing). Everything else is carried over. */
export function withOffsets(adv: StationAdvanced, o: Offsets): StationAdvanced {
  const out: StationAdvanced = { ...adv };
  for (const d of DIRECTIONS) { const v = offsetOf(o[d.dir]); if (v === 0) delete out[d.key]; else out[d.key] = v; }
  return out;
}

/** adv without the old Audio tab target of a direction: it is saved as unset, so the node picks the target by mode. */
export function clearOverride(adv: StationAdvanced, dir: Direction): StationAdvanced {
  const out: StationAdvanced = { ...adv };
  delete out[dir === 'rx' ? 'rxAgcTargetDb' : 'txAgcTargetDb'];
  return out;
}

/** Whether the edited offsets differ from the saved ones. */
export const offsetsDirty = (saved: StationAdvanced, edited: Offsets): boolean => {
  const s = offsetsOf(saved);
  return s.rx !== edited.rx || s.tx !== edited.tx;
};
