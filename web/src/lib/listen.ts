// Pure helpers for Listen (hear the node's audio in this browser). The wire
// format is in docs/API.md: the WebSocket carries binary messages of a type
// byte (1), a slot byte (0, 1 or 2) and 160 little-endian int16 samples, 20 ms
// of 8 kHz mono audio.

export const RATE = 8000;
export const FRAME = 160;
export const TYPE_RX = 1;
/** Playback runs LEAD_S ahead of the clock when it starts; audio that would end up more than MAX_AHEAD_S ahead is dropped. */
export const LEAD_S = 0.12;
export const MAX_AHEAD_S = 0.4;
/** Frames played as one buffer (60 ms). */
export const BATCH = 3;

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

/** Whether a frame is for the tile listening on slot `want` (0: the one tile of a single-slot radio). Frames with no slot are heard on every tile. */
export function wanted(frameSlot: number, want: number): boolean {
  return frameSlot === 0 || want === 0 || frameSlot === want;
}

/** Where to play the next batch of `dur` seconds: `next` is the end of what is already scheduled, `now` the context clock. A gap (next is in the past, or nothing played yet) starts a new run `lead` seconds ahead so there is a little jitter buffer; audio more than `maxAhead` seconds ahead is dropped (null) so the delay cannot grow. */
export function schedule(next: number, now: number, dur: number, lead = LEAD_S, maxAhead = MAX_AHEAD_S): { start: number; next: number } | null {
  if (next < now + 0.005) return { start: now + lead, next: now + lead + dur };
  if (next - now > maxAhead) return null;
  return { start: next, next: next + dur };
}

/** RMS level of a frame, 0..1 (with a little boost so speech fills the meter). */
export function level(pcm: Float32Array): number {
  let s = 0;
  for (let i = 0; i < pcm.length; i++) s += pcm[i] * pcm[i];
  return Math.min(1, Math.sqrt(s / pcm.length) * 4);
}

/** The next level of a meter: it rises at once and falls slowly. */
export function meterStep(cur: number, frame: number, fall = 0.85): number {
  return frame > cur ? frame : cur * fall;
}

/** Reconnect wait after the nth failed try (1-based), in ms: 1 s doubling to 15 s. */
export function backoff(n: number): number {
  return Math.min(15000, 1000 * 2 ** Math.max(0, n - 1));
}

export const VOLUME_KEY = 'nodespot.listen.volume';
type Store = Pick<Storage, 'getItem' | 'setItem'>;
function store(): Store | null { try { return typeof localStorage === 'undefined' ? null : localStorage; } catch { return null; } }

export function loadVolume(s: Store | null = store()): number {
  const v = Number(s?.getItem(VOLUME_KEY));
  return s?.getItem(VOLUME_KEY) != null && Number.isFinite(v) ? Math.min(1, Math.max(0, v)) : 0.8;
}
export function saveVolume(v: number, s: Store | null = store()): void { try { s?.setItem(VOLUME_KEY, String(v)); } catch { /* storage may be blocked */ } }
