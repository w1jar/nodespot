// Pure helpers for push-to-talk from the browser (docs/API.md "Push-to-talk"). The browser sends over the Listen
// WebSocket: binary 0x02 TX [slot][160 samples of int16 LE, 8 kHz, 20 ms] (also the heartbeat), 0x03 KEY [slot][flags] and
// 0x04 UNKEY [slot]. The node answers with TEXT JSON state messages (parseState). When the state says rate 48000 the audio goes as
// 0x08 TX [slot][960 samples at 48 kHz].
import { FRAME, RATE, wideCutoff, WIDE_FRAME, WIDE_RATE } from './listen.ts';

export const TYPE_TX = 2;
export const TYPE_KEY = 3;
export const TYPE_UNKEY = 4;
export const TYPE_TX_WIDE = 8;

/** KEY flag: the level is set by hand, so the node's AGC leaves this transmission alone. */
export const KEY_NO_LEVEL = 1;

/** KEY; `manual` adds the flags byte (without it the message is the one every server knows). */
export const keyMsg = (slot: number, manual = false): Uint8Array => new Uint8Array(manual ? [TYPE_KEY, slot, KEY_NO_LEVEL] : [TYPE_KEY, slot]);
export const unkeyMsg = (slot: number): Uint8Array => new Uint8Array([TYPE_UNKEY, slot]);

/** Cut-off of the low-pass in front of the decimation, Hz (telephone band, with room below 4 kHz). */
export const CUTOFF = 3400;

/** Mic samples at any rate to 8 kHz: a Blackman-windowed sinc low-pass at 3.4 kHz evaluated at the output instants (a fractional decimation). With outRate 48000 it keeps up to 20 kHz. The kernel is normalised at each instant, so the gain is 1 at DC whatever the phase. It is streaming: any split of the input gives the same output. */
export class Downsampler {
  private buf: number[] = [];
  private base = 0; // absolute index of buf[0]
  private next = 0; // absolute input position of the next output
  private half: number;
  private fc: number;
  private step: number;
  constructor(inRate: number, outRate = RATE) {
    this.step = inRate / outRate;
    const wide = outRate === WIDE_RATE;
    this.fc = (wide ? wideCutoff(inRate) : CUTOFF) / inRate;
    // Blackman transition width ~ 5.5 / taps; we want ~1.2 kHz (3.4 to 4.6 kHz), and 4 kHz at 48 kHz.
    this.half = Math.max(8, Math.ceil((5.5 * inRate) / (wide ? 4000 : 1200) / 2));
  }
  process(x: Float32Array): Float32Array {
    if (this.step === 1) return x.slice();
    for (let i = 0; i < x.length; i++) this.buf.push(x[i]);
    const out: number[] = [];
    const L = this.half, end = this.base + this.buf.length;
    while (this.next + L < end) {
      const c = this.next, i0 = Math.ceil(c - L), i1 = Math.floor(c + L);
      let s = 0, w = 0;
      for (let n = i0; n <= i1; n++) {
        const d = n - c, a = d / L;
        const h = (d === 0 ? 2 * this.fc : Math.sin(2 * Math.PI * this.fc * d) / (Math.PI * d)) * (0.42 + 0.5 * Math.cos(Math.PI * a) + 0.08 * Math.cos(2 * Math.PI * a));
        const k = n - this.base;
        s += h * (k >= 0 ? this.buf[k] : this.buf[0] ?? 0);
        w += h;
      }
      out.push(s / w);
      this.next += this.step;
    }
    const drop = Math.max(0, Math.floor(this.next - L) - this.base);
    if (drop > 0) { this.buf.splice(0, drop); this.base += drop; }
    return Float32Array.from(out);
  }
}

/** Collects samples (-1..1) into TX messages of 20 ms: [0x02, slot, int16 LE x 160] at 8 kHz, [0x08, slot, int16 LE x 960] at 48 kHz. */
export class Framer {
  private pend: number[] = [];
  slot: number;
  readonly rate: number;
  constructor(slot: number, rate = RATE) { this.slot = slot; this.rate = rate; }
  push(pcm: Float32Array): Uint8Array[] {
    for (let i = 0; i < pcm.length; i++) this.pend.push(pcm[i]);
    const out: Uint8Array[] = [], wide = this.rate === WIDE_RATE, n = wide ? WIDE_FRAME : FRAME;
    while (this.pend.length >= n) {
      const m = new Uint8Array(2 + n * 2), v = new DataView(m.buffer);
      m[0] = wide ? TYPE_TX_WIDE : TYPE_TX; m[1] = this.slot;
      for (let i = 0; i < n; i++) v.setInt16(2 + 2 * i, Math.round(Math.max(-1, Math.min(1, this.pend[i])) * 32767), true);
      this.pend.splice(0, n);
      out.push(m);
    }
    return out;
  }
  reset(): void { this.pend = []; }
}

export type Why = 'disabled' | 'rf' | 'net' | 'vocoder' | 'pinned' | 'mode' | 'readonly' | 'target' | 'tone' | 'other';
export interface PttMsg { ptt: 'idle' | 'tx' | 'busy' | 'denied' | 'timeout' | 'ended'; slot: number; talker?: string; why?: Why; left?: number; /** The sample rate the node takes (tx): 48000 on an AllStar link with Opus, else absent. */ rate?: number }

const STATES = ['idle', 'tx', 'busy', 'denied', 'timeout', 'ended'];
/** A text message of the Listen socket as a state, or null when it is not one (old servers send none). */
export function parseState(text: unknown): PttMsg | null {
  if (typeof text !== 'string') return null;
  let o: unknown;
  try { o = JSON.parse(text); } catch { return null; }
  if (!o || typeof o !== 'object') return null;
  const m = o as Record<string, unknown>;
  if (typeof m.ptt !== 'string' || !STATES.includes(m.ptt)) return null;
  return {
    ptt: m.ptt as PttMsg['ptt'], slot: typeof m.slot === 'number' ? m.slot : 0,
    ...(typeof m.talker === 'string' ? { talker: m.talker } : {}),
    ...(typeof m.why === 'string' ? { why: m.why as Why } : {}),
    ...(typeof m.left === 'number' ? { left: m.left } : {}),
    ...(typeof m.rate === 'number' ? { rate: m.rate } : {}),
  };
}

/** Whether a state message is for the tile on `slot` (a tile of slot 0 takes any). */
export const forTile = (m: PttMsg, slot: number): boolean => slot === 0 || m.slot === slot || m.slot === 0;

/** Seconds as m:ss ("2:52"). */
export function countdown(left: number): string {
  const s = Math.max(0, Math.round(left));
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
}

export const WHY_TEXT: Record<Why, string> = {
  disabled: 'Push-to-talk from the browser is off (Settings, Sound)', rf: 'The radio is receiving', net: 'Someone is talking on the network', vocoder: "Digital voice can't be sent without the vocoder",
  pinned: 'The vocoder is pinned to the other timeslot. Release it to talk here.',
  mode: "This mode can't send from the browser", readonly: 'The reflector lets this node listen only', target: 'Pick a talkgroup to talk on. Statics are listen-only.', tone: 'A test tone or tuning is running', other: 'The node cannot transmit now',
};

export interface AvailIn {
  /** The switch in Settings > Sound is on. */
  enabled: boolean;
  /** window.isSecureContext. */
  secure: boolean;
  /** navigator.mediaDevices.getUserMedia exists. */
  hasMedia: boolean;
  micDenied: boolean;
  /** Listen is on for this tile: PTT works only then. */
  listening: boolean;
  /** The destination has just changed (settleTalk): talking waits a moment, so nobody talks into the new one unseen. */
  settling: boolean;
  /** Who talks on this tile now (null when nobody; '' when somebody without a name). A talker we keyed ourselves is not passed. */
  busy: string | null;
  /** The last state message for this tile while we hold the key. */
  server: PttMsg | null;
  /** We are keyed (the key was sent and not released). */
  keyed: boolean;
}
export interface Avail { state: 'idle' | 'busy' | 'tx' | 'unavailable'; reason?: string; talker?: string; why?: 'off' | 'https' | 'listen' | 'settle' | 'mic' | 'media' | Why | 'timeout' }

/** What the PTT button shows. Order: switch off, no secure page, no mic API, Listen off, just moved, mic blocked, then the node's own word, then who talks. */
export function availability(a: AvailIn): Avail {
  if (!a.enabled) return { state: 'unavailable', reason: 'Push-to-talk from the browser is off. Turn it on in Settings, Sound.', why: 'off' };
  if (!a.secure) return { state: 'unavailable', reason: 'PTT needs HTTPS', why: 'https' };
  if (!a.hasMedia) return { state: 'unavailable', reason: 'This browser cannot use a microphone', why: 'media' };
  if (!a.listening) return { state: 'unavailable', reason: 'Turn on Listen first', why: 'listen' };
  if (a.settling) return { state: 'unavailable', reason: 'You now talk somewhere else: check where, then press', why: 'settle' };
  if (a.micDenied) return { state: 'unavailable', reason: 'Microphone blocked: allow it in the browser settings', why: 'mic' };
  const s = a.server;
  if (s?.ptt === 'timeout') return { state: 'unavailable', reason: 'Time limit reached: release, then press again', why: 'timeout' };
  if (s?.ptt === 'denied') return { state: 'unavailable', reason: WHY_TEXT[s.why ?? 'other'], why: s.why ?? 'other' };
  if (s?.ptt === 'busy') return { state: 'busy', talker: s.talker ?? '', reason: busyText(s.talker ?? '') };
  if (a.keyed || s?.ptt === 'tx') return { state: 'tx' };
  if (a.busy !== null) return { state: 'busy', talker: a.busy, reason: busyText(a.busy) };
  return { state: 'idle' };
}
/** The talk button of the Listen bar: grey (`why` says what is missing), waiting after a move, ready, busy, on the air, or refused by the node. */
export type TalkFace = 'off' | 'wait' | 'ready' | 'busy' | 'tx' | 'refused';
/** No talking this long after the destination changed, so you see the new one first. */
export const SETTLE_MS = 2000;
/** The same when Listen has just been turned on: the button appears under your finger. */
export const START_GUARD_MS = 700;
/** `pa` is availability() for the tile Listen plays, `goes` that a transmission there has somewhere to go, `none` what to say when it has not. */
export function talkFace(pa: Avail, goes: boolean, none = 'Connect to something to talk'): { face: TalkFace; why?: string } {
  if (pa.why === 'off' || pa.why === 'https' || pa.why === 'media') return { face: 'off', why: pa.reason };
  if (!goes || pa.why === 'listen') return { face: 'off', why: none };
  if (pa.why === 'settle') return { face: 'wait', why: pa.reason };
  if (pa.state === 'tx') return { face: 'tx' };
  if (pa.state === 'busy') return { face: 'busy', why: pa.reason };
  if (pa.state === 'unavailable') return { face: 'refused', why: pa.reason };
  return { face: 'ready' };
}
const busyText = (who: string) => (who ? `Busy: ${who} is talking` : 'Busy: someone is talking');

/** The mic level meter, 0..1: RMS in dBFS, -50 dB and below 0, -10 dB and above 1. */
export function micLevel(pcm: Float32Array): number {
  let s = 0;
  for (let i = 0; i < pcm.length; i++) s += pcm[i] * pcm[i];
  const db = 20 * Math.log10(Math.sqrt(s / Math.max(1, pcm.length)) + 1e-9);
  return Math.min(1, Math.max(0, (db + 50) / 40));
}

/** How the talk button and Space are pressed (Settings.holdToTalk, spaceHolds): true is held down, false is one press to start and the next to stop. Unset: the button is pressed, Space is held. */
export function talkKeys(s: { holdToTalk?: boolean; spaceHolds?: boolean }): { button: boolean; space: boolean } {
  const button = s.holdToTalk === true;
  return { button, space: button || s.spaceHolds !== false };
}
/** What Space does on a key event. `on`: this page holds the key; `down`: Space started or took it over and lets go of it. */
export function spaceAct(e: { up: boolean; repeat: boolean }, i: { hold: boolean; on: boolean; down: boolean }): 'start' | 'stop' | 'take' | '' {
  if (e.up) return i.down ? 'stop' : '';
  if (e.repeat || i.down) return '';
  if (!i.on) return 'start';
  return i.hold ? 'take' : 'stop'; // on the air by a click: Space held takes it over, so letting go stops it
}

export interface KeyTarget { tagName?: string; isContentEditable?: boolean }
/** Whether a shortcut key (Space, 1, 2) belongs to something else: typing in a field, a dialog open, or a modifier held. A focused button does not count (Space is taken from it). */
export function keyIgnored(t: KeyTarget | null | undefined, dialogOpen: boolean, e: { repeat?: boolean; ctrlKey?: boolean; metaKey?: boolean; altKey?: boolean }): boolean {
  if (dialogOpen || e.ctrlKey || e.metaKey || e.altKey) return true;
  const tag = (t?.tagName ?? '').toUpperCase();
  return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || !!t?.isContentEditable;
}
export const spaceIgnored = keyIgnored;
/** Space on a page of forms (Settings, the QSO log) presses the button, link or list that has the focus instead of talking; on the Dashboard and the map it always talks. */
export const spacePresses = (path: string, t: { closest?: (s: string) => unknown } | null | undefined): boolean => path !== '/' && path !== '/map' && !!t?.closest?.('button, a, summary, [role], [tabindex]');

/** Esc stops Listen when nothing else wants it: Listen is on, nothing handled the key already (a drag cancel, a locked dialog),
 *  no dialog, menu or list is open (`open`), the focus is not in a field, and it is no repeat and no Ctrl, Alt or Meta chord. */
export function escStopsListen(e: { key?: string; repeat?: boolean; defaultPrevented?: boolean; ctrlKey?: boolean; metaKey?: boolean; altKey?: boolean }, t: KeyTarget | null | undefined, listening: boolean, open: boolean): boolean {
  return e.key === 'Escape' && listening && !e.repeat && !e.defaultPrevented && !keyIgnored(t, open, e);
}

/** The tile a number key puts Listen on (or stops it on): "1" the TS1 tile, "2" the TS2 tile; with a single tile either key picks it. `tiles` are the slot numbers shown; -1 when the key picks none. Numpad digits count. */
export function listenKeyTarget(e: { key?: string; code?: string }, tiles: number[]): number {
  const k = e.code === 'Numpad1' || e.code === 'Numpad2' ? e.code.slice(-1) : e.key;
  if (k !== '1' && k !== '2') return -1;
  if (tiles.length === 1) return tiles[0];
  const n = Number(k);
  return tiles.includes(n) ? n : -1;
}
