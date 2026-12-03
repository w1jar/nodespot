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
  return t === undefined ? '' : `Your ${t} dBFS is replaced by a level picked for each mode: ${automaticText(dir, adv)}`;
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
export const clearedText = (value: number): string => `The Audio tab target of ${value} dBFS is cleared.`;

/** The hint under a direction that nothing overrides. */
export const FIXED_LEVEL_HINT = 'To use one fixed level in every mode, set the AGC target on the Audio tab.';

/** The linked warning at the top: '' unless a mode is active and linked (connected or connecting) to at least one target. targets are the display texts. */
export function linkedNotice(active: string, state: ModeState | undefined, title: string, targets: string[]): string {
  const t = targets.map((x) => x.trim()).filter(Boolean);
  if (!active || (state !== 'connected' && state !== 'connecting') || !t.length) return '';
  return `You're linked to ${title} ${t.join(', ')}. Level changes apply to this link at once. To try levels without an audience, disconnect or switch to the Parrot.`;
}

/** The Parrot (echo test mode) can be switched to: the node lists it as ready. */
export const parrotAvailable = (modes: Pick<ModeInfo, 'name' | 'configured'>[] | undefined): boolean => !!modes?.some((m) => m.name === 'echotest' && m.configured);

/** "Into the node: -24 dBov · Sent to the network: -26 dBov" for the last transmission; '' when it has no P.56 level. The second part needs a node that reports the level after the AGC. */
export function transmissionText(rx: RxSummary | undefined | null): string {
  const ok = (v: number | undefined): v is number => v !== undefined && Number.isFinite(v) && v > -90;
  if (!ok(rx?.p56Db)) return '';
  const into = `Into the node: ${Math.round(rx.p56Db)} dBov`;
  return ok(rx?.p56OutDb) ? `${into} · Sent to the network: ${Math.round(rx.p56OutDb)} dBov` : into;
}
