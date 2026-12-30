// Push-to-talk from the browser (docs/API.md "Push-to-talk"): the microphone goes to the node over the Listen WebSocket
// while the key is held. The browser is the safety net as well as the node: UNKEY is sent on release, pointer cancel, window
// blur, a hidden page and a closed socket; no TX frame goes out when unkeyed; the mic is released when the page is hidden.
import { api } from './api';
import { decay, RATE, WIDE_RATE } from './listen';
import { auto, hooks, listen, pttArmed, sendBinary } from './listen.svelte';
import { applyMicGain, checkBlocked, CHECK_SECONDS, clampGain, clipped, loadMicPrefs, saveMicPrefs, speechLevel, type Speech, type Verdict } from './micCheck';
import { availability, Downsampler, forTile, Framer, keyMsg, micLevel, parseState, talkKeys, unkeyMsg, WHY_TEXT, type PttMsg } from './ptt';
import { settings } from './settings.svelte';
import type { HttpsStatus } from './svcweb';
import { toast } from './toast.svelte';
// no-inline: a data: URL would be blocked by the page's Content-Security-Policy.
import workletUrl from './pttworklet.js?url&no-inline';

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

/** The browser's own mic settings (localStorage, per device): auto-gain on or off, and the gain in dB applied to the samples. */
export const mic = $state(loadMicPrefs());
export function setAutoGain(on: boolean): void { mic.autoGain = on; saveMicPrefs(mic); if (ptt.slot < 0 && !check.running) releaseMic(); } // the warm stream is reopened with it on the next press
/** How the button and Space are pressed, for every browser of this node. */
export const holds = () => talkKeys(settings);
export function setMicGain(db: number): void { mic.gainDb = clampGain(db); saveMicPrefs(mic); }

/** The mic check: the mic is opened locally and nothing is sent. */
export const check = $state({
  running: false,
  /** Seconds left of the take. */
  left: 0,
  /** The mic level, 0..1. */
  level: 0,
  /** The take's result: null until one is done (or after an error). */
  result: null as { speech: Speech | null; clip: boolean; gainDb: number; auto: boolean } | null,
  error: '',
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
let openAuto = true; // autoGainControl the open stream was asked for
let checkGen = 0;
let checkBlocks: Float32Array[] = [];
let checkRate = 8000;
let mockCheck: ReturnType<typeof setInterval> | undefined;
let checkTimer: ReturnType<typeof setInterval> | undefined;

export async function loadHttps(): Promise<void> {
  if (ptt.https) return;
  try { ptt.https = await api.https(); } catch { /* not allowed or not there: the link goes to Settings */ }
}

/** Opens the microphone and the capture worklet (once; it stays warm briefly after a release). */
async function ensureMic(): Promise<void> {
  clearTimeout(warm);
  if (isMock) return;
  if (stream && openAuto !== mic.autoGain) releaseMic(); // the switch changed: reopen with it
  if (stream && actx && node) return;
  try {
    openAuto = mic.autoGain;
    stream = await navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: true, noiseSuppression: true, autoGainControl: openAuto, channelCount: 1 } });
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

/** Asks for the microphone now (when push to talk is turned on), so the first press does not stop at the browser's prompt. */
export async function askMic(): Promise<void> {
  if (isMock || !secureNow() || !hasMedia()) return; // off the secure page the switch's text explains it
  try {
    const s = await navigator.mediaDevices.getUserMedia({ audio: true });
    s.getTracks().forEach((t) => t.stop());
    ptt.micDenied = false;
  } catch (e) {
    if (e instanceof DOMException && (e.name === 'NotAllowedError' || e.name === 'SecurityError')) { ptt.micDenied = true; toast('Microphone blocked: allow it in the browser settings', 'error'); }
  }
}

// Follows the browser's microphone permission, so allowing it in the site settings works without a reload.
if (!isMock && typeof navigator !== 'undefined' && navigator.permissions?.query) {
  navigator.permissions.query({ name: 'microphone' as PermissionName }).then((p) => {
    const follow = () => { if (p.state === 'denied') ptt.micDenied = true; else if (p.state === 'granted') ptt.micDenied = false; };
    follow();
    p.onchange = follow;
  }).catch(() => { /* this browser cannot report it: a reload picks it up */ });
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
  if (check.running) { onCheckAudio(x); return; } // the mic check: measured here, never sent
  if (!ptt.keyed || !ds) return; // never send while unkeyed
  applyMicGain(x, mic.gainDb);
  lastLevel = Math.max(lastLevel, micLevel(x));
  for (const f of framer.push(ds.process(x))) {
    if (!sendBinary(f)) { release(false); return; }
  }
}

// ---- The mic check: the same capture, kept in the page for CHECK_SECONDS. The gain of the slider is in it, so the result is what would be sent.
function onCheckAudio(x: Float32Array): void {
  applyMicGain(x, mic.gainDb);
  checkBlocks.push(x.slice());
  check.level = decay(check.level, micLevel(x), 50);
}

/** Starts the mic check (a user gesture). Records CHECK_SECONDS, then fills check.result. */
export async function startMicCheck(): Promise<void> {
  if (check.running) return;
  check.result = null;
  const why = checkBlocked({ secure: secureNow(), hasMedia: hasMedia(), micDenied: ptt.micDenied }) || (ptt.slot >= 0 ? 'Release the push-to-talk key first' : '');
  if (why) { check.error = why; return; }
  check.error = '';
  const my = ++checkGen;
  check.running = true; check.left = CHECK_SECONDS; check.level = 0;
  checkBlocks = [];
  try {
    await ensureMic();
    if (my !== checkGen) return;
    checkRate = actx?.sampleRate ?? 8000;
    if (isMock) mockCheckAudio(my);
  } catch (e) {
    if (my !== checkGen) return;
    stopMicCheck(false);
    check.error = ptt.micDenied ? 'Microphone blocked: allow it in the browser settings' : e instanceof Error && e.message ? e.message : 'The microphone could not be opened';
    return;
  }
  const t0 = Date.now();
  clearInterval(checkTimer);
  checkTimer = setInterval(() => {
    check.left = Math.max(0, Math.ceil(CHECK_SECONDS - (Date.now() - t0) / 1000));
    if (Date.now() - t0 >= CHECK_SECONDS * 1000) stopMicCheck(true);
  }, 100);
}

/** Ends the mic check (the take is judged when `finish`) and lets go of the mic. */
export function stopMicCheck(finish = false): void {
  if (!check.running) return;
  checkGen++;
  clearInterval(checkTimer); clearInterval(mockCheck);
  check.running = false; check.level = 0; check.left = 0;
  if (finish) {
    const speech = speechLevel(checkBlocks, checkRate);
    check.result = { speech, clip: clipped(checkBlocks), gainDb: mic.gainDb, auto: mic.autoGain };
  }
  checkBlocks = [];
  if (ptt.slot < 0) releaseMic();
}

/** Moves the slider to what the last check's verdict (judged by the card against the node's target) asked for. Returns whether it moved. */
export function applyCheck(v: Verdict | null): boolean {
  if (!v || v.kind === 'good' || v.gainDb === mic.gainDb) return false;
  setMicGain(v.gainDb);
  check.result = null; // the take no longer matches the gain: check again
  return true;
}

/** Demo without a mic: a voice-like take, quiet (about -46 dBov before the slider) so the check has something to say. */
function mockCheckAudio(my: number): void {
  let t = 0;
  mockCheck = setInterval(() => {
    if (my !== checkGen) return;
    const x = new Float32Array(160);
    const speaking = (t % 1.6) < 1.1, a = speaking ? 0.0071 * (0.7 + 0.3 * Math.sin(t * 9)) / 0.85 : 0.0002;
    for (let i = 0; i < x.length; i++) x[i] = a * Math.sin(2 * Math.PI * 220 * (t + i / 8000) + 3 * Math.sin(2 * Math.PI * 3 * t));
    t += 0.02;
    onAudio(x);
  }, 20);
}

/** Sends at the rate the node takes on this link (its state message says it, after the key and about once a second). */
function setRate(rate: number): void {
  if (!ptt.keyed || framer.rate === rate) return;
  framer = new Framer(framer.slot, rate);
  if (actx) ds = new Downsampler(actx.sampleRate, rate);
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
  if (ptt.slot >= 0 || !pttArmed(slot)) return;
  stopMicCheck(false); // the key rides on the Listen socket: Listen must be on for the tile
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
  stopMicCheck(false);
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
  if (m.ptt === 'tx') { setRate(m.rate === WIDE_RATE ? WIDE_RATE : RATE); ptt.server = m; if (m.left !== undefined) ptt.left = m.left; return; }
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
  return availability({ enabled, secure: secureNow(), hasMedia: hasMedia(), listening: listen.slot === slot, armed: !auto.on || auto.ptt, micDenied: ptt.micDenied, busy: mine ? null : busy, server: mine ? ptt.server : null, keyed: mine && ptt.keyed });
}
