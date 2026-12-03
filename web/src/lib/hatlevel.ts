// The radio level check for a DMR radio on a hat: wording and small helpers. The node measures and judges (internal/native/node/hatlevel.go);
// the words live here. Pure functions, tested in hatlevel.test.ts.
import type { HatLevel, HatResult, RxSummary } from './types';

export const HAT_HREF = '#/settings/station/audio-tuning';
export const HAT_PROMPT = 'Key up on the Parrot and talk for a few seconds.';
export const HAT_NOTE = "The node can't change this for BrandMeister, TGIF, DMR+, YSF and NXDN: your radio's level goes to them as it is. ASL, EchoLink, P25 and M17 are leveled by the node anyway.";
export const HAT_VOCODER_DOWN = 'The software AMBE vocoder is not answering, so the level check is paused. It tries again in a little while.';
export const HAT_TREND_TEXT: Record<string, string> = {
  hot: 'Your radio has been loud on the last few transmissions. Lower its mic gain one step.',
  quiet: 'Your radio has been quiet on the last few transmissions. Raise its mic gain one step.',
};

/** The advice for one result, in the words the owner asked for. */
export function adviceText(r: Pick<HatResult, 'verdict' | 'deltaDb'>): string {
  const n = Math.round(Math.abs(r.deltaDb));
  if (r.verdict === 'hot') return `Your radio is about ${n} dB louder than the networks expect. Lower its mic gain one step, then talk again.`;
  if (r.verdict === 'quiet') return `Your radio is about ${n} dB quieter than the networks expect. Raise its mic gain one step, then talk again.`;
  return "Your radio's level is good.";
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
