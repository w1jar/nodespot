// The Audio Tuning page (Settings, Station): one level control per direction. Pure functions, tested in audiolevels.test.ts.
// The limits match Validate in internal/native/node/config.go: -6 to 6 dB, 0 or unset is none.
import type { AudioLevels, ModeInfo, ModeState, RxSummary, StationAdvanced } from './types';

export type Direction = 'rx' | 'tx';

export const LEVEL_MIN = -6;
export const LEVEL_MAX = 6;
export const LEVEL_STEP = 0.5;

/** The two controls: the station.advanced key of each offset, the key of the old Audio tab target that overrides it, and the labels. */
export const DIRECTIONS: { dir: Direction; key: 'rxLevelDb' | 'txLevelDb'; oldKey: 'rxAgcTargetDb' | 'txAgcTargetDb'; label: string; help: string }[] = [
  { dir: 'rx', key: 'rxLevelDb', oldKey: 'rxAgcTargetDb', label: 'Your radio on the network', help: 'How loud you sound to other stations.' },
  { dir: 'tx', key: 'txLevelDb', oldKey: 'txAgcTargetDb', label: 'Network on your radio', help: 'How loud other stations sound on your radio.' },
];

/** A level offset from a saved or edited value: a multiple of 0.5 inside the limits, 0 for anything else. */
export function offsetOf(v: unknown): number {
  const n = typeof v === 'number' ? v : Number(v);
  if (!Number.isFinite(n)) return 0;
  return Math.min(LEVEL_MAX, Math.max(LEVEL_MIN, Math.round(n * 2) / 2)) || 0;
}

/** The offset as a small dB text: "0 dB", "+2 dB", "-1.5 dB". */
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
  return t === undefined ? '' :`A fixed level of ${t} dB from the Audio tab is used in every mode.`;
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

/** The AGC target of each path with no offset, dBFS: the same numbers as internal/native/node/levels.go. */
export const TARGET_VOCODER_DB = -25;
export const TARGET_ANALOG_DB = -22;
export const TARGET_ECHOLINK_DB = -22;
export const TARGET_TO_RADIO_DB = -25;

/** The modes of each radio to network path, as the user knows them. */
const VOCODER_MODES = ['BrandMeister', 'DMR', 'TGIF', 'YSF', 'NXDN', 'P25', 'M17'];
const ANALOG_MODES = ['ASL'];
const ECHOLINK_MODES = ['EchoLink'];

/** "A, B and C". */
const andList = (xs: string[]): string => (xs.length < 2 ? xs.join('') : `${xs.slice(0, -1).join(', ')} and ${xs[xs.length - 1]}`);

/** What the node picks by mode for a direction, with the saved offset: "-25 on BrandMeister, DMR, TGIF, YSF, NXDN, P25 and M17; -22 on ASL and EchoLink." Paths with the same target are joined. */
export function automaticText(dir: Direction, adv: StationAdvanced): string {
  const off = offsetOf(adv[dir === 'rx' ? 'rxLevelDb' : 'txLevelDb']);
  if (dir === 'tx') return `${TARGET_TO_RADIO_DB + off} in every mode.`;
  const groups: { v: number; names: string[] }[] = [];
  for (const [base, names] of [[TARGET_VOCODER_DB, VOCODER_MODES], [TARGET_ANALOG_DB, ANALOG_MODES], [TARGET_ECHOLINK_DB, ECHOLINK_MODES]] as [number, string[]][]) {
    const v = base + off, g = groups.find((x) => x.v === v);
    if (g) g.names.push(...names); else groups.push({ v, names: [...names] });
  }
  return groups.map((g) => `${g.v} on ${andList(g.names)}`).join('; ') + '.';
}

/** The explanation next to the override notice: what replaces the Audio tab target when it is cleared. */
export function replacementText(adv: StationAdvanced, dir: Direction): string {
  const t = overrideTarget(adv, dir);
  return t === undefined ? '' :`Your fixed ${t} dB is replaced by a level picked for each mode: ${automaticText(dir, adv)}`;
}

/** The Audio tab targets that "Use per-mode levels" cleared, kept so they can be put back. */
export type Cleared = Partial<Record<Direction, number>>;

/** The cleared targets from their stored JSON; anything unusable is left out. */
export function parseCleared(raw: string | null | undefined): Cleared {
  const out: Cleared = {};
  try {
    const o = JSON.parse(raw ?? '') as Record<string, unknown>;
    for (const d of ['rx', 'tx'] as Direction[]) { const v = o?.[d]; if (typeof v === 'number' && Number.isFinite(v) && v !== 0) out[d] = v; }
  } catch { /* nothing stored, or not JSON */ }
  return out;
}

/** adv with the old Audio tab target of a direction set back to value (the undo of clearOverride). */
export function restoreOverride(adv: StationAdvanced, dir: Direction, value: number): StationAdvanced {
  return { ...adv, [dir === 'rx' ? 'rxAgcTargetDb' : 'txAgcTargetDb']: value };
}

/** The line shown where the notice was after a clear. */
export const clearedText = (value: number): string =>`The fixed level of ${value} dB is cleared.`;

/** The hint under a direction that nothing overrides. */
export const FIXED_LEVEL_HINT ='To use one fixed level in every mode, set it on the Audio tab.';

/** The linked warning at the top: '' unless a mode is active and linked (connected or connecting) to at least one target. targets are the display texts. */
export function linkedNotice(active: string, state: ModeState | undefined, title: string, targets: string[]): string {
  const t = targets.map((x) => x.trim()).filter(Boolean);
  if (!active || active === 'echotest' || (state !== 'connected' && state !== 'connecting') || !t.length) return '';
  return `You're linked to ${title} ${t.join(', ')}. Level changes apply to this link at once. To try levels without an audience, disconnect or switch to the Parrot.`;
}

/** The Parrot (echo test mode) can be switched to: the node lists it as ready. */
export const parrotAvailable = (modes: Pick<ModeInfo, 'name' | 'configured'>[] | undefined): boolean => !!modes?.some((m) => m.name === 'echotest' && m.configured);

/** "You went out at -26 dB" for the last transmission (the level sent on), or "You came in at -24 dB" when the node does not report that; '' when it has no speech level. */
export function transmissionText(rx: RxSummary | undefined | null): string {
  const ok = (v: number | undefined): v is number => v !== undefined && Number.isFinite(v) && v > -90;
  if (ok(rx?.p56OutDb)) return `You went out at ${Math.round(rx.p56OutDb)} dB`;
  return ok(rx?.p56Db) ? `You came in at ${Math.round(rx.p56Db)} dB` : '';
}

/** The technical line for Details: "Into the node: -24 dBov · Sent to the network: -26 dBov". Needs a node that reports the level after the AGC for the second part. */
export function transmissionDetail(rx: RxSummary | undefined | null): string {
  const ok = (v: number | undefined): v is number => v !== undefined && Number.isFinite(v) && v > -90;
  if (!ok(rx?.p56Db)) return '';
  const into = `Into the node: ${Math.round(rx.p56Db)} dBov`;
  return ok(rx?.p56OutDb) ? `${into} · Sent to the network: ${Math.round(rx.p56OutDb)} dBov` : into;
}

// ---- "Your levels now" ----

/** The codec trim each group of modes uses, and what the user knows it as. */
export const LEVEL_GROUPS: { key: string; label: string; path: 'vocoder' | 'analog' | 'echolink' }[] = [
  { key: 'ambe', label: 'AMBE modes', path: 'vocoder' },
  { key: 'imbe', label: 'P25', path: 'vocoder' },
  { key: 'codec2', label: 'M17', path: 'vocoder' },
  { key: 'gsm', label: 'EchoLink', path: 'echolink' },
  { key: 'ulaw', label: 'AllStarLink', path: 'analog' },
];
const PATH_TARGET = { vocoder: TARGET_VOCODER_DB, analog: TARGET_ANALOG_DB, echolink: TARGET_ECHOLINK_DB } as const;
const clampTarget = (v: number): number => Math.min(-6, Math.max(-40, v));
const whole = (v: number): number => Math.round(v * 10) / 10 || 0;

/** One row of the box: what the node aims for, your adjustment, the correction for the codec, and the total. A fixed level from the Audio tab replaces all of them (fixed). */
export interface LevelRow { label: string; target: number; adjust: number; correction: number; total: number; fixed: boolean }
export interface LevelsNow { rx: LevelRow[]; tx: LevelRow[] }

/** The levels each direction has now, from the saved settings (the same sums as internal/native/node/levels.go). */
export function levelsNow(adv: StationAdvanced): LevelsNow {
  const fixedRx = overrideTarget(adv, 'rx'), fixedTx = overrideTarget(adv, 'tx');
  const rxAdj = offsetOf(adv.rxLevelDb), txAdj = offsetOf(adv.txLevelDb);
  const rx = LEVEL_GROUPS.map((g): LevelRow => {
    const target = PATH_TARGET[g.path], corr = whole(Number(adv.levelTrimDb?.[g.key]) || 0);
    if (fixedRx !== undefined) return { label: g.label, target, adjust: 0, correction: 0, total: clampTarget(fixedRx), fixed: true };
    return { label: g.label, target, adjust: rxAdj, correction: corr, total: whole(clampTarget(target + rxAdj + corr)), fixed: false };
  });
  const tx: LevelRow[] = [fixedTx !== undefined
    ? { label: 'All networks', target: TARGET_TO_RADIO_DB, adjust: 0, correction: 0, total: clampTarget(fixedTx), fixed: true }
    : { label: 'All networks', target: TARGET_TO_RADIO_DB, adjust: txAdj, correction: 0, total: whole(clampTarget(TARGET_TO_RADIO_DB + txAdj)), fixed: false }];
  return { rx, tx };
}

/** A signed number for a column: "+1.5", "-2", "0". */
export const signedText = (v: number): string => `${whole(v) > 0 ? '+' : ''}${whole(v)}`;

/** When the guided test was last applied: "Guided test applied 2026-12-02", or "The guided test has not been applied yet." */
export function tunedAtText(iso: string | undefined): string {
  const t = iso ? Date.parse(iso) : NaN;
  if (!Number.isFinite(t)) return 'The guided test has not been applied yet.';
  return `Guided test applied ${new Date(t).toISOString().slice(0, 10)}`;
}

/** The settings "Reset to defaults" clears, kept so they can be put back. */
export interface LevelSnapshot { rxLevelDb?: number; txLevelDb?: number; levelTrimDb?: Record<string, number>; levelTunedAt?: string }
const LEVEL_KEYS = ['rxLevelDb', 'txLevelDb', 'levelTrimDb', 'levelTunedAt'] as const;

/** The level settings of adv that are set. */
export function levelSnapshot(adv: StationAdvanced): LevelSnapshot {
  const out: Record<string, unknown> = {};
  for (const k of LEVEL_KEYS) {
    const v = adv[k];
    if (v === undefined || v === null || v === 0 || v === '') continue;
    out[k] = k === 'levelTrimDb' ? { ...(v as Record<string, number>) } : v;
  }
  return out as LevelSnapshot;
}

/** Whether nothing is adjusted: no offsets, no corrections, no test date (the AGC targets are not part of this). */
export const levelsAreDefault = (adv: StationAdvanced): boolean => {
  const s = levelSnapshot(adv);
  return !s.rxLevelDb && !s.txLevelDb && !s.levelTunedAt && !Object.values(s.levelTrimDb ?? {}).some((v) => v);
};

/** adv with the offsets, all corrections and the test date cleared. The AGC targets and everything else stay. */
export function resetLevels(adv: StationAdvanced): StationAdvanced {
  const out: StationAdvanced = { ...adv };
  for (const k of LEVEL_KEYS) delete out[k];
  return out;
}

/** adv with the snapshot put back (the undo of resetLevels). */
export function restoreLevels(adv: StationAdvanced, snap: LevelSnapshot): StationAdvanced {
  return { ...resetLevels(adv), ...snap };
}
