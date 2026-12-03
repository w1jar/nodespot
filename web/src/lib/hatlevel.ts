// The radio level check for a DMR radio on a hat: wording and small helpers. The node measures and judges (internal/native/node/hatlevel.go);
// the words live here. Pure functions, tested in hatlevel.test.ts.
import type { HatGain, HatGapStats, HatLevel, HatOther, HatResult, RxSummary } from './types';

export const HAT_HREF = '#/settings/station/audio-tuning';
export const HAT_PROMPT = 'Key up on the Parrot and talk for a few seconds.';
export const HAT_NOTE = "Other stations are the calls you hear from BrandMeister, TGIF and DMR+. The node can't change your level on BrandMeister, TGIF, DMR+, YSF and NXDN: it goes there as it is. ASL, EchoLink, P25 and M17 are leveled by the node anyway.";
/** Calls from other stations the node needs before it uses what it heard instead of the estimate (HatRefMinCalls in hatlevel.go). */
export const HAT_REF_MIN_CALLS = 3;
export const HAT_VOCODER_DOWN = 'The software AMBE vocoder is not answering, so the level check is paused. It tries again in a little while.';
export const HAT_TREND_TEXT: Record<string, string> = {
  hot: 'Your radio has been louder than other stations on the last few transmissions. Lower its mic gain one step.',
  quiet: 'Your radio has been quieter than other stations on the last few transmissions. Raise its mic gain one step.',
};

/** The advice for one result, in the words the owner asked for. */
export function adviceText(r: Pick<HatResult, 'verdict' | 'deltaDb'>): string {
  const n = Math.round(Math.abs(r.deltaDb));
  if (r.verdict === 'hot') return `Your radio is about ${n} dB louder than other stations. Lower its mic gain one step, then talk again.`;
  if (r.verdict === 'quiet') return `Your radio is about ${n} dB quieter than other stations. Raise its mic gain one step, then talk again.`;
  return "Your radio's level is good.";
}

/** "Other stations: -38 dBov (from 7 calls)", or, while the estimate is used, "about -38 dBov (estimated until 3 calls from other stations are heard)". */
export function otherText(hat: Pick<HatLevel, 'refDb' | 'refCalls' | 'refDefault'>): string {
  const db = Math.round(hat.refDb);
  if (hat.refDefault) return `Other stations: about ${db} dBov (estimated until ${HAT_REF_MIN_CALLS} calls from other stations are heard)`;
  return `Other stations: ${db} dBov (from ${hat.refCalls} ${hat.refCalls === 1 ? 'call' : 'calls'})`;
}

/** "You: -42 dBov · Other stations: ...". */
export function levelsText(r: Pick<HatResult, 'p56Db'>, hat: Pick<HatLevel, 'refDb' | 'refCalls' | 'refDefault'>): string {
  return `You: ${Math.round(r.p56Db)} dBov · ${otherText(hat)}`;
}

export function verdictLabel(v: string): string { return v === 'hot' ? 'Too loud' : v === 'quiet' ? 'Too quiet' : 'Good'; }

/** "-21 dBov, 4.2 s of speech". */
export function resultText(r: Pick<HatResult, 'p56Db' | 'speechSec'>): string { return `${Math.round(r.p56Db)} dBov, ${r.speechSec.toFixed(1)} s of speech`; }

/** The latest transmission was too short to judge: the node heard it (lastRx, from the DMR source) but it is newer than the newest history row. */
export function tooShort(hat: HatLevel | undefined, last: RxSummary | undefined): boolean {
  if (!hat || !last || last.source !== 'dmr') return false;
  const h = hat.history[0];
  return !h || Date.parse(last.at) > Date.parse(h.at);
}
export function shortText(hat: Pick<HatLevel, 'minSpeechSec'>): string { return `That was too short to judge. Talk for at least ${hat.minSpeechSec} seconds.`; }

export function trendText(trend: string | undefined): string { return (trend && HAT_TREND_TEXT[trend]) || ''; }

// Dismissing the dashboard hint is remembered per trend (hot or quiet) in this browser, and a new kind of trend shows it again.
const KEY = 'nodespot.hatHint.dismissed';
export function hintVisible(trend: string | undefined, dismissed: string): boolean { return !!trendText(trend) && trend !== dismissed; }
export function loadDismissed(): string { try { return localStorage.getItem(KEY) ?? ''; } catch { return ''; } }
export function saveDismissed(trend: string): void { try { localStorage.setItem(KEY, trend); } catch { /* storage may be blocked */ } }
/** A good result clears the dismissal, so the next trend is shown. */
export function nextDismissed(trend: string | undefined, dismissed: string): string { return trend ? dismissed : ''; }

// EXPERIMENT: the loudness read from the AMBE frames' gain index, with no decoding, next to the decoded P.56 level.
export const HAT_EXPERIMENT_NOTE = 'Experiment: the frame reading is free (no decoding). If the gap stays steady, it can drive a leveler.';
export const HAT_OTHERS_TITLE = 'Other stations (experiment)';

/** A signed one-decimal number: "+3.0", "-1.2", "0.0". */
export function signed(n: number): string {
  const r = Math.round(n * 10) / 10;
  return (r > 0 ? '+' : '') + (Object.is(r, -0) ? 0 : r).toFixed(1);
}

/** "frames -35 dB · gap +3.0", or "" when the call has no frame reading. */
export function framesText(r: HatGain): string {
  if (r.activePowDb === undefined || r.gapDb === undefined) return '';
  return `frames ${Math.round(r.activePowDb)} dB · gap ${signed(r.gapDb)}`;
}

/** "ID 1234567 · TG 91". */
export function otherWho(o: Pick<HatOther, 'srcId' | 'tg'>): string { return `ID ${o.srcId} · TG ${o.tg}`; }

/** "Frame reading vs P.56: gap +3.0 dB on average, ±1.0 (20 calls)", or "" with no call yet. */
export function gapSummaryText(s: HatGapStats | undefined): string {
  if (!s || s.n < 1) return '';
  const calls = `${s.n} ${s.n === 1 ? 'call' : 'calls'}`;
  if (s.n < 2) return `Frame reading vs P.56: gap ${signed(s.meanDb)} dB (${calls})`;
  return `Frame reading vs P.56: gap ${signed(s.meanDb)} dB on average, ±${(Math.round(s.sdDb * 10) / 10).toFixed(1)} (${calls})`;
}
