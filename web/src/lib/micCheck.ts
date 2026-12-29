// Browser microphone tuning for push-to-talk (docs/MANUAL.md "Browser mic"): the per-browser settings, the gain applied to the
// mic samples, and the mic check (the active speech level of a few seconds of talking against a target). All pure; the capture is in
// ptt.svelte.ts.
import { clampManual } from './audioprefs.ts';
import { availability } from './ptt.ts';

/** Where the settings are kept: this browser only, as every device has its own microphone. */
export const MIC_KEY = 'nodespot-ptt-mic';
export const GAIN_MIN = -12;
export const GAIN_MAX = 12;
/** The speech level the mic check aims for, dBFS, when the node does not say: the node's own leveling target (audio/agc.go DefaultTargetDb). The real target comes from the node (GET /api/radio/input, levels.rxTargetDb). */
export const CHECK_TARGET_DB = -22;
/** With the node's leveling off: within this many dB of the target is "Good". */
export const CHECK_TOLERANCE_DB = 3;
/** With the node's leveling on: within this many dB of the target is "Good" (it lifts up to 18 dB and cuts 20, so this is comfortable). */
export const CHECK_AGC_WINDOW_DB = 12;
/** A sample at or over this (linear, full scale 1) is a clipped peak. */
export const CLIP_LEVEL = 0.98;
/** How far down the clip warning asks to go, dB. */
export const CLIP_LOWER_DB = 6;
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

export interface Verdict { kind: 'good' | 'quiet' | 'loud' | 'clip'; deltaDb: number; text: string; /** The slider position that would fix it (clamped). */ gainDb: number; /** The fix does not fit the slider. */ limited: boolean }

/** The peak of a take is clipping (a sample at full scale). */
export function clipped(blocks: Float32Array[]): boolean {
  for (const b of blocks) for (let i = 0; i < b.length; i++) if (Math.abs(b[i]) >= CLIP_LEVEL) return true;
  return false;
}

/** How the take compares with the node's leveling target. `agcOn`: the node levels each transmission, so anything within CHECK_AGC_WINDOW_DB of the target is Good, only too quiet (below the window) or clipping is a problem, and never "too loud". Off: the level is sent as is, so it is judged against the target within CHECK_TOLERANCE_DB. `gainDb` is the slider now. */
export function judge(level: number, gainDb: number, target = CHECK_TARGET_DB, agcOn = true, clip = false, clamp: (db: number) => number = clampGain): Verdict {
  const fix = (delta: number) => { const want = gainDb + delta, gain = clamp(want); return { gainDb: gain, limited: gain !== want }; };
  if (clip) return { kind: 'clip', deltaDb: -CLIP_LOWER_DB, text: `Peaks are clipping: lower by ${CLIP_LOWER_DB} dB`, ...fix(-CLIP_LOWER_DB) };
  const diff = target - level, delta = Math.round(diff);
  if (Math.abs(diff) <= (agcOn ? CHECK_AGC_WINDOW_DB : CHECK_TOLERANCE_DB) || (agcOn && diff < 0)) return { kind: 'good', deltaDb: 0, text: 'Good', gainDb, limited: false };
  return delta > 0
    ? { kind: 'quiet', deltaDb: delta, text: `Too quiet: raise by ${delta} dB`, ...fix(delta) }
    : { kind: 'loud', deltaDb: delta, text: `Too loud: lower by ${-delta} dB`, ...fix(delta) };
}

/** The verdict on a mic check's take, the same for every place that shows it; null without speech. With the level set by hand (`manual`) the node
 *  does not level the transmission, so it is judged as sent, and the fix is for the gain set by hand. */
export function takeVerdict(res: { speech: Speech | null; clip: boolean; gainDb: number } | null, target: number, agcOn: boolean, manual: boolean): Verdict | null {
  return res?.speech ? judge(res.speech.dbov, res.gainDb, target, agcOn && !manual, res.clip, manual ? clampManual : clampGain) : null;
}

/** Why the mic check cannot start now (the push-to-talk messages for no secure page, no mic API and a blocked mic), or '' when it can. */
export function checkBlocked(a: { secure: boolean; hasMedia: boolean; micDenied: boolean }): string {
  const v = availability({ enabled: true, secure: a.secure, hasMedia: a.hasMedia, micDenied: a.micDenied, listening: true, armed: true, busy: null, server: null, keyed: false });
  return v.state === 'unavailable' ? v.reason ?? '' : '';
}
