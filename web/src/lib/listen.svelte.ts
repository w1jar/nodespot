// Listen: play the node's audio in this browser (docs/API.md "Listen in the
// browser"). One WebSocket and one AudioContext serve the one tile that is
// being listened to; starting another tile switches to it. Nothing starts by
// itself: the AudioContext is created in the click (autoplay rules) and the
// only the tile is remembered (sessionStorage) so that a reload offers one tap to resume (listen.resume).
import { api } from './api';
import { backoff, clampLevel, decay, FRAME, ListenStats, listenURL, meterTarget, parseFrame, parseSaved, parseVolume, Player, RATE, SAVED_KEY, STATS_EVERY_MS, VOLUME_KEY, wanted } from './listen';
import listenWorkletUrl from './listenworklet.ts?worker&url';
import { oneListener, openTabChannel } from './listentabs';
import { app } from './store.svelte';
import { toast, toastError } from './toast.svelte';

export const listen = $state({
  /** The tile that is heard: 1 or 2 (a timeslot), 0 (the one tile of a single-slot radio), -1 nobody. */
  slot: -1,
  /** 'connecting' until the first audio path is up (and again while reconnecting), then 'on'. */
  status: 'off' as 'off' | 'connecting' | 'on',
  /** The level of what is being played out, 0..1, for the meter (falls with a ~150 ms release). */
  level: 0,
  /** After a page reload: the tile that was heard before, offered as "tap to resume" (-1 none). Nothing plays until it is tapped. */
  resume: -1,
});

/** Auto Listen keeps the audio path open and follows the tiles (ListenKeeper picks the tile); Arm PTT keeps PTT armed while it hops. Per page load only: a reload starts with both off. */
export const auto = $state({ on: false, ptt: false });

/** The tile's PTT is armed: Listen plays on it and, under Auto Listen, Arm PTT is on (without Auto Listen, Listen on the tile arms it). */
export const pttArmed = (slot: number): boolean => listen.slot === slot && (auto.on ? auto.ptt : true);

/** The browser Listen volume (header control): level 0..1 and mute, remembered in localStorage. */
export const volume = $state((() => {
  try { return parseVolume(localStorage.getItem(VOLUME_KEY)); } catch { return { level: 1, muted: false }; }
})());

function applyVolume(): void {
  if (!gain || !ctx) return;
  gain.gain.setTargetAtTime(volume.muted ? 0 : volume.level, ctx.currentTime, 0.02); // a short ramp: no clicks
}

function saveVolume(): void {
  try { localStorage.setItem(VOLUME_KEY, JSON.stringify({ level: volume.level, muted: volume.muted })); } catch { /* storage blocked: not remembered */ }
}

export function setVolume(level: number): void { volume.level = clampLevel(level); saveVolume(); applyVolume(); }
export function setMuted(m: boolean): void { volume.muted = m; saveVolume(); applyVolume(); }

function save(slot: number): void {
  try { if (slot >= 0) sessionStorage.setItem(SAVED_KEY, String(slot)); else sessionStorage.removeItem(SAVED_KEY); } catch { /* storage blocked: no resume */ }
}

/** Once, after the page loads: offers the tile saved before the reload for a tap, when it is still listenable (`slots`). The audio is not started. */
export function offerResume(slots: number[]): void {
  let saved = -1;
  try { saved = parseSaved(sessionStorage.getItem(SAVED_KEY)); } catch { /* storage blocked */ }
  if (saved < 0 || listen.status !== 'off') return; // the audio path is open (Listen or Auto Listen): no offer
  if (slots.includes(saved)) listen.resume = saved; else save(-1);
}

/** Drops the offer to resume (the tile went away or the saved tile is no longer listenable). */
export function dropResume(): void {
  if (listen.resume >= 0) { listen.resume = -1; save(-1); }
}

let ctx: AudioContext | null = null;
let player: Player | null = null; // plain http: the player runs here, pulled by the ScriptProcessorNode
let proc: ScriptProcessorNode | null = null;
let node: AudioWorkletNode | null = null; // secure context: the player runs in the worklet
let remote = { played: [] as number[], buffered: 0 }; // what the worklet last reported
let remoteCounts: ((c: ReturnType<Player['takeCounts']>) => void) | null = null;
let gain: GainNode | null = null;
let ws: WebSocket | null = null;
let timer: ReturnType<typeof setTimeout> | undefined;
let raf = 0;
let lastTick = 0;
let tries = 0, gen = 0;
let mock: ReturnType<typeof setInterval> | undefined;
let statsTimer: ReturnType<typeof setInterval> | undefined;
let stats = new ListenStats();

/** Push-to-talk rides this socket: it gets the node's text messages and says when the socket is gone. */
export const hooks: { text?: (t: string) => void; closed?: () => void } = {};

/** Sends a binary message on the Listen socket; false when it is not open (the message is dropped). */
export function sendBinary(data: Uint8Array): boolean {
  if (isMock) return listen.status === 'on';
  if (!ws || ws.readyState !== WebSocket.OPEN) return false;
  ws.send(data as Uint8Array<ArrayBuffer>);
  return true;
}

const isMock = import.meta.env.VITE_MOCK === '1';

// Only one tab of this browser listens: starting here stops the others (and their resume offers, see stopListen).
const announceListen = oneListener(openTabChannel(), crypto.randomUUID?.() ?? String(Math.random()), () => listen.status !== 'off', () => { stopListen(); dropResume(); });

export function listening(slot: number): boolean { return listen.slot === slot; }

/** Starts listening to a tile, or stops when it already is the one. Call it from a click. */
export function toggleListen(slot: number): void {
  if (listen.slot === slot) { stopListen(); return; }
  listen.resume = -1;
  if (listen.status !== 'off') { listen.slot = slot; save(slot); return; } // switch the tile (or bind one under Auto Listen); the audio path stays
  if (!app.pttOn && !pttNoticeShown) { pttNoticeShown = true; toast('Listening, PTT is not enabled in Settings', 'info'); }
  void start(slot);
}

/** Auto Listen on or off. Call it from a click: turning it on opens the audio path with no tile bound (slot -1 plays nothing) when Listen is off; turning it off stops Listen. */
export function setAuto(on: boolean): void {
  if (!on) { stopListen(); return; } // stopListen also clears auto.on and auto.ptt
  auto.on = true;
  if (listen.status === 'off') void start(-1);
}

/** Arm PTT on or off (only meaningful while Auto Listen is on). */
export function setArmPtt(on: boolean): void { auto.ptt = auto.on && on; }

/** Auto Listen: drop what the browser still has buffered (up to ~0.6 s of the old audio) after a mode/target change. */
export function flushAudio(): void {
  if (player) player.flush();
  else node?.port.postMessage({ type: 'flush' });
}

/** Binds the heard tile under Auto Listen (-1 unbinds); the audio path stays open. */
export function bindTile(slot: number): void { listen.slot = slot; save(slot); }

/** The "PTT is off" notice is shown once per page load. */
let pttNoticeShown = false;

async function start(slot: number): Promise<void> {
  const my = ++gen;
  announceListen();
  listen.slot = slot; // -1 under Auto Listen: the path opens with no tile bound
  listen.resume = -1;
  save(slot);
  listen.status = 'connecting';
  try {
    // Two paths. On a secure context (https, localhost) an AudioWorkletNode runs the jitter buffer on the audio
    // thread. On plain http (the node is often served that way) AudioWorklet does not exist, so a ScriptProcessorNode
    // pulls from the same jitter buffer on the main thread (deprecated, but the only choice there).
    const AC = window.AudioContext ?? (window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext;
    if (!AC) throw new Error('this browser has no Web Audio');
    const c = new AC({ latencyHint: 'interactive' });
    ctx = c;
    void c.resume();
    gain = c.createGain();
    gain.gain.value = volume.muted ? 0 : volume.level;
    gain.connect(c.destination);
    remote = { played: [], buffered: 0 };
    let worklet = false;
    if (window.isSecureContext && c.audioWorklet) {
      try {
        await c.audioWorklet.addModule(listenWorkletUrl);
        if (my !== gen) return; // stopped or restarted meanwhile: stopListen has closed this context
        node = new AudioWorkletNode(c, 'listen-player', { numberOfInputs: 0, numberOfOutputs: 1, outputChannelCount: [1], processorOptions: { rate: c.sampleRate } });
        node.port.onmessage = (e: MessageEvent) => {
          const d = e.data as { played: number[]; buffered: number; counts?: ReturnType<Player['takeCounts']> };
          remote = { played: d.played, buffered: d.buffered };
          if (d.counts) remoteCounts?.(d.counts);
        };
        node.connect(gain);
        worklet = true;
      } catch (e) {
        if (my !== gen) return;
        console.warn('Listen: AudioWorklet failed, using ScriptProcessorNode', e);
        node = null;
      }
    }
    if (!worklet) {
      player = new Player(c.sampleRate);
      proc = c.createScriptProcessor(2048, 1, 1);
      const pl = player;
      proc.onaudioprocess = (e) => pl.pull(e.outputBuffer.getChannelData(0));
      proc.connect(gain);
    }
  } catch (e) {
    if (my !== gen) return;
    stopListen();
    toastError(e instanceof Error ? new Error('Could not start the audio: ' + e.message) : e);
    return;
  }
  lastTick = performance.now();
  const tick = () => {
    const now = performance.now(), dt = now - lastTick;
    lastTick = now;
    // The meter follows what the player plays out (silence once the buffer is dry), and fall with the time elapsed.
    listen.level = decay(listen.level, meterTarget(player?.played ?? remote.played), dt);
    raf = requestAnimationFrame(tick);
  };
  raf = requestAnimationFrame(tick);
  stats = new ListenStats();
  // The stats line is for debugging: off unless localStorage.listenDebug is set (read once, when Listen starts).
  let debug = false;
  try { debug = !!localStorage.getItem('listenDebug'); } catch { /* storage blocked: stay quiet */ }
  if (debug) {
    statsTimer = setInterval(() => {
      if (!ctx) return;
      if (player) console.info(stats.line(ctx.sampleRate, STATS_EVERY_MS / 1000, player.takeCounts(), player.buffered));
      else if (node) {
        // The worklet counts on its side: ask, and print the line when the counts come back with the next report.
        const rate = ctx.sampleRate;
        remoteCounts = (c) => { remoteCounts = null; console.info(stats.line(rate, STATS_EVERY_MS / 1000, c, remote.buffered)); };
        node.port.postMessage({ type: 'stats' });
      }
    }, STATS_EVERY_MS);
  }
  if (isMock) { startMock(); return; }
  void connect(my);
}

async function connect(my: number): Promise<void> {
  let ticket: string;
  try { ticket = (await api.audioTicket()).ticket; } catch (e) {
    if (my !== gen) return;
    return retry(my, e);
  }
  if (my !== gen) return;
  const sock = new WebSocket(listenURL(location, ticket));
  sock.binaryType = 'arraybuffer';
  ws = sock;
  sock.onopen = () => { if (my === gen) { tries = 0; listen.status = 'on'; } };
  sock.onmessage = (ev) => {
    if (my !== gen) return;
    if (ev.data instanceof ArrayBuffer) play(ev.data); else if (typeof ev.data === 'string') hooks.text?.(ev.data);
  };
  sock.onclose = () => { if (my === gen) { hooks.closed?.(); retry(my, null); } };
}

function retry(my: number, err: unknown): void {
  ws = null;
  listen.status = 'connecting';
  if (err && tries === 0) toastError(err);
  timer = setTimeout(() => { if (my === gen) void connect(my); }, backoff(++tries));
}

function play(buf: ArrayBuffer): void {
  const f = parseFrame(buf);
  if (!f || !(player || node)) return;
  stats.recv(f.slot);
  if (!wanted(f.slot, listen.slot)) return;
  feed(f.pcm);
}

function feed(pcm: Float32Array): void {
  if (player) player.push(pcm);
  else node?.port.postMessage(pcm, [pcm.buffer]); // pcm is not reused by the callers
}

/** Demo without a server: a soft voice-like sound while "listening". */
function startMock(): void {
  listen.status = 'on';
  let n = 0, phase = 0;
  mock = setInterval(() => {
    const talking = n % 200 < 150; // 3 s of sound, then a 1 s pause: cycles of 4 s
    const pcm = new Float32Array(FRAME);
    for (let i = 0; i < FRAME; i++) {
      const k = n * FRAME + i;
      phase += 2 * Math.PI * (130 + 25 * Math.sin(2 * Math.PI * 0.7 * k / RATE)) / RATE;
      const env = 0.5 + 0.5 * Math.sin(2 * Math.PI * 3.5 * k / RATE);
      pcm[i] = talking ? 0.08 * env * (Math.sin(phase) + 0.5 * Math.sin(2 * phase) + 0.3 * Math.sin(3 * phase)) : 0;
    }
    n++;
    if (listen.slot >= 0) feed(pcm); // unbound (Auto Listen waiting for a call): silence
  }, 20);
}

/** Stops the audio and closes everything. */
export function stopListen(): void {
  gen++;
  hooks.closed?.();
  clearTimeout(timer);
  cancelAnimationFrame(raf);
  clearInterval(mock);
  clearInterval(statsTimer);
  const w = ws;
  ws = null;
  if (w) { w.onclose = null; w.close(); }
  if (proc) proc.onaudioprocess = null;
  proc?.disconnect();
  proc = null;
  gain?.disconnect();
  gain = null;
  player = null;
  if (node) { node.port.onmessage = null; node.port.close(); node.disconnect(); }
  node = null;
  remoteCounts = null;
  remote = { played: [], buffered: 0 };
  void ctx?.close();
  ctx = null;
  tries = 0;
  listen.slot = -1;
  auto.on = auto.ptt = false; // the header never shows Auto Listen on with no audio path
  listen.status = 'off';
  listen.level = 0;
  listen.resume = -1;
  save(-1);
}
