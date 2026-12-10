// Push-to-talk from the browser (docs/API.md "Push-to-talk"): the microphone goes to the node over the Listen WebSocket
// while the key is held. The browser is the safety net as well as the node: UNKEY is sent on release, pointer cancel, window
// blur, a hidden page and a closed socket; no TX frame goes out when unkeyed; the mic is released when the page is hidden.
import { api } from './api';
import { decay } from './listen';
import { hooks, listen, sendBinary } from './listen.svelte';
import { availability, Downsampler, forTile, Framer, keyMsg, micLevel, parseState, unkeyMsg, WHY_TEXT, type PttMsg } from './ptt';
import type { HttpsStatus } from './svcweb';
import { toast } from './toast.svelte';
import workletUrl from './pttworklet.js?url';

const isMock = import.meta.env.VITE_MOCK === '1';
const TX_LIMIT_S = 180;
const WARM_MS = 15000; // the mic stays open this long after a release (visible page only), so the next press starts at once

export const ptt = $state({
  /** The tile that holds the key (or is starting to): 1, 2, 0, or -1 for none. */
  slot: -1,
  /** The key was sent and TX frames flow. */
  keyed: false,
  /** The mic level while keyed, 0..1. */
  level: 0,
  /** Seconds to the node's transmit time-out, from its state messages. */
  left: null as number | null,
  /** The node's last state message for the held key. */
  server: null as PttMsg | null,
  micDenied: false,
  /** GET /api/system/https, loaded when the page is not a secure context (for the link). */
  https: null as HttpsStatus | null,
});

/** The page may use the microphone. `?insecure=1` (or MOCK_INSECURE=1 in the mock) shows the plain-http state. */
export function secureNow(): boolean {
  if (isMock) {
    if (new URLSearchParams(location.search).get('insecure') === '1' || (window as unknown as { __MOCK_INSECURE?: boolean }).__MOCK_INSECURE) return false;
  }
  return window.isSecureContext;
}
export const hasMedia = (): boolean => isMock ? true : !!navigator.mediaDevices?.getUserMedia;

let gen = 0;
let sentKey = false;
let stream: MediaStream | null = null;
let actx: AudioContext | null = null;
let node: AudioWorkletNode | null = null;
let warm: ReturnType<typeof setTimeout> | undefined;
let ds: Downsampler | null = null;
let framer = new Framer(0);
let lastLevel = 0;
let meter: ReturnType<typeof setInterval> | undefined;
let mockTick: ReturnType<typeof setInterval> | undefined;

export async function loadHttps(): Promise<void> {
  if (ptt.https) return;
  try { ptt.https = await api.https(); } catch { /* not allowed or not there: the link goes to Settings */ }
}

/** Opens the microphone and the capture worklet (once; it stays warm briefly after a release). */
async function ensureMic(): Promise<void> {
  clearTimeout(warm);
  if (isMock || (stream && actx && node)) return;
  try {
    stream = await navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: true, noiseSuppression: true, autoGainControl: true, channelCount: 1 } });
  } catch (e) {
    if (e instanceof DOMException && (e.name === 'NotAllowedError' || e.name === 'SecurityError')) ptt.micDenied = true;
    throw e;
  }
  ptt.micDenied = false;
  actx = new AudioContext({ latencyHint: 'interactive' });
  await actx.audioWorklet.addModule(workletUrl);
  ds = new Downsampler(actx.sampleRate);
  node = new AudioWorkletNode(actx, 'ptt-capture', { numberOfInputs: 1, numberOfOutputs: 0, channelCount: 1 });
  node.port.onmessage = (ev: MessageEvent<Float32Array>) => onAudio(ev.data);
  actx.createMediaStreamSource(stream).connect(node);
  void actx.resume();
}

/** Closes the microphone: the browser's recording indicator goes off. */
function releaseMic(): void {
  clearTimeout(warm);
  if (node) { node.port.onmessage = null; node.disconnect(); }
  node = null;
  stream?.getTracks().forEach((t) => t.stop());
  stream = null;
  void actx?.close();
  actx = null;
  ds = null;
}

function onAudio(x: Float32Array): void {
  if (!ptt.keyed || !ds) return; // never send while unkeyed
  lastLevel = Math.max(lastLevel, micLevel(x));
  for (const f of framer.push(ds.process(x))) {
    if (!sendBinary(f)) { release(false); return; }
  }
}

function stopFrames(): void {
  ptt.keyed = false;
  ptt.level = 0;
  lastLevel = 0;
  clearInterval(meter);
  clearInterval(mockTick);
  framer.reset();
}

/** Starts the key on a tile. Call it from a user gesture (pointerdown, keydown, tap). */
export function pttDown(slot: number): void {
  if (ptt.slot >= 0 || listen.slot !== slot) return; // the key rides on the Listen socket: Listen must be on for the tile
  const my = ++gen;
  ptt.slot = slot;
  ptt.server = null;
  ptt.left = null;
  sentKey = false;
  void (async () => {
    try {
      await ensureMic();
      for (let i = 0; i < 100 && my === gen && listen.status !== 'on'; i++) await new Promise((r) => setTimeout(r, 50));
      if (my !== gen) return;
      if (listen.status !== 'on' || !sendBinary(keyMsg(slot))) throw new Error('The audio connection is not up');
      sentKey = true;
      framer = new Framer(slot);
      if (actx) ds = new Downsampler(actx.sampleRate); // a fresh filter: no tail of the last transmission
      ptt.keyed = true;
      meter = setInterval(() => { ptt.level = decay(ptt.level, lastLevel, 50); lastLevel = 0; }, 50);
      if (isMock) mockServer(slot);
    } catch (e) {
      if (my !== gen) return;
      release(false);
      toast(e instanceof Error && !ptt.micDenied ? e.message : 'Microphone blocked: allow it in the browser settings', 'error');
    }
  })();
}

/** Releases the key (and sends UNKEY). */
export function pttUp(): void { release(true); }

export function pttToggle(slot: number): void {
  if (ptt.slot >= 0) pttUp(); else pttDown(slot);
}

function release(sendUnkey: boolean): void {
  if (ptt.slot < 0 && !sentKey) return;
  gen++;
  const slot = ptt.slot;
  if (sendUnkey || sentKey) sendBinary(unkeyMsg(Math.max(0, slot))); // UNKEY is idempotent: it is also sent when we are unsure
  sentKey = false;
  stopFrames();
  ptt.slot = -1;
  ptt.server = null;
  ptt.left = null;
  // The mic stays open a moment for the next press, only while the page is visible and has focus.
  if (document.visibilityState === 'visible') warm = setTimeout(releaseMic, WARM_MS); else releaseMic();
}

/** Everything off, now: the page is going away or lost the focus. */
function panic(): void {
  if (ptt.slot >= 0 || sentKey) release(true);
  if (document.visibilityState !== 'visible') releaseMic();
}

hooks.closed = () => { // Listen stopped or the socket is gone (the node then releases the key itself): UNKEY if it still can, stop sending
  if (ptt.slot >= 0) {
    sendBinary(unkeyMsg(Math.max(0, ptt.slot))); stopFrames(); sentKey = false; gen++; ptt.slot = -1; ptt.server = null; ptt.left = null; }
};

hooks.text = (t) => {
  const m = parseState(t);
  if (!m || ptt.slot < 0 || !forTile(m, ptt.slot)) return;
  if (m.ptt === 'tx') { ptt.server = m; if (m.left !== undefined) ptt.left = m.left; return; }
  if (m.ptt === 'idle') return;
  // busy, denied, timeout, ended: the node did not take the key or took it away. Stop sending; the key stays "held" until released.
  stopFrames();
  ptt.server = m.ptt === 'ended' ? null : m;
  ptt.left = null;
  if (m.ptt === 'ended') { sentKey = false; gen++; ptt.slot = -1; toast(`Transmission ended: ${WHY_TEXT[m.why ?? 'other']}`, 'error'); }
};

if (typeof window !== 'undefined') {
  window.addEventListener('blur', panic);
  window.addEventListener('pagehide', panic);
  document.addEventListener('visibilitychange', () => { if (document.visibilityState === 'hidden') panic(); });
}

/** Demo without a node: the countdown runs from the time limit. */
function mockServer(slot: number): void {
  let left = TX_LIMIT_S;
  ptt.server = { ptt: 'tx', slot, left };
  ptt.left = left;
  mockTick = setInterval(() => {
    // A voice-like level so the meter moves.
    lastLevel = Math.max(lastLevel, 0.35 + 0.4 * Math.abs(Math.sin(Date.now() / 170)));
  }, 50);
  const t = setInterval(() => {
    if (!ptt.keyed) { clearInterval(t); return; }
    ptt.left = --left;
    if (left <= 0) { clearInterval(t); stopFrames(); ptt.server = { ptt: 'timeout', slot }; ptt.left = null; }
  }, 1000);
}

/** The pttDown for a keyboard/touch caller decides the busy rule itself (availability()); this is the node-side view for a tile. */
export function stateFor(slot: number, busy: string | null, enabled: boolean) {
  const mine = ptt.slot === slot;
  return availability({ enabled, secure: secureNow(), hasMedia: hasMedia(), listening: listen.slot === slot, micDenied: ptt.micDenied, busy: mine ? null : busy, server: mine ? ptt.server : null, keyed: mine && ptt.keyed });
}
