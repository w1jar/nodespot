// Browser microphone tuning for push-to-talk (docs/MANUAL.md "Browser mic"): the per-browser settings, the gain applied to the
// mic samples, and the mic check (the active speech level of a few seconds of talking against a target). All pure; the capture is in
// ptt.svelte.ts.
import { availability } from './ptt.ts';

/** Where the settings are kept: this browser only, as every device has its own microphone. */
export const MIC_KEY = 'nodespot-ptt-mic';
export const GAIN_MIN = -12;
export const GAIN_MAX = 12;
/** The speech level the mic check aims for, dBov: the radio level check's target (before the node's own leveling). */
export const CHECK_TARGET_DB = -38;
/** Within this many dB of the target is "Good". */
export const CHECK_TOLERANCE_DB = 3;
export const CHECK_SECONDS = 5;
/** Less than this much speech in the take is "no speech heard". */
export const MIN_SPEECH_SEC = 0.4;

export interface MicPrefs { autoGain: boolean; gainDb: number }
export const DEFAULT_PREFS: MicPrefs = { autoGain: true, gainDb: 0 };

/** The gain limited to the slider's range, whole dB. */
export const clampGain = (db: number): number => Number.isFinite(db) ? Math.min(GAIN_MAX, Math.max(GAIN_MIN, Math.round(db))) : 0;

/** The stored text as settings; anything unusable gives the defaults. */
export function parseMicPrefs(raw: string | null | undefined): MicPrefs {
  try {
    const v = JSON.parse(raw ?? '');
    if (!v || typeof v !== 'object' || Array.isArray(v)) return { ...DEFAULT_PREFS };
    return { autoGain: typeof v.autoGain === 'boolean' ? v.autoGain : true, gainDb: typeof v.gainDb === 'number' ? clampGain(v.gainDb) : 0 };
  } catch { return { ...DEFAULT_PREFS }; }
}
export function loadMicPrefs(): MicPrefs {
  try { return parseMicPrefs(localStorage.getItem(MIC_KEY)); } catch { return { ...DEFAULT_PREFS }; }
}
export function saveMicPrefs(p: MicPrefs): void {
  try { localStorage.setItem(MIC_KEY, JSON.stringify({ autoGain: p.autoGain, gainDb: clampGain(p.gainDb) })); } catch { /* ignore */ }
}

/** "+6 dB", "-3 dB", "0 dB" (a real minus sign is not used: the text is also read aloud). */
export const gainText = (db: number): string => `${db > 0 ? '+' : ''}${db} dB`;

const KNEE = 0.8;
/** The mic gain applied in place: linear up to the knee, then a smooth limit toward 1, so a boost never clips. Unity (0 dB) leaves the samples alone. */
export function applyMicGain(x: Float32Array, db: number): Float32Array {
  if (!db) return x;
  const g = Math.pow(10, db / 20);
  for (let i = 0; i < x.length; i++) {
    const y = x[i] * g, a = Math.abs(y);
    x[i] = a <= KNEE ? y : Math.sign(y) * (KNEE + (1 - KNEE) * Math.tanh((a - KNEE) / (1 - KNEE)));
  }
  return x;
}

export interface Speech { dbov: number; activity: number; seconds: number }
const WINDOW_SEC = 0.02;
const dbOf = (ms: number) => 10 * Math.log10(ms + 1e-12);

/** The active speech level of a take: the RMS (dBov, full scale is 0) of the 20 ms windows that carry speech, with the silence between words and the noise floor gated out. A window is speech when it is 10 dB over the quiet floor (the 10th percentile of the windows), never under -55 dBov, and not more than 20 dB under the loud ones. Null when the take has under MIN_SPEECH_SEC of speech. */
export function speechLevel(blocks: Float32Array[], rate: number): Speech | null {
  const n = Math.round(rate * WINDOW_SEC);
  if (n < 1) return null;
  const ms: number[] = [];
  let sum = 0, k = 0;
  for (const b of blocks) {
    for (let i = 0; i < b.length; i++) {
      sum += b[i] * b[i];
      if (++k === n) { ms.push(sum / n); sum = 0; k = 0; }
    }
  }
  if (!ms.length) return null;
  const db = ms.map(dbOf), sorted = [...db].sort((a, b) => a - b);
  const floor = sorted[Math.floor((sorted.length - 1) * 0.1)], loud = sorted[Math.floor((sorted.length - 1) * 0.95)];
  const thr = Math.max(-55, Math.min(floor + 10, loud - 20));
  let p = 0, c = 0;
  for (let i = 0; i < ms.length; i++) if (db[i] > thr) { p += ms[i]; c++; }
  const seconds = c * WINDOW_SEC;
  if (seconds < MIN_SPEECH_SEC) return null;
  return { dbov: dbOf(p / c), activity: c / ms.length, seconds };
}

export interface Verdict { kind: 'good' | 'quiet' | 'loud'; deltaDb: number; text: string; /** The slider position that would fix it (clamped). */ gainDb: number; /** The fix does not fit the slider. */ limited: boolean }

/** How the take compares with the target: Good within the tolerance, else how many dB to raise or lower. `gainDb` is the slider now. */
export function judge(level: number, gainDb: number, target = CHECK_TARGET_DB): Verdict {
  const delta = Math.round(target - level);
  if (Math.abs(target - level) <= CHECK_TOLERANCE_DB) return { kind: 'good', deltaDb: 0, text: 'Good', gainDb, limited: false };
  const want = gainDb + delta, gain = clampGain(want);
  return delta > 0
    ? { kind: 'quiet', deltaDb: delta, text: `Too quiet: raise by ${delta} dB`, gainDb: gain, limited: gain !== want }
    : { kind: 'loud', deltaDb: delta, text: `Too loud: lower by ${-delta} dB`, gainDb: gain, limited: gain !== want };
}

/** Why the mic check cannot start now (the push-to-talk messages for no secure page, no mic API and a blocked mic), or '' when it can. */
export function checkBlocked(a: { secure: boolean; hasMedia: boolean; micDenied: boolean }): string {
  const v = availability({ enabled: true, secure: a.secure, hasMedia: a.hasMedia, micDenied: a.micDenied, listening: true, busy: null, server: null, keyed: false });
  return v.state === 'unavailable' ? v.reason ?? '' : '';
}
