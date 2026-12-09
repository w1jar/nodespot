// Listen: play the node's audio in this browser (docs/API.md "Listen in the
// browser"). One WebSocket and one AudioContext serve the one tile that is
// being listened to; starting another tile switches to it. Nothing starts by
// itself: the AudioContext is created in the click (autoplay rules) and the
// volume is the only thing remembered.
import { api } from './api';
import { backoff, BARS, BAR_FRAMES, barTargets, FRAME, level, listenURL, loadVolume, meterStep, parseFrame, Player, RATE, saveVolume, wanted } from './listen';
import { toastError } from './toast.svelte';

export const listen = $state({
  /** The tile that is heard: 1 or 2 (a timeslot), 0 (the one tile of a single-slot radio), -1 nobody. */
  slot: -1,
  /** 'connecting' until the first audio path is up (and again while reconnecting), then 'on'. */
  status: 'off' as 'off' | 'connecting' | 'on',
  /** The bars: the level of the last 300 ms of what plays, 0..1 each, in five time slices (the newest on the right). */
  bars: Array<number>(BARS).fill(0),
  volume: loadVolume(),
});

let ctx: AudioContext | null = null;
let player: Player | null = null;
let proc: ScriptProcessorNode | null = null;
let gain: GainNode | null = null;
let ws: WebSocket | null = null;
let timer: ReturnType<typeof setTimeout> | undefined;
let raf = 0;
let hist: number[] = [];
let tries = 0, gen = 0;
let mock: ReturnType<typeof setInterval> | undefined;

const isMock = import.meta.env.VITE_MOCK === '1';

export function listening(slot: number): boolean { return listen.slot === slot; }

/** Starts listening to a tile, or stops when it already is the one. Call it from a click. */
export function toggleListen(slot: number): void {
  if (listen.slot === slot) { stopListen(); return; }
  if (listen.slot >= 0) { listen.slot = slot; return; } // switch the tile; the audio path stays
  void start(slot);
}

export function setVolume(v: number): void {
  listen.volume = Math.min(1, Math.max(0, v));
  if (gain) gain.gain.value = listen.volume ** 2;
  saveVolume(listen.volume);
}

async function start(slot: number): Promise<void> {
  const my = ++gen;
  listen.slot = slot;
  listen.status = 'connecting';
  try {
    // No AudioWorklet: it needs a secure context and the node is often served over plain http.
    const AC = window.AudioContext ?? (window as unknown as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext;
    if (!AC) throw new Error('this browser has no Web Audio');
    ctx = new AC({ latencyHint: 'interactive' });
    void ctx.resume();
    gain = ctx.createGain();
    gain.gain.value = listen.volume ** 2;
    gain.connect(ctx.destination);
    // A pull model (ScriptProcessorNode, which also works over http) fed from a jitter buffer.
    player = new Player(ctx.sampleRate);
    proc = ctx.createScriptProcessor(2048, 1, 1);
    const pl = player;
    proc.onaudioprocess = (e) => pl.pull(e.outputBuffer.getChannelData(0));
    proc.connect(gain);
  } catch (e) {
    if (my !== gen) return;
    stopListen();
    toastError(e instanceof Error ? new Error('Could not start the audio: ' + e.message) : e);
    return;
  }
  const tick = () => {
    const t = barTargets(hist);
    listen.bars = listen.bars.map((b, i) => meterStep(b, t[i]));
    raf = requestAnimationFrame(tick);
  };
  raf = requestAnimationFrame(tick);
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
  sock.onmessage = (ev) => { if (my === gen && ev.data instanceof ArrayBuffer) play(ev.data); };
  sock.onclose = () => { if (my === gen) retry(my, null); };
}

function retry(my: number, err: unknown): void {
  ws = null;
  listen.status = 'connecting';
  if (err && tries === 0) toastError(err);
  timer = setTimeout(() => { if (my === gen) void connect(my); }, backoff(++tries));
}

function play(buf: ArrayBuffer): void {
  const f = parseFrame(buf);
  if (!f || !player || !wanted(f.slot, listen.slot)) return;
  feed(f.pcm);
}

function feed(pcm: Float32Array): void {
  if (!player) return;
  hist.push(level(pcm));
  if (hist.length > BARS * BAR_FRAMES) hist.shift();
  player.push(pcm);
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
    feed(pcm);
  }, 20);
}

/** Stops the audio and closes everything. */
export function stopListen(): void {
  gen++;
  clearTimeout(timer);
  cancelAnimationFrame(raf);
  clearInterval(mock);
  const w = ws;
  ws = null;
  if (w) { w.onclose = null; w.close(); }
  if (proc) proc.onaudioprocess = null;
  proc?.disconnect();
  proc = null;
  gain?.disconnect();
  gain = null;
  player = null;
  void ctx?.close();
  ctx = null;
  hist = [];
  tries = 0;
  listen.slot = -1;
  listen.status = 'off';
  listen.bars = Array<number>(BARS).fill(0);
}
