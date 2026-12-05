// The radio level check for a DMR radio on a hat: wording and small helpers. The node measures and judges (internal/native/node/hatlevel.go);
// the words live here. Pure functions, tested in hatlevel.test.ts.
import { outLevelLabel } from './mmdvm.ts';
import type { HatGain, HatGapStats, HatLevel, HatLevelError, HatOther, HatOutResult, HatOutTake, HatOutTune, HatResult, RxSummary } from './types';

export const HAT_HREF = '#/settings/station/audio';
export const HAT_PROMPT = 'Key up on the Parrot and talk for a few seconds.';
export const HAT_NOTE = "Other stations are the calls you hear from the DMR networks, YSF and NXDN. You are judged against the fixed target, not against them. On BrandMeister, TGIF, DMR+, YSF and NXDN your voice goes there as it is, unless you set an outgoing level. ASL, EchoLink, P25 and M17 are leveled by the node anyway.";
export const HAT_LEVELER_LABEL = 'Level incoming network calls';
export const HAT_LEVELER_HELP = "Evens out loud and quiet stations on BrandMeister, TGIF, DMR+, YSF and NXDN. On the hat it follows each call's level from its decoded audio and moves the volume gradually toward the same point; a single loud word is pulled down on its own; the silence before the first word is dropped, so your radio keys on the first word; new stations are held until about a second of their speech is decoded; known stations start at their remembered level at once. It cuts by up to 24 dB and raises by at most 6 dB. AllStar, EchoLink, P25 and M17 calls are leveled by the bridge's own automatic gain instead. The echo talkgroup, parrots and your own calls are skipped.";
/** Under the leveler switch when the node has no software vocoder: the leveler is off. */
export const HAT_LEVELER_NO_VOCODER = 'Needs the software vocoder.';
export const HAT_MEMORY_LABEL = "Remember each station's level";
export const HAT_MEMORY_HELP = 'A station heard before is leveled from its first frame, and holds that level for the call. What it keeps is the level measured from the decoded audio. It is kept in memory only (up to 500 stations) and forgotten at a restart.';
export const HAT_OUT_LABEL = 'Outgoing level';
export const HAT_OUT_HELP = 'Shifts your own DMR, YSF and NXDN transmissions by a fixed amount. Transcoded modes are not changed.';
export const HAT_VOCODER_DOWN = 'The software AMBE vocoder is not answering, so the level check is paused. It tries again in a little while.';
/** The status when the vocoder failed or fell behind on a call: it played at the gain it had, and nothing was remembered. */
export const HAT_LEVELER_FAILED = 'Leveler: the vocoder failed, the last call was not leveled';
/** "Leveler: the vocoder failed, the last call was not leveled (3 min ago, 1234567)". The caller is left out when unknown; `reason` is the node's wording. */
export function levelerErrorText(e: HatLevelError, ago: string): string {
  return `${HAT_LEVELER_FAILED} (${[ago, e.src].filter(Boolean).join(', ')})`;
}
export const HAT_TREND_TEXT: Record<string, string> = {
  hot: 'Your radio has been louder than the target on the last few transmissions. Lower its mic gain one step.',
  quiet: 'Your radio has been quieter than the target on the last few transmissions. Raise its mic gain one step.',
};

/** The advice for one result, in the words the owner asked for. */
export function adviceText(r: Pick<HatResult, 'verdict' | 'deltaDb'>): string {
  const n = Math.round(Math.abs(r.deltaDb));
  if (r.verdict === 'hot') return `Your radio is about ${n} dB louder than the target. Lower its mic gain one step, then talk again.`;
  if (r.verdict === 'quiet') return `Your radio is about ${n} dB quieter than the target. Raise its mic gain one step, then talk again.`;
  return "Your radio's level is good.";
}

/** "Target: -38 dBov". */
export function targetText(hat: Pick<HatLevel, 'targetDb'>): string { return `Target: ${Math.round(hat.targetDb)} dBov`; }

/** "Other stations: median -30 dBov (for comparison)", or "" before any call of another station. */
export function otherText(hat: Pick<HatLevel, 'othersDb' | 'othersCalls'>): string {
  if (!hat.othersCalls) return '';
  return `Other stations: median ${Math.round(hat.othersDb)} dBov (for comparison)`;
}

/** "You: -42 dBov · Target: -38 dBov · Other stations: median -30 dBov (for comparison)". */
export function levelsText(r: Pick<HatResult, 'p56Db'>, hat: Pick<HatLevel, 'targetDb' | 'othersDb' | 'othersCalls'>): string {
  return [`You: ${Math.round(r.p56Db)} dBov`, targetText(hat), otherText(hat)].filter(Boolean).join(' \u00b7 ');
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
export const HAT_EXPERIMENT_NOTE = 'Experiment: the frame readings are free (no decoding). The leveler never sets a level from them: it levels from the decoded audio, and only uses a frame reading to tell speech from silence.';
export const HAT_OTHERS_TITLE = 'Other stations';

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

/** "leveled +6 dB" or "leveled -12 dB (remembered)" for a call the leveler changed (the second when the correction came from the node's memory of the station), "" for one it left alone. */
export function leveledText(o: Pick<HatOther, 'levelDb' | 'fromMemory'>): string {
  const n = Math.round(o.levelDb ?? 0);
  return n === 0 ? '' : `leveled ${n > 0 ? '+' : '-'}${Math.abs(n)} dB${o.fromMemory ? ' (remembered)' : ''}`;
}

/** "12 stations remembered", "1 station remembered", "No stations remembered". */
export function memoryText(n: number | undefined): string {
  return !n ? 'No stations remembered' : `${n} ${n === 1 ? 'station' : 'stations'} remembered`;
}

/** "DMR · ID 1234567 · TG 91", "NXDN · ID 1234 · TG 10", "YSF · N0CALL" (an older node sends no mode: "ID 1234567 · TG 91"). */
export function otherWho(o: Pick<HatOther, 'srcId' | 'tg' | 'mode' | 'src'>): string {
  if (o.mode === 'ysf') return `YSF \u00b7 ${o.src ?? ''}`.trim();
  const who = `ID ${o.srcId} \u00b7 TG ${o.tg}`;
  return o.mode ? `${o.mode.toUpperCase()} \u00b7 ${who}` : who;
}

/** "Frame reading vs P.56: gap +3.0 dB on average, ±1.0 (20 calls)", or "" with no call yet. */
export function gapSummaryText(s: HatGapStats | undefined, what = 'Frame reading'): string {
  if (!s || s.n < 1) return '';
  const calls = `${s.n} ${s.n === 1 ? 'call' : 'calls'}`;
  if (s.n < 2) return `${what} vs P.56: gap ${signed(s.meanDb)} dB (${calls})`;
  return `${what} vs P.56: gap ${signed(s.meanDb)} dB on average, ±${(Math.round(s.sdDb * 10) / 10).toFixed(1)} (${calls})`;
}

/** "Median reading vs P.56: gap +3.0 dB on average, ±1.0 (20 calls)", or "" with no call that has a median. */
export function medianGapText(s: HatGapStats | undefined): string { return gapSummaryText(s, 'Median reading'); }

/** Where your own calls stand on the target scale, for the details: "Your own calls: -42 dBov on the target scale, before the outgoing level", or what is missing. */
export function ownText(hat: Pick<HatLevel, 'ownDb'>): string {
  const v = hat.ownDb;
  if (typeof v !== 'number' || !Number.isFinite(v)) return 'Your own level is worked out after three of your calls.';
  return `Your own calls: ${Math.round(v)} dBov on the target scale, before the outgoing level.`;
}

// ---- The guided test of the outgoing level ("Set my outgoing level"). The node runs it (internal/native/node/hatouttune.go); the words are here.

export const OUT_TUNE_BUTTON = 'Set my outgoing level';
export const OUT_TUNE_INTRO = "The node switches to the Parrot, which plays back what you say, so nobody on a network hears the test. Key up and talk three times, about 5 seconds each, in your normal voice. Then it works out how much to raise or lower your outgoing level, and puts your mode back when you finish.";
export const OUT_TUNE_TALK = 'Talk for about 5 seconds in your normal voice.';
export const OUT_TUNE_STEPS = ['Start', 'Talk', 'Result', 'Done'] as const;

/** Which step of OUT_TUNE_STEPS the test is on (0 when it is not running). */
export function outTuneStep(st: Pick<HatOutTune, 'state'> | null | undefined): number {
  switch (st?.state) {
    case 'running': return 1;
    case 'result': return 2;
    case 'done': return 3;
    default: return 0;
  }
}

/** "Take 2 of 3": the take the node waits for, out of the usable takes it wants now. */
export function outTakeTitle(st: Pick<HatOutTune, 'usable' | 'needed'>): string { return `Take ${Math.min(st.usable + 1, st.needed)} of ${st.needed}`; }

/** "Heard 4.2 s at -42.3 dBov." or why the take was rejected: the node's message. */
export function outTakeText(t: Pick<HatOutTake, 'message'>): string { return t.message; }

/** "You: -42 dBov \u00b7 Target -38" for the result. */
export function outResultLine(r: Pick<HatOutResult, 'levelDb'>, st: Pick<HatOutTune, 'targetDb'>): string {
  return `You: ${Math.round(r.levelDb)} dBov \u00b7 Target ${Math.round(st.targetDb)}`;
}

/** "Apply +4.5 dB" (the clamped value is what the node saves), "Apply 0 dB" at 0. */
export function outApplyText(r: Pick<HatOutResult, 'suggestDb'>): string {
  return r.suggestDb ? `Apply ${outLevelLabel(r.suggestDb)}` : 'Apply 0 dB';
}

/** "Outgoing level set to +4.5 dB." (or "Outgoing level set to 0 dB."). */
export function outAppliedText(db: number): string { return `Outgoing level set to ${db ? outLevelLabel(db) : '0 dB'}.`; }
