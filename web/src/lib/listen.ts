// Pure helpers for Listen (hear the node's audio in this browser). The wire
// format is in docs/API.md: the WebSocket carries binary messages of a type
// byte (1), a slot byte (0, 1 or 2) and 160 little-endian int16 samples, 20 ms
// of 8 kHz mono audio; or type 7 and 960 samples, 20 ms at 48 kHz, for audio
// that came that way (an AllStar call with Opus).

export const RATE = 8000;
export const FRAME = 160;
export const TYPE_RX = 1;
export const WIDE_RATE = 48000;
export const WIDE_FRAME = 960;
export const TYPE_RX_WIDE = 7;

export interface Loc { protocol: string; host: string }

/** The WebSocket URL for a one-time ticket. With `hd` it asks for 48 kHz audio too; without, everything comes at 8 kHz. */
export function listenURL(loc: Loc, ticket: string, hd: boolean): string {
  return `${loc.protocol === 'https:' ? 'wss:' : 'ws:'}//${loc.host}/api/audio/listen?ticket=${encodeURIComponent(ticket)}${hd ? `&rate=${WIDE_RATE}` : ''}`;
}

export interface Frame { slot: number; pcm: Float32Array }

/** One message as samples in -1..1, or null when it is not an audio frame. */
export function parseFrame(buf: ArrayBuffer): Frame | null {
  if (buf.byteLength < 2) return null;
  const v = new DataView(buf), type = v.getUint8(0);
  const n = type === TYPE_RX ? FRAME : type === TYPE_RX_WIDE ? WIDE_FRAME : 0;
  if (!n || buf.byteLength !== 2 + n * 2) return null;
  const pcm = new Float32Array(n);
  for (let i = 0; i < n; i++) pcm[i] = v.getInt16(2 + 2 * i, true) / 32768;
  return { slot: v.getUint8(1), pcm };
}

/** Whether a frame is for the tile listening on slot `want`. The node tags a frame with its timeslot (1 or 2) only for a call on a per-timeslot tile and with 0 otherwise (a mode with one timeslot, a radio with one slot). The tile of slot 0 is the only tile, so it plays whatever arrives; per-slot tiles (1 and 2) play only their own slot's frames. */
export function wanted(frameSlot: number, want: number): boolean {
  return want === 0 || frameSlot === want;
}

// The resampler's low-pass: a windowed sinc (Kaiser) of TAPS input samples, tabled at PHASES positions between two samples.
// It keeps speech up to about 3.4 kHz and removes the mirror images above 4 kHz, which make a digital voice warble and
// sound harsh. It delays the audio by TAPS / 2 samples (3 ms).
/** The cut-off for 48 kHz audio played or recorded at `rate`, Hz: what that rate can carry, up to 20 kHz. */
export const wideCutoff = (rate: number): number => Math.min(20000, 0.45 * rate);
const TAPS = 48, PHASES = 256, CUTOFF_HZ = 3800, KAISER = 7;
const tables = new Map<number, Float32Array>();
/** fc: the cut-off as a part of the input rate. */
function lowPass(fc: number): Float32Array {
  const have = tables.get(fc);
  if (have) return have;
  const bessel = (x: number) => { let sum = 1, t = 1; for (let k = 1; k < 30; k++) { t *= (x / 2 / k) ** 2; sum += t; } return sum; };
  const t = new Float32Array((PHASES + 1) * TAPS);
  for (let p = 0; p <= PHASES; p++) {
    const row = new Float64Array(TAPS);
    let sum = 0;
    for (let j = 0; j < TAPS; j++) {
      const d = j - TAPS / 2 + p / PHASES, r = d / (TAPS / 2); // the distance from the output to this sample
      row[j] = (d === 0 ? 2 * fc : Math.sin(2 * Math.PI * fc * d) / (Math.PI * d)) * bessel(KAISER * Math.sqrt(Math.max(0, 1 - r * r)));
      sum += row[j];
    }
    for (let j = 0; j < TAPS; j++) t[p * TAPS + j] = row[j] / sum;
  }
  tables.set(fc, t);
  return t;
}

/** Streaming resampler from `from` (8 kHz) to `rate`: it keeps the fractional position and the last input samples across chunks, so any split of the stream gives the same output (frames join without a step). With both rates the same the audio passes as it is. */
export class Resampler {
  // Positions are integers in units of 1/rate input sample, so no rounding drifts between chunks.
  private rate: number;
  private past = new Float32Array(TAPS - 1);
  private frac = 0; // the next output's position after the last input sample
  private from: number;
  private fc: number;
  constructor(rate: number, from = RATE) {
    this.rate = Math.round(rate);
    this.from = from;
    this.fc = from === RATE ? CUTOFF_HZ / RATE : wideCutoff(this.rate) / from;
  }
  process(pcm: Float32Array): Float32Array {
    const rate = this.rate, from = this.from;
    if (rate === from || pcm.length === 0) return pcm.slice();
    const h = lowPass(this.fc);
    const buf = new Float32Array(this.past.length + pcm.length);
    buf.set(this.past);
    buf.set(pcm, this.past.length);
    const end = pcm.length * rate;
    const out = new Float32Array(Math.max(0, Math.ceil((end - this.frac) / from)));
    let x = this.frac;
    for (let n = 0; n < out.length; n++, x += from) {
      const i = Math.floor(x / rate), at = (x - i * rate) / rate * PHASES;
      const p = Math.floor(at), w = at - p, a = p * TAPS, newest = i + TAPS - 1;
      let v = 0;
      for (let j = 0; j < TAPS; j++) v += (h[a + j] + (h[a + TAPS + j] - h[a + j]) * w) * buf[newest - j];
      out[n] = v;
    }
    this.frac = x - end;
    this.past = buf.slice(buf.length - this.past.length);
    return out;
  }
}

/** A fixed-size FIFO of samples; a write that does not fit drops the oldest. */
export class Ring {
  private buf: Float32Array;
  private r = 0;
  private n = 0;
  constructor(cap: number) { this.buf = new Float32Array(cap); }
  get length(): number { return this.n; }
  write(a: Float32Array): void {
    const cap = this.buf.length;
    if (a.length > cap) a = a.subarray(a.length - cap);
    if (this.n + a.length > cap) this.discard(this.n + a.length - cap);
    let w = (this.r + this.n) % cap;
    for (let i = 0; i < a.length; i++) { this.buf[w] = a[i]; if (++w === cap) w = 0; }
    this.n += a.length;
  }
  /** Copies the oldest `count` samples to out and removes them. */
  read(out: Float32Array, count: number): void {
    const cap = this.buf.length;
    for (let i = 0; i < count; i++) { out[i] = this.buf[this.r]; if (++this.r === cap) this.r = 0; }
    this.n -= count;
  }
  discard(count: number): void {
    count = Math.min(count, this.n);
    this.r = (this.r + count) % this.buf.length;
    this.n -= count;
  }
}

export const TARGET_S = 0.25;
export const MAX_S = 0.6;
export const FADE_S = 0.005;

/** The pull side of Listen: audio goes in at 8 kHz (or in frames of WIDE_FRAME samples at 48 kHz), and pull() fills the sound card's blocks at `rate`, of any size. It starts once TARGET_S is buffered, or with less when nothing more has come for TARGET_S (the last words of a call, or a call shorter than that: they must not wait and be joined to the next call). It fades in over FADE_S, and out over the last FADE_S of what is buffered, so it is silent when the buffer runs dry (an underrun). Past MAX_S (a trim) the audio is cut back to the target, and what was playing fades out under what follows. The output never steps. */
export class Player {
  private ring: Ring;
  private rs: Resampler;
  private wide = false; // rs is the one from 48 kHz
  private started = false;
  private gain = 0;
  private idle = 0; // the samples pulled since the last push
  private tail = new Float32Array(0); // the fading rest of what a flush or a trim cut off
  private fade: number;
  private target: number;
  private max: number;
  rate: number;
  constructor(rate: number) {
    this.rate = rate;
    this.ring = new Ring(Math.ceil(2 * rate));
    this.rs = new Resampler(rate);
    this.fade = Math.max(1, Math.round(FADE_S * rate));
    this.target = Math.round(TARGET_S * rate);
    this.max = Math.round(MAX_S * rate);
  }
  /** The level (0..1) of each 20 ms of what was last played out of pull(), newest last: the bars follow the playback, so they fall when the buffer drains. */
  played: number[] = [];
  get buffered(): number { return this.ring.length; }
  /** Counted since the last takeCounts(): underruns (the buffer ran dry), trims (an overrun cut back to the target) and the samples of real audio played out. */
  private underruns = 0;
  private trims = 0;
  private playedSamples = 0;
  takeCounts(): { underruns: number; trims: number; playedSamples: number } {
    const c = { underruns: this.underruns, trims: this.trims, playedSamples: this.playedSamples };
    this.underruns = this.trims = this.playedSamples = 0;
    return c;
  }
  /** Drop everything buffered and start over: what was playing fades out, and playback waits for the target again. */
  flush(): void { this.cut(0); this.rs = this.resampler(); this.started = false; }
  private resampler(): Resampler { return new Resampler(this.rate, this.wide ? WIDE_RATE : RATE); }
  push(pcm: Float32Array): void {
    const wide = pcm.length === WIDE_FRAME;
    if (wide !== this.wide) { this.wide = wide; this.rs = this.resampler(); }
    this.idle = 0;
    this.ring.write(this.rs.process(pcm));
  }
  /** Cuts the buffer down to its newest `keep` samples. What was about to play goes to the tail, which fades out on top of whatever comes next. */
  private cut(keep: number): void {
    const t = new Float32Array(this.fade), step = 1 / this.fade;
    this.ring.read(t, Math.min(t.length, this.ring.length));
    for (let i = 0; i < t.length; i++) { this.gain = Math.max(0, this.gain - step); t[i] = t[i] * this.gain + (this.tail[i] ?? 0); }
    this.tail = t;
    this.gain = 0;
    this.ring.discard(this.ring.length - keep);
  }
  pull(out: Float32Array): void {
    const n = out.length;
    out.fill(0);
    if (!this.started) {
      this.idle += n;
      this.started = this.ring.length >= this.target || (this.ring.length > 0 && this.idle > this.target);
    }
    if (!this.started && !this.tail.length) { this.played.length = 0; return; }
    if (this.started) {
      if (this.ring.length > this.max) { this.cut(this.target); this.trims++; }
      const have = this.ring.length, take = Math.min(n, have), step = 1 / this.fade;
      this.ring.read(out, take);
      this.playedSamples += take;
      for (let i = 0; i < take; i++) {
        this.gain = Math.min(1, this.gain + step, (have - 1 - i) * step);
        out[i] *= this.gain;
      }
      if (take === have) { this.started = false; this.gain = 0; this.underruns++; }
    }
    const t = Math.min(n, this.tail.length);
    for (let i = 0; i < t; i++) out[i] += this.tail[i];
    this.tail = this.tail.slice(t);
    const k = Math.max(1, Math.round(0.02 * this.rate));
    for (let i = 0; i < n; i += k) this.played.push(level(out.subarray(i, Math.min(n, i + k))));
    if (this.played.length > PLAYED_KEEP) this.played.splice(0, this.played.length - PLAYED_KEEP);
  }
}

export const PLAYED_KEEP = 15;

/** The volume above 100%: a gain and a limiter behind the Player. It looks LOOK_S ahead, so the gain is already down when a peak comes out: nothing goes over CEILING, and what stays under it is only made louder. */
export const CEILING = 0.95, LOOK_S = 0.005, RELEASE_S = 0.08;
export class Booster {
  /** The gain asked for (1: none). A change is followed smoothly. */
  boost: number;
  private cur: number;
  private delay: Float32Array; // the boosted samples, not limited yet
  private gains: Float32Array; // the limiter's gain for each of them; their mean is the gain used
  private at = 0;
  private sum: number;
  private env = 1;
  private hold = 0;
  private follow: number;
  private release: number;
  constructor(rate: number, boost = 1) {
    this.boost = this.cur = boost;
    const n = Math.max(1, Math.round(LOOK_S * rate));
    this.delay = new Float32Array(n);
    this.gains = new Float32Array(n).fill(1);
    this.sum = n;
    this.follow = 1 - Math.exp(-1 / (0.02 * rate));
    this.release = 1 - Math.exp(-1 / (RELEASE_S * rate));
  }
  process(x: Float32Array): void {
    const n = this.delay.length;
    for (let i = 0; i < x.length; i++) {
      this.cur += (this.boost - this.cur) * this.follow;
      const v = x[i] * this.cur, peak = Math.abs(v), need = peak > CEILING ? CEILING / peak : 1;
      if (need <= this.env) { this.env = need; this.hold = n; }
      else if (this.hold > 0) this.hold--;
      else this.env = Math.min(need, this.env + (1 - this.env) * this.release);
      const out = this.delay[this.at];
      this.sum += this.env - this.gains[this.at];
      this.gains[this.at] = this.env;
      this.delay[this.at] = v;
      if (++this.at === n) { this.at = 0; this.sum = 0; for (const g of this.gains) this.sum += g; } // no drift
      x[i] = Math.max(-1, Math.min(1, out * this.sum / n));
    }
  }
}

/** Level of a frame for the meter, 0..1: its RMS in dBFS, -50 dB and below 0, -10 dB and above 1, so speech fills the meter. */
export function level(pcm: Float32Array): number {
  let s = 0;
  for (let i = 0; i < pcm.length; i++) s += pcm[i] * pcm[i];
  const db = 20 * Math.log10(Math.sqrt(s / pcm.length) + 1e-9);
  return Math.min(1, Math.max(0, (db + 50) / 40));
}

/** The level the meter aims at: the loudest of the last two 20 ms slices that were played out (0 when nothing plays). */
export function meterTarget(played: number[]): number {
  return Math.max(0, ...played.slice(-2));
}

/** How fast the meters of Listen and of the microphone glide towards a louder and a quieter level (time constants, ms). Slower than the syllables of speech, so they do not flicker. */
export const METER_UP_MS = 100, METER_DOWN_MS = 400;
/** The next level of a meter: it glides towards the target, by the time elapsed (so it always falls when the sound stops). */
export function meterStep(cur: number, target: number, dtMs: number): number {
  return cur + (target - cur) * (1 - Math.exp(-dtMs / (target > cur ? METER_UP_MS : METER_DOWN_MS)));
}

/** The wait before attempt n (1: the first retry), ms. Someone is waiting for the sound: soon at first, and never long. */
export function backoff(n: number): number {
  return [300, 800, 1500, 3000][Math.max(1, n) - 1] ?? 5000;
}

/** Starting Listen: a try that has not connected after HEDGE_MS gets another next to it, up to MAX_TRIES at once, and the first to connect is
 *  used. The slow one is kept: it may only be slow (a name that takes 5 s to look up), and starting over would wait for all of it again. */
export const HEDGE_MS = 2500, MAX_TRIES = 3;
/** A try that has not connected after this is given up, ms. */
export const TRY_MS = 15000;
/** How long the audio worklet may take to load before the other player is used, ms. */
export const WORKLET_MS = 5000;
/** p, or a rejection once it has taken longer than ms. */
export function within<T>(p: Promise<T>, ms: number, what: string): Promise<T> {
  return new Promise((ok, no) => {
    const t = setTimeout(() => no(new SlowStep(`${what}: no answer after ${ms / 1000} s`)), ms);
    p.then((v) => { clearTimeout(t); ok(v); }, (e) => { clearTimeout(t); no(e); });
  });
}
export class SlowStep extends Error {}

export const STATS_EVERY_MS = 5000;

/** What the listen stats line counts: frames received per slot tag before the tile filter (so a stream that should not be there shows), and the player's counters. Reset every interval. */
export class ListenStats {
  /** Frames received with tag 0, 1 and 2. */
  rx = [0, 0, 0];
  /** Frames with any other tag. */
  other = 0;
  recv(slot: number): void {
    if (slot >= 0 && slot < this.rx.length) this.rx[slot]++; else this.other++;
  }
  /** The line for the last `secs` seconds, then the counters start again. */
  line(rate: number, secs: number, c: { underruns: number; trims: number; playedSamples: number }, bufferedSamples: number): string {
    const per = (n: number) => Math.round(n / secs);
    const out = `listen stats: rate=${rate} rx/s slot0=${per(this.rx[0])} slot1=${per(this.rx[1])} slot2=${per(this.rx[2])}` +
      (this.other ? ` other=${per(this.other)}` : '') +
      ` played/s=${per(c.playedSamples / rate / (FRAME / RATE))} underruns=${c.underruns} trims=${c.trims} buffered=${Math.round(1000 * bufferedSamples / rate)}ms`;
    this.rx = [0, 0, 0];
    this.other = 0;
    return out;
  }
}

/** What the Listen button reads: the label and title for the state it is in. */
export function hearText(f: { noVoc: boolean; hear: boolean }): string {
  if (f.noVoc && !f.hear) return NOVOC_TEXT;
  return f.hear ? 'Stop playing audio in this browser' : 'Play audio in this browser';
}

/** Digital voice cannot be played without the software vocoder (listenNoVocoder); the Listen button stays and says so. */
export const NOVOC_TEXT = "Digital voice can't be played without the vocoder";

/** What the popover of the Listen button says when the vocoder is missing or not answering; what to do about it is VocoderAction's. */
export function novocPopover(v: { kind?: string; noVocoder?: boolean } | undefined): { text: string } {
  if (v?.kind) return { text: 'The vocoder (a stick or an AMBE server) is not answering, so digital voice cannot be played.' };
  if (v?.noVocoder) return { text: 'Listen needs a vocoder to play digital voice. This node is set to do without one.' };
  return { text: NOVOC_TEXT };
}
