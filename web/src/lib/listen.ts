// Pure helpers for Listen (hear the node's audio in this browser). The wire
// format is in docs/API.md: the WebSocket carries binary messages of a type
// byte (1), a slot byte (0, 1 or 2) and 160 little-endian int16 samples, 20 ms
// of 8 kHz mono audio.

export const RATE = 8000;
export const FRAME = 160;
export const TYPE_RX = 1;

export interface Loc { protocol: string; host: string }

/** The WebSocket URL for a one-time ticket. */
export function listenURL(loc: Loc, ticket: string): string {
  return `${loc.protocol === 'https:' ? 'wss:' : 'ws:'}//${loc.host}/api/audio/listen?ticket=${encodeURIComponent(ticket)}`;
}

export interface Frame { slot: number; pcm: Float32Array }

/** One message as samples in -1..1, or null when it is not an audio frame. */
export function parseFrame(buf: ArrayBuffer): Frame | null {
  if (buf.byteLength !== 2 + FRAME * 2) return null;
  const v = new DataView(buf);
  if (v.getUint8(0) !== TYPE_RX) return null;
  const pcm = new Float32Array(FRAME);
  for (let i = 0; i < FRAME; i++) pcm[i] = v.getInt16(2 + 2 * i, true) / 32768;
  return { slot: v.getUint8(1), pcm };
}

/** Whether a frame is for the tile listening on slot `want`. The node tags a frame with its timeslot (1 or 2) only for a call on a per-timeslot tile and with 0 otherwise (a mode with one timeslot, a radio with one slot). The tile of slot 0 is the only tile, so it plays whatever arrives; per-slot tiles (1 and 2) play only their own slot's frames. */
export function wanted(frameSlot: number, want: number): boolean {
  return want === 0 || frameSlot === want;
}

// The resampler's low-pass: a windowed sinc (Kaiser) of TAPS input samples, tabled at PHASES positions between two samples.
// It keeps speech up to about 3.4 kHz and removes the mirror images above 4 kHz, which make a digital voice warble and
// sound harsh. It delays the audio by TAPS / 2 samples (3 ms).
const TAPS = 48, PHASES = 256, CUTOFF_HZ = 3800, KAISER = 7;
let table: Float32Array | undefined;
function lowPass(): Float32Array {
  if (table) return table;
  const bessel = (x: number) => { let sum = 1, t = 1; for (let k = 1; k < 30; k++) { t *= (x / 2 / k) ** 2; sum += t; } return sum; };
  const t = new Float32Array((PHASES + 1) * TAPS), fc = CUTOFF_HZ / RATE;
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
  return (table = t);
}

/** Streaming resampler from 8 kHz to `rate`: it keeps the fractional position and the last input samples across chunks, so any split of the stream gives the same output (frames join without a step). At 8 kHz the audio passes as it is. */
export class Resampler {
  // Positions are integers in units of 1/rate input sample, so no rounding drifts between chunks.
  private rate: number;
  private past = new Float32Array(TAPS - 1);
  private frac = 0; // the next output's position after the last input sample
  constructor(rate: number) { this.rate = Math.round(rate); }
  process(pcm: Float32Array): Float32Array {
    const rate = this.rate;
    if (rate === RATE || pcm.length === 0) return pcm.slice();
    const h = lowPass();
    const buf = new Float32Array(this.past.length + pcm.length);
    buf.set(this.past);
    buf.set(pcm, this.past.length);
    const end = pcm.length * rate;
    const out = new Float32Array(Math.max(0, Math.ceil((end - this.frac) / RATE)));
    let x = this.frac;
    for (let n = 0; n < out.length; n++, x += RATE) {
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

/** The pull side of Listen: audio goes in at 8 kHz, and pull() fills the sound card's blocks at `rate`. It starts once TARGET_S is buffered; an underrun (or an overrun past MAX_S, which is trimmed back to the target) fades out over FADE_S, plays silence, and fades back in when it starts again: the output never steps. */
export class Player {
  private ring: Ring;
  private rs: Resampler;
  private started = false;
  private gain = 0;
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
  /** Drop everything buffered and start over: playback waits for the target again (gain is 0 while not started, so no click). */
  flush(): void { this.ring.discard(this.ring.length); this.rs = new Resampler(this.rate); this.started = false; }
  push(pcm: Float32Array): void { this.ring.write(this.rs.process(pcm)); }
  pull(out: Float32Array): void {
    const n = out.length;
    if (!this.started) {
      if (this.ring.length < this.target) { out.fill(0); this.gain = 0; this.played.length = 0; return; }
      this.started = true;
    }
    const over = this.ring.length > this.max;
    const ok = !over && this.ring.length >= n + this.fade;
    const take = Math.min(n, this.ring.length);
    this.ring.read(out, take);
    this.playedSamples += take;
    out.fill(0, take);
    const step = 1 / this.fade;
    for (let i = 0; i < n; i++) {
      this.gain = ok ? Math.min(1, this.gain + step) : Math.max(0, this.gain - step);
      out[i] *= this.gain;
    }
    const k = Math.max(1, Math.round(0.02 * this.rate));
    for (let i = 0; i < n; i += k) this.played.push(level(out.subarray(i, Math.min(n, i + k))));
    if (this.played.length > PLAYED_KEEP) this.played.splice(0, this.played.length - PLAYED_KEEP);
    if (!ok) {
      this.started = false;
      if (over) this.trims++; else this.underruns++;
      if (over) this.ring.discard(this.ring.length - this.target);
    }
  }
}

export const PLAYED_KEEP = 15;

/** Level of a frame for the meter, 0..1: its RMS in dBFS, -50 dB and below 0, -10 dB and above 1, so speech fills the meter. */
export function level(pcm: Float32Array): number {
  let s = 0;
  for (let i = 0; i < pcm.length; i++) s += pcm[i] * pcm[i];
  const db = 20 * Math.log10(Math.sqrt(s / pcm.length) + 1e-9);
  return Math.min(1, Math.max(0, (db + 50) / 40));
}

/** One bar's next height: it rises at once and falls with a ~150 ms release, by the time elapsed (so a bar always falls, whatever else happens). */
export function decay(cur: number, target: number, dtMs: number, releaseMs = 150): number {
  if (target >= cur) return target;
  return Math.max(target, cur * Math.exp(-dtMs / (releaseMs / 2)));
}

/** The level the meter aims at: the loudest of the last two 20 ms slices that were played out (0 when nothing plays). */
export function meterTarget(played: number[]): number {
  return Math.max(0, ...played.slice(-2));
}

/** The next level of a meter: it rises at once and falls slowly. */
export function meterStep(cur: number, frame: number, fall = 0.88): number {
  return frame > cur ? frame : cur * fall;
}

/** Reconnect wait after the nth failed try (1-based), in ms: 1 s doubling to 15 s. */
export function backoff(n: number): number {
  return Math.min(15000, 1000 * 2 ** Math.max(0, n - 1));
}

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

/**
 * The popover of the Listen button when the vocoder is missing or not answering: what it says and whether it offers the install.
 * With an AMBE chip (USB stick or AMBEserver) the chip is what does not answer, so there is nothing to install; with noVocoder the
 * owner declined one, so no Install button either. `supported` is the install's own flag (false: this system cannot install it).
 */
export function novocPopover(v: { kind?: string; noVocoder?: boolean } | undefined, supported = true): { text: string; install: boolean } {
  if (v?.kind) return { text: 'The AMBE vocoder (USB stick or AMBEserver) is not answering, so digital voice cannot be played.', install: false };
  if (v?.noVocoder) return { text: 'Listen needs a vocoder to play digital voice. You chose not to install one.', install: false };
  return { text: NOVOC_TEXT, install: supported };
}
