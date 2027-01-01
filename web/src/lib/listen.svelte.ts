// Listen: play the node's audio in this browser (docs/API.md "Listen in the
// browser"). One WebSocket and one AudioContext serve the one tile that is
// being listened to; ListenKeeper binds it and follows it. Nothing starts by
// itself: the AudioContext is created in the click (autoplay rules), and a
// page reload starts with Listen off.
import { api } from './api';
import { backoff, Booster, FRAME, HEDGE_MS, ListenStats, listenURL, MAX_TRIES, meterStep, meterTarget, parseFrame, Player, RATE, STATS_EVERY_MS, TRY_MS, wanted, within, WORKLET_MS } from './listen';
import listenWorkletUrl from './listenworklet.ts?worker&url';
import { oneListener, openTabChannel } from './listentabs';
import { playBoost, playGain } from './audioprefs';
import { audio } from './audioprefs.svelte';
import { app } from './store.svelte';
import { toast, toastError } from './toast.svelte';

export const listen = $state({
  /** The tile that is heard: 1 or 2 (a timeslot), 0 (the one tile of a single-slot radio), -1 none (nothing is connected there: Listen waits). */
  slot: -1,
  /** The timeslot Listen is on, also while nothing is connected on it; 0 on a radio without timeslots. */
  only: 0,
  /** 'connecting' until the first audio path is up (and again while reconnecting), then 'on'. */
  status: 'off' as 'off' | 'connecting' | 'on',
  /** The level of what is being played out, 0..1, for the meter (it glides, see meterStep). */
  level: 0,
  /** Whether the open socket asked for 48 kHz audio ("HD in Listen"); null with no socket. */
  wide: null as boolean | null,
});

/** The timeslot picked last in this browser, on the map or in the Listen bar; 0 when none was. */
const SLOT_KEY = 'nodespot-map-slot';
export function savedSlot(): number { try { const n = Number(localStorage.getItem(SLOT_KEY)); return n === 1 || n === 2 ? n : 0; } catch { return 0; } }
/** Puts Listen on a timeslot (ListenKeeper binds its tile), and remembers it. */
export function pickSlot(slot: number): void { listen.only = slot; try { localStorage.setItem(SLOT_KEY, String(slot)); } catch { /* storage blocked */ } }

let ctx: AudioContext | null = null;
let player: Player | null = null; // plain http: the player runs here, pulled by the ScriptProcessorNode
let booster: Booster | null = null; // the volume above 100%, next to it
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
let pathUp = false; // the audio path is built: with the socket open, Listen is on
let endRound: (() => void) | null = null; // drops the tries that are still connecting
let clicked = 0, firstSound = false; // when Listen was turned on, and whether audio has come since (for the console)
let refused = 0; // connections in a row that the node closed at once: every place is taken
let mock: ReturnType<typeof setInterval> | undefined;
let statsTimer: ReturnType<typeof setInterval> | undefined;
let stats = new ListenStats();

/** Push-to-talk rides this socket: it gets the node's text messages and says when the socket is gone. */
export const hooks: { text?: (t: string) => void; closed?: () => void } = {};

/** The socket is open (in the demo: always): a key can be sent. While it is opened again for "HD in Listen", status stays 'on'. */
export const socketOpen = (): boolean => isMock || ws?.readyState === WebSocket.OPEN;

/** Sends a binary message on the Listen socket; false when it is not open (the message is dropped). */
export function sendBinary(data: Uint8Array): boolean {
  if (isMock) return listen.status === 'on';
  if (!ws || ws.readyState !== WebSocket.OPEN) return false;
  ws.send(data as Uint8Array<ArrayBuffer>);
  return true;
}

const isMock = import.meta.env.VITE_MOCK === '1';

// Only one tab of this browser listens: starting here stops the others (see stopListen).
const announceListen = oneListener(openTabChannel(), crypto.randomUUID?.() ?? String(Math.random()), () => listen.status !== 'off', stopListen);

/** Starts Listen on a timeslot (0: a radio without them). Call it from a click. ListenKeeper binds the tile and follows its mode and target. */
export function startListen(slot: number): void {
  listen.only = slot;
  if (listen.status === 'off') void start();
}

/** Opens the socket again, for a changed "HD in Listen": the node takes it in the URL only. The audio path and the status stay. Not while a key is held (ListenKeeper). */
export function reopen(): void {
  const w = ws;
  if (!w) return; // connecting: that try reads the setting itself, and is looked at again once it is open
  ws = null;
  listen.wide = null;
  w.onopen = w.onclose = w.onmessage = null;
  w.close();
  tries = refused = 0;
  connect(gen);
}

/** Drop what the browser still has buffered (up to ~0.6 s of the old audio) after a mode/target change. */
export function flushAudio(): void {
  if (player) player.flush();
  else node?.port.postMessage({ type: 'flush' });
}

/** Binds the heard tile (-1: none); the audio path stays open. */
export function bindTile(slot: number): void { listen.slot = slot; }

/** The volume and the mute of the audio panel, on what plays now. */
export function applyVolume(): void {
  if (ctx && gain) gain.gain.setTargetAtTime(playGain(audio), ctx.currentTime, 0.02); // no click
  if (booster) booster.boost = playBoost(audio);
  else node?.port.postMessage({ type: 'boost', boost: playBoost(audio) });
}

type SinkContext = AudioContext & { setSinkId?: (id: string) => Promise<void>; sinkId?: unknown };
/** Plays Listen on the chosen speaker. One that is gone plays on the default instead, and says so; the choice stays for when it is back. */
export async function applyOutput(): Promise<void> {
  const c = ctx as SinkContext | null, id = audio.outId;
  if (!c?.setSinkId || (!id && !c.sinkId)) return;
  try { await c.setSinkId(id); } catch {
    if (ctx !== c || audio.outId !== id) return; // stopped or chosen again meanwhile
    toast(`${audio.outName || 'The chosen speaker'} is not available: playing on the system default`, 'error');
    if (c.sinkId) await c.setSinkId('').catch(() => {});
  }
}

async function start(): Promise<void> {
  const my = ++gen;
  announceListen();
  listen.slot = -1; // ListenKeeper binds the tile
  listen.status = 'connecting';
  pathUp = false; refused = 0;
  clicked = performance.now(); firstSound = false;
  // The connection does not wait for the audio path: whichever is slower decides when the sound starts, not the sum.
  if (!isMock) connect(my);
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
    gain.gain.value = playGain(audio);
    void applyOutput();
    gain.connect(c.destination);
    remote = { played: [], buffered: 0 };
    let worklet = false;
    if (window.isSecureContext && c.audioWorklet) {
      try {
        await within(c.audioWorklet.addModule(listenWorkletUrl), WORKLET_MS, 'the audio worklet');
        if (my !== gen) return; // stopped or restarted meanwhile: stopListen has closed this context
        node = new AudioWorkletNode(c, 'listen-player', { numberOfInputs: 0, numberOfOutputs: 1, outputChannelCount: [1], processorOptions: { rate: c.sampleRate, boost: playBoost(audio) } });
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
      // 85 ms at 48 kHz: this runs on the page's thread, and with 2048 a page busy for about 50 ms already made a click.
      proc = c.createScriptProcessor(4096, 1, 1);
      const pl = player, bo = booster = new Booster(c.sampleRate, playBoost(audio));
      proc.onaudioprocess = (e) => { const out = e.outputBuffer.getChannelData(0); pl.pull(out); bo.process(out); };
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
    // The meter follows what the player plays out (silence once the buffer is dry), and moves by the time elapsed.
    listen.level = meterStep(listen.level, meterTarget(player?.played ?? remote.played), dt);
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
  pathUp = true;
  if (ws?.readyState === WebSocket.OPEN) listen.status = 'on';
}

const since = () => Math.round(performance.now() - clicked);

/** Opens the socket: up to MAX_TRIES tries side by side (HEDGE_MS), of which the first to open is used. When all have failed, retry() starts over. */
function connect(my: number): void {
  let started = 0, live = 0, over = false, gotTicket = false;
  let next: ReturnType<typeof setTimeout> | undefined;
  const drops = new Set<() => void>();
  const end = () => { over = true; clearTimeout(next); for (const d of drops) d(); drops.clear(); if (endRound === end) endRound = null; };
  endRound?.();
  endRound = end;

  async function attempt(): Promise<void> {
    const n = ++started;
    live++;
    clearTimeout(next);
    if (n === MAX_TRIES && !gotTicket) toast('Listen cannot get through. With many nodespot tabs open, close some of them.', 'error');
    if (n < MAX_TRIES) next = setTimeout(() => void attempt(), HEDGE_MS);
    const stop = new AbortController();
    let sock: WebSocket | null = null;
    const drop = () => { clearTimeout(limit); stop.abort(); if (sock) { sock.onopen = sock.onclose = null; sock.close(); } };
    const fail = (err: unknown, why = '') => {
      if (over || !drops.delete(drop)) return;
      drop();
      if (--live === 0) { end(); retry(my, err, why); }
    };
    const limit = setTimeout(() => fail(null, `no connection after ${TRY_MS / 1000} s`), TRY_MS);
    drops.add(drop);
    let ticket: string;
    try { ticket = (await api.audioTicket(stop.signal)).ticket; } catch (e) { fail(e); return; }
    if (over || !drops.has(drop)) return;
    gotTicket = true;
    const ticketMs = since();
    const hd = audio.hd;
    const s = sock = new WebSocket(listenURL(location, ticket, hd));
    s.binaryType = 'arraybuffer';
    s.onclose = (ev) => fail(null, `closed (${ev.code}${ev.reason ? ' ' + ev.reason : ''})`);
    s.onopen = () => {
      clearTimeout(limit);
      drops.delete(drop); // this one stays
      end();
      console.info(`Listen: connected after ${since()} ms (ticket ${ticketMs} ms, try ${n})`);
      use(my, s, hd);
    };
  }
  void attempt();
}

/** Plays from an open socket until it closes. */
function use(my: number, sock: WebSocket, hd: boolean): void {
  const openedAt = performance.now();
  ws = sock;
  listen.wide = hd;
  if (pathUp) listen.status = 'on';
  sock.onmessage = (ev) => {
    if (my !== gen) return;
    if (ev.data instanceof ArrayBuffer) play(ev.data); else if (typeof ev.data === 'string') hooks.text?.(ev.data);
  };
  sock.onclose = (ev) => {
    if (my !== gen) return;
    // A connection that is refused as soon as it opens (too many listeners) keeps the waits growing.
    if (performance.now() - openedAt > 5000) tries = refused = 0;
    else if (ev.code === 1013 && ++refused === 2) toast('Listen is full: four browsers are listening. Turn Listen off in one of them.', 'error');
    hooks.closed?.();
    retry(my, null, `closed (${ev.code}${ev.reason ? ' ' + ev.reason : ''})`);
  };
}

function retry(my: number, err: unknown, why = ''): void {
  ws = null;
  listen.wide = null;
  listen.status = 'connecting';
  if (err && tries === 0) toastError(err);
  const ms = backoff(++tries);
  console.warn(`Listen: ${why || (err instanceof Error ? err.message : String(err))}; trying again in ${ms} ms`);
  timer = setTimeout(() => { if (my === gen) connect(my); }, ms);
}

function play(buf: ArrayBuffer): void {
  const f = parseFrame(buf);
  if (!f || !(player || node)) return;
  stats.recv(f.slot);
  if (!wanted(f.slot, listen.slot)) return;
  if (!firstSound) { firstSound = true; console.info(`Listen: first audio from the node after ${since()} ms`); }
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
    if (listen.slot >= 0) feed(pcm); // unbound (nothing is connected): silence
  }, 20);
}

/** Stops the audio and closes everything. */
export function stopListen(): void {
  gen++;
  hooks.closed?.();
  clearTimeout(timer);
  endRound?.();
  cancelAnimationFrame(raf);
  clearInterval(mock);
  clearInterval(statsTimer);
  const w = ws;
  ws = null;
  if (w) { w.onopen = w.onclose = null; w.close(); }
  if (proc) proc.onaudioprocess = null;
  proc?.disconnect();
  proc = null;
  gain?.disconnect();
  gain = null;
  player = booster = null;
  if (node) { node.port.onmessage = null; node.port.close(); node.disconnect(); }
  node = null;
  remoteCounts = null;
  remote = { played: [], buffered: 0 };
  void ctx?.close();
  ctx = null;
  tries = 0;
  listen.slot = -1;
  listen.status = 'off';
  listen.level = 0;
  listen.wide = null;
}
