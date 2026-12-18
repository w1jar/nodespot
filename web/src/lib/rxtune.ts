// The receive tuner (Settings > Radio > MMDVM modem): the node retunes the hat's receive offset by itself while a
// handheld transmits, and suggests the offset with the lowest BER. Pure helpers for the panel.
import type { RXTune, RXTunePoint } from './types';

export const RXTUNE_INTRO = "Finds the hat's receive offset automatically: key a handheld once and hold PTT until it says done, about 25 seconds.";
export const RXTUNE_CONFIRM = 'The node restarts and stops its modes for a few minutes while the hat is tuned. The hat only receives, it never transmits. Start?';

/** Frequency in Hz as MHz with up to 6 decimals, at least 4 ("438.0125 MHz"). */
export function mhzText(hz: number): string {
  const s = (hz / 1e6).toFixed(6).replace(/0{1,2}$/, '');
  return `${s} MHz`;
}

/** An offset with its sign: "+300 Hz", "-1,250 Hz", "0 Hz". */
export function offsetText(hz: number): string {
  const r = Math.round(hz);
  return `${r > 0 ? '+' : ''}${r.toLocaleString('en-US')} Hz`;
}

/** BER (a fraction) as a percent: "1.2 %". */
export function berText(ber: number): string {
  const p = ber * 100;
  return `${p >= 10 ? p.toFixed(0) : p.toFixed(1)} %`;
}

/** What to tell the operator for the state; empty when there is nothing to say. */
export function stateText(t: Pick<RXTune, 'state' | 'undecodedHz'> | null | undefined): string {
  switch (t?.state) {
    case 'opening': return 'Opening the hat…';
    case 'listening': return 'Key up the handheld and hold PTT until it says done.';
    case 'measuring': return t.undecodedHz !== undefined
      ? `Nothing decoded at ${offsetText(t.undecodedHz)}: too far off. Checking the handheld… keep holding PTT.`
      : 'Measuring… keep holding PTT.';
    case 'waiting': return 'The handheld stopped. Key up again and hold PTT to carry on.';
    case 'done': return 'Done, release PTT.';
    case 'failed': return 'The tuner stopped.';
    default: return '';
  }
}

/** Progress 0..100 of the measured offsets. */
export function progressPct(t: Pick<RXTune, 'measured' | 'planned'>): number {
  return t.planned > 0 ? Math.max(0, Math.min(100, Math.round((t.measured / t.planned) * 100))) : 0;
}

/** "3 of 11 offsets, now at +200 Hz". */
export function progressText(t: Pick<RXTune, 'measured' | 'planned' | 'offsetHz'>): string {
  return `${t.measured} of ${t.planned} offsets, now at ${offsetText(t.offsetHz)}`;
}

/** "Closes by itself in 3 min if you don't save" until the RFC3339 time; empty when unset, invalid or past. */
export function closeText(until: string | undefined, nowMs: number): string {
  const end = until ? Date.parse(until) : NaN;
  if (!Number.isFinite(end)) return '';
  const s = Math.max(0, Math.round((end - nowMs) / 1000));
  if (s <= 0) return '';
  return `Closes by itself in ${s >= 60 ? `${Math.ceil(s / 60)} min` : `${s} s`} if you don't save`;
}

/** The suggestion line of the result. */
export function resultLine(r: NonNullable<RXTune['result']>, savedHz: number): string {
  return `Suggested offset: ${offsetText(r.offsetHz)} (good range ${offsetText(r.loHz)} to ${offsetText(r.hiHz)}; was ${offsetText(savedHz)})`;
}

export interface ChartDot { x: number; y: number; deaf: boolean; offsetHz: number; ber: number }
export interface Chart {
  w: number; h: number; left: number; top: number; right: number; bottom: number;
  dots: ChartDot[]; savedX: number | null; bestX: number | null;
  /** The top of the BER axis in percent. */
  yMaxPct: number; xTicks: { x: number; label: string }[]; yTicks: { y: number; label: string }[];
  /** Y of the "no decode" row. */
  deafY: number;
}

const niceMax = (p: number): number => { for (const v of [1, 2, 5, 10, 20, 50, 100]) if (p <= v) return v; return 100; };

/** Scale the points into an SVG of w by h: x is the offset in Hz, y the BER in percent, deaf points sit on a row above the plot. */
export function chartOf(points: RXTunePoint[], savedHz: number, bestHz: number | undefined, w = 480, h = 200): Chart {
  const left = 40, right = 10, top = 26, bottom = 24;
  const pw = w - left - right, ph = h - top - bottom;
  const xs = [...points.map((p) => p.offsetHz), savedHz, ...(bestHz === undefined ? [] : [bestHz])];
  let lo = Math.min(...xs), hi = Math.max(...xs);
  if (hi - lo < 1000) { const c = (hi + lo) / 2; lo = c - 500; hi = c + 500; }
  const pad = (hi - lo) * 0.05; lo -= pad; hi += pad;
  const sx = (hz: number) => left + ((hz - lo) / (hi - lo)) * pw;
  const heard = points.filter((p) => !p.deaf).map((p) => p.ber * 100);
  const yMaxPct = niceMax(heard.length ? Math.max(...heard) : 1);
  const sy = (pct: number) => top + ph - (Math.min(pct, yMaxPct) / yMaxPct) * ph;
  const deafY = 10;
  const dots = points.map((p) => ({ x: sx(p.offsetHz), y: p.deaf ? deafY : sy(p.ber * 100), deaf: !!p.deaf, offsetHz: p.offsetHz, ber: p.ber }));
  const step = [100, 200, 500, 1000, 2000, 5000].find((s) => (hi - lo) / s <= 8) ?? 10000;
  const xTicks: Chart['xTicks'] = [];
  for (let v = Math.ceil(lo / step) * step; v <= hi; v += step) xTicks.push({ x: sx(v), label: String(v) });
  const yTicks = [0, yMaxPct / 2, yMaxPct].map((v) => ({ y: sy(v), label: `${v} %` }));
  return { w, h, left, top, right, bottom, dots, savedX: sx(savedHz), bestX: bestHz === undefined ? null : sx(bestHz), yMaxPct, xTicks, yTicks, deafY };
}
