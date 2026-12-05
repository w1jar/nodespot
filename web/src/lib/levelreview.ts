// The level review: wording and small helpers for recording network calls, replaying them at other leveler settings and rating them by ear.
// The node records, decides and renders (internal/native/node/hatreview.go); the words live here. Pure functions, tested in levelreview.test.ts.
import type { LevelParams, RecorderStatus, ReviewCall, ReviewCounts, ReviewModeStats } from './types';

export const REVIEW_TITLE = 'Level review';
export const REC_LABEL = 'Record network calls for level review';
export const REC_HELP = "Saves the calls the leveler measures (DMR, YSF and NXDN from a network, not your own) on the node, so you can replay them at other leveler settings and rate how they sound. Off by default. A recording holds other stations' voices: it stays on this node, is never sent anywhere, and is deleted by the size cap, the retention time or the delete buttons. Recording never delays a call; if the node is too busy it skips the recording instead.";
export const REC_MAX_LABEL = 'Size cap (MB)';
export const REC_DAYS_LABEL = 'Keep for (days)';
export const REC_MAX_MIN = 10;
export const REC_MAX_MAX = 2000;
export const REC_DAYS_MIN = 1;
export const REC_DAYS_MAX = 90;
export const REVIEW_INTRO = "Replays the recorded calls through the same leveler code the node runs live, at the settings below, and shows what it would have done. Nothing here changes the live leveler. Listen to a call in your browser or on your radio, then rate it: good, too quiet or too loud.";
export const REVIEW_PRIVACY = "Each call shows who called (callsign, and ID where the mode has one) and the talkgroup, as they went out on the air. The recordings, which hold other stations' voices, stay on this node.";
export const REVIEW_EXPORT_NOTE = 'The export has the numbers, the callers and talkgroups, and your ratings: each call\'s header, the replayed result, a level curve every half second before and after leveling, and your ratings with the settings they were given at. It has no audio.';
export const REVIEW_EMPTY_OFF = 'Recording is off. Turn on "Record network calls for level review" on the Audio tab, then come back after some calls.';
export const REVIEW_EMPTY = 'No recorded calls yet. Calls from the networks are saved while recording is on.';
export const REVIEW_NO_STATE = 'This node has no place to keep recordings, so the level review is not available.';
export const REVIEW_RADIO_NOTE = 'Play on radio sends the call to your own radio through the hat, as a call from this node. It is refused while the radio is busy.';
export const REVIEW_DELETE_ALL_ASK = 'Delete every recorded call? Your ratings are kept.';
export const RATE_LABELS = { good: 'Good', quiet: 'Quiet', loud: 'Loud' } as const;
export const NOTE_MAX = 200;

/** One field of the replay settings panel. */
export interface ParamField { key: keyof LevelParams; label: string; unit: string; min: number; max: number; step: number; help: string }
export const PARAM_FIELDS: ParamField[] = [
  { key: 'targetDb', label: 'Target', unit: 'dBov', min: -60, max: -10, step: 1, help: 'The level a call is leveled to.' },
  { key: 'followDbPerSec', label: 'Follow rate', unit: 'dB/s', min: 0.5, max: 60, step: 0.5, help: 'How fast the volume moves toward the level the call asks for.' },
  { key: 'windowSec', label: 'Window', unit: 's', min: 0.5, max: 5, step: 0.5, help: 'How much of the call\'s latest speech its level is measured over (silence does not count).' },
  { key: 'limitDb', label: 'Limiter threshold', unit: 'dB', min: 1, max: 24, step: 1, help: 'How far above the call\'s own level a frame may be before it is cut at once.' },
  { key: 'limitReleaseSec', label: 'Limiter release', unit: 's', min: 0.02, max: 3, step: 0.02, help: 'How long a limiter cut takes to let go.' },
  { key: 'maxCutDb', label: 'Max cut', unit: 'dB', min: 0, max: 24, step: 1, help: 'The most the limiter cuts.' },
  { key: 'holdSpeechSec', label: 'Hold speech', unit: 's', min: 0.5, max: 3, step: 0.1, help: 'How much speech of a station not heard before is decoded before its call is let go (the silence after key-up does not count).' },
  { key: 'holdMaxSec', label: 'Hold max', unit: 's', min: 0, max: 5, step: 0.1, help: 'The longest a new station\'s speech is held, counted from its first speech frame.' },
];
export const PARAM_TOGGLES: { key: 'memoryOn'; label: string; help: string }[] = [
  { key: 'memoryOn', label: 'Station memory', help: "Starts a station heard before at its remembered level, from the levels it settled at in these recordings, oldest first." },
];

/** Whether the replay settings are the live ones. */
export function sameParams(a: LevelParams, b: LevelParams): boolean {
  return (Object.keys(a) as (keyof LevelParams)[]).every((k) => a[k] === b[k]);
}

/** The settings with one number clamped to its field's range (a blank or bad entry keeps the old value). */
export function setParam(p: LevelParams, key: keyof LevelParams, raw: string | number): LevelParams {
  const f = PARAM_FIELDS.find((x) => x.key === key);
  const n = typeof raw === 'number' ? raw : raw.trim() === '' ? NaN : Number(raw);
  if (!f || !Number.isFinite(n)) return p;
  return { ...p, [key]: Math.min(f.max, Math.max(f.min, n)) };
}

/** "N0CALL (1234567)", "N0CALL", "1234567", or "Unknown caller" when the call named none. */
export function callerText(c: Pick<ReviewCall, 'caller' | 'callerId'>): string {
  if (!c.caller) return c.callerId ? String(c.callerId) : 'Unknown caller';
  return c.callerId && String(c.callerId) !== c.caller ? `${c.caller} (${c.callerId})` : c.caller;
}
/** "TG 91", "" for none. */
export function tgText(tg: number): string { return tg > 0 ? `TG ${tg}` : ''; }

/** "4.2 s". */
export function durationText(ms: number): string { return `${(ms / 1000).toFixed(1)} s`; }

/** A level: "-38 dBov", "n/a" when the call was not decoded or had too little speech. */
export function dbovText(v: number | undefined): string { return v === undefined || !Number.isFinite(v) ? 'n/a' : `${Math.round(v * 10) / 10} dBov`; }

/** A correction: "+3 dB", "-12 dB", "0 dB". */
export function corrText(v: number): string {
  const r = Math.round(v * 10) / 10;
  return `${r > 0 ? '+' : ''}${Object.is(r, -0) ? 0 : r} dB`;
}

/** How a call began, in words: "memory", "held", "open" (the hold is off), "fallback" (the estimate) or "none". A recording of the older leveler names what decided it instead. */
export function startText(start: string | undefined): string {
  switch (start) {
    case 'memory': return 'from memory';
    case 'held': return 'held for its level';
    case 'open': return 'not held';
    case 'fallback': return 'from the estimate';
    case 'none': return 'no start';
    case 'decoded': return 'decoded audio';
    case 'median': return 'frame median';
    case 'power': return 'frame power';
    default: return start || 'none';
  }
}

/** "held 0.8 s", "" when it was not held. */
export function heldText(ms: number): string { return ms > 0 ? `held ${(ms / 1000).toFixed(1)} s` : ''; }

/** "limited 0.3 s", "" when the limiter did not cut. */
export function limitedText(ms: number | undefined): string { return ms && ms > 0 ? `limited ${(ms / 1000).toFixed(1)} s` : ''; }

/** What the leveler did to a call, in one line: "mean -6 dB, held for its level, held 0.8 s, limited 0.3 s, out -38 dBov". A recording of the older leveler shows its final correction. */
export function didText(r: { decided?: boolean; start?: string; by?: string; avgGainDb?: number; correctionDb?: number; heldMs: number; limitedMs?: number; outDbov?: number }): string {
  if (r.decided === false) return `left alone, out ${dbovText(r.outDbov)}`;
  const gain = r.avgGainDb ?? r.correctionDb;
  return [gain === undefined ? '' : `${r.avgGainDb === undefined ? '' : 'mean '}${corrText(gain)}`, startText(r.start ?? r.by), heldText(r.heldMs), limitedText(r.limitedMs), `out ${dbovText(r.outDbov)}`].filter(Boolean).join(', ');
}

/** "Mean -38.2 dBov, std 2.1 dB, -44 to -33 (12 calls)", per mode in the summary. */
export function statsText(s: ReviewModeStats): string {
  return `${s.mode.toUpperCase()}: mean ${dbovText(s.meanDbov)}, std ${(Math.round(s.stdDb * 10) / 10).toFixed(1)} dB, ${Math.round(s.minDbov)} to ${Math.round(s.maxDbov)} (${s.calls} ${s.calls === 1 ? 'call' : 'calls'})`;
}

/** "3 good, 1 quiet, 0 loud". */
export function countsText(c: ReviewCounts): string { return `${c.good} good, ${c.quiet} quiet, ${c.loud} loud`; }

/** "12.4 MB", "830 KB", "0 B". */
export function sizeText(bytes: number): string {
  if (bytes >= 1e6) return `${(bytes / 1e6).toFixed(1)} MB`;
  if (bytes >= 1e3) return `${Math.round(bytes / 1e3)} KB`;
  return `${bytes} B`;
}

/** The recorder's line: "Recording: 42 calls, 12.4 MB of 200 MB, kept 7 days", or why it is off. */
export function recorderText(r: RecorderStatus | undefined): string {
  if (!r || !r.available) return REVIEW_NO_STATE;
  const kept = `${r.calls} ${r.calls === 1 ? 'call' : 'calls'}, ${sizeText(r.bytes)} of ${r.maxMb} MB, kept ${r.days} ${r.days === 1 ? 'day' : 'days'}`;
  const skipped = r.dropped ? `; ${r.dropped} skipped when busy` : '';
  return `${r.on ? 'Recording' : 'Recording is off'}: ${kept}${skipped}`;
}

/** The empty-list text for the recorder's state. */
export function emptyText(r: RecorderStatus | undefined): string {
  if (!r || !r.available) return REVIEW_NO_STATE;
  return r.on ? REVIEW_EMPTY : REVIEW_EMPTY_OFF;
}

/** The value of a size or retention entry, clamped to its range; blank or bad keeps `old`. */
export function clampRecord(raw: string | number, min: number, max: number, old: number): number {
  const n = typeof raw === 'number' ? raw : raw.trim() === '' ? NaN : Number(raw);
  return Number.isFinite(n) ? Math.min(max, Math.max(min, Math.round(n))) : old;
}

/** The calls rated at least once, newest rating's verdict first: the verdict shown on a row. */
export function lastRating(c: Pick<ReviewCall, 'ratings'>): string {
  const r = c.ratings[c.ratings.length - 1];
  return r ? RATE_LABELS[r.verdict] ?? r.verdict : '';
}

/** A note trimmed to the length the node keeps. */
export function cleanNote(s: string): string { return s.trim().slice(0, NOTE_MAX); }
