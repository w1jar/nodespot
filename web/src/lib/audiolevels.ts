// The Levels page (Settings, Sound): one level control per direction. Pure functions, tested in audiolevels.test.ts.
// The limits match Validate in internal/native/node/config.go: -6 to 6 dB, 0 or unset is none.
import { baseMode } from './modes.ts';
import type { AudioLevels, ModeInfo, ModeState, RxSummary, StationAdvanced } from './types';

export type Direction = 'rx' | 'tx';

export const LEVEL_MIN = -6;
export const LEVEL_MAX = 6;
export const LEVEL_STEP = 0.5;

/** The two controls: the station.advanced key of each offset, the key of the fixed level (Advanced) that overrides it, and the labels. */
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

/** The fixed level of a direction (set in Advanced) when one is set (non-zero), else undefined. */
export function overrideTarget(adv: StationAdvanced, dir: Direction): number | undefined {
  const v = Number(adv[dir === 'rx' ? 'rxAgcTargetDb' : 'txAgcTargetDb']);
  return Number.isFinite(v) && v !== 0 ? v : undefined;
}

/** "Fixed in Advanced at -25 dB" when a direction has a fixed level, or '' when it has not. */
export function fixedLevelText(adv: StationAdvanced, dir: Direction): string {
  const t = overrideTarget(adv, dir);
  return t === undefined ? '' : `Fixed in Advanced at ${t} dB`;
}

const PATH_NAMES: Record<AudioLevels['path'], string> = { vocoder: 'vocoder', analog: 'analog', echolink: 'EchoLink' };

/** "Target now: -25 dBFS (vocoder)", or the fixed level as the reason when it overrides; '' until the node has told. */
export function targetText(levels: AudioLevels | undefined, dir: Direction): string {
  if (!levels) return '';
  const v = dir === 'rx' ? levels.rxTargetDb : levels.txTargetDb;
  if (!Number.isFinite(v)) return '';
  const over = dir === 'rx' ? levels.rxOverride : levels.txOverride;
  const why = over ? 'fixed in Advanced' : dir === 'rx' ? (PATH_NAMES[levels.path] ?? levels.path) : 'every mode';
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

// ---- The levels in use now ----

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

/** One row of the box: what the node aims for, your adjustment, the correction for the codec, and the total. A fixed level (set in Advanced) replaces all of them (fixed). */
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

/** The total of a direction in one short text: "-25 dB", or "-25 to -22 dB" when the modes differ. */
export function totalText(rows: LevelRow[]): string {
  const v = rows.map((r) => r.total);
  if (!v.length) return '';
  const lo = Math.min(...v), hi = Math.max(...v);
  return lo === hi ? `${lo} dB` : `${lo} to ${hi} dB`;
}

/** The total with the hat's radio volume (dB, 0 or below) appended when it lowers the audio: "-19 dB, then \u22129 dB radio volume". */
export function totalWithVolume(total: string, volumeDb: number): string {
  return total && volumeDb < 0 ? `${total}, then \u2212${Math.abs(volumeDb)} dB radio volume` : total;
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

// ---- Which groups of modes a row covers ----

/** The modes a row of the Levels page stands for: the ones passed through as the radio sends them (DMR networks, YSF, NXDN) and the ones the node transcodes (AllStar, EchoLink, P25, M17). */
export const PASS_GROUPS: { label: string; names: string[] }[] = [
  { label: 'DMR', names: ['bm', 'tgif', 'beacon', 'dmr'] },
  { label: 'YSF', names: ['ysf'] },
  { label: 'NXDN', names: ['nxdn'] },
];
export const BRIDGE_GROUPS: { label: string; names: string[] }[] = [
  { label: 'AllStar', names: ['allstar'] },
  { label: 'EchoLink', names: ['echolink'] },
  { label: 'P25', names: ['p25'] },
  { label: 'M17', names: ['m17'] },
];
/** The two rows' groups on a hat, by hat mode. A P25 hat passes only P25 through, and the node transcodes every other mode. A D-Star hat has neither: its frames pass as they are, with no level to set. */
export const hatGroups = (hat?: string): { pass: typeof PASS_GROUPS; bridge: typeof PASS_GROUPS } =>
  hat === 'dstar' ? { pass: [], bridge: [] } : hat === 'p25' ? { pass: BRIDGE_GROUPS.filter((g) => g.label === 'P25'), bridge: [...BRIDGE_GROUPS.filter((g) => g.label !== 'P25'), ...PASS_GROUPS] } : { pass: PASS_GROUPS, bridge: BRIDGE_GROUPS };

/**
 * The rows the Dashboard's Radio levels sheet shows for the modes that are on (two in Split): the passed-through ones, the transcoded ones, or both. An analog radio has
 * one row for every mode. The Parrot plays a hat's own frames back, so it counts as passed through. A mode the hat cannot reach (D-Star), or no mode, shows both.
 */
export function sheetRows(isHat: boolean, hatMode: string | undefined, active: string[]): { pass: boolean; bridge: boolean } {
  if (!isHat) return { pass: false, bridge: true };
  if (hatMode === 'dstar') return { pass: false, bridge: false };
  const g = hatGroups(hatMode), names = active.map(baseMode);
  const on = (groups: { names: string[] }[]) => names.some((n) => groups.some((x) => x.names.includes(n)));
  const pass = on(g.pass) || names.includes('echotest'), bridge = on(g.bridge);
  return pass || bridge ? { pass, bridge } : { pass: true, bridge: true };
}

/** Whether the AGC of a direction is on (it is by default): radioAgc is radio to network, modeAgc network to radio. */
export const agcOnFor = (adv: StationAdvanced, dir: Direction): boolean => (dir === 'rx' ? adv.radioAgc : adv.modeAgc) !== false;

/** The key of the fixed gain of a direction. It works before the AGC, and with the AGC off it is what sets the level. */
export const gainKey = (dir: Direction): 'rxGainDb' | 'txGainDb' => (dir === 'rx' ? 'rxGainDb' : 'txGainDb');
/** The range of the fixed gain, dB either way (MaxStaticGainDb in internal/native/node/config.go). */
export const GAIN_MAX = 20;
/** The saved fixed gain of a direction, dB; 0 when none is stored. */
export function gainFor(adv: StationAdvanced, dir: Direction): number {
  const n = Number(adv[gainKey(dir)] ?? 0);
  return Number.isFinite(n) ? Math.min(GAIN_MAX, Math.max(-GAIN_MAX, n)) : 0;
}
/** "+6 dB", "-2.5 dB", "0 dB". */
export const gainDbText = (n: number): string => `${n > 0 ? '+' : ''}${n} dB`;
/** Under the gain slider, which takes the level slider's place while the AGC is off. */
export const GAIN_HELP: Record<Direction, string> = {
  rx: 'A fixed gain for your radio, not for your browser mic. Too much distorts.',
  tx: 'A fixed gain: loud stations stay loud and quiet ones quiet. Too much distorts.',
};

/** The Radio volume slider shows on a DMR or P25 hat, once the node reports it; not on YSF or NXDN. */
export const radioVolumeShown = (isHat: boolean, hasHatState: boolean, mode: string): boolean => isHat && hasHatState && (mode === 'dmr' || mode === 'p25');

/** The row's title, from the groups that have a mode set up: "DMR, YSF, NXDN", or less. '' when none has one. Before the node has listed its modes every group counts, so the row is not hidden by a slow load. */
export function groupsLabel(groups: { label: string; names: string[] }[], modes: Pick<ModeInfo, 'name' | 'configured'>[] | undefined): string {
  const set = !modes?.length ? null : new Set(modes.filter((m) => m.configured).map((m) => baseMode(m.name)));
  return groups.filter((g) => !set || g.names.some((n) => set.has(n))).map((g) => g.label).join(', ');
}
