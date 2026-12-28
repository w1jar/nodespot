// The software AMBE vocoder install status, shared by the mode settings popup and the Dashboard: one load, one poll while an install runs.
import { api } from './api';
import { app, refreshModes, refreshNode } from './store.svelte';
import { toast } from './toast.svelte';
import { quickSetUp, toSettings, vocodersNeeded } from './ambe';
import { VOCODER_ADV_KEYS, withKeys } from './audio';
import { voicelessModes, vocoderBusy, vocoderLastLine } from './modes';
import { isMMDVM } from './mmdvm';
import type { AmbeSettings, ModeInfo, StationAdvanced, Vocoder } from './types';

export const vocoder = $state<{ status: Vocoder | null; firstSeen: number }>({ status: null, firstSeen: 0 });

/** Take a new status; notes the first time a running job was seen and toasts when a job we watched ends. */
export function setVocoder(v: Vocoder) {
  const was = vocoder.status?.job;
  if (v.job === 'running') { if (was !== 'running') { vocoder.firstSeen = Date.now(); } }
  else if (was === 'running') {
    if (v.job === 'done') { toast('AMBE vocoder installed'); void refreshModes().catch(() => {}); }
    else if (v.job === 'failed') { const l = vocoderLastLine(v.jobLog); toast(l ? `Vocoder install failed: ${l}` : 'Vocoder install failed', 'error'); }
  }
  vocoder.status = v;
}

let loading: Promise<void> | null = null;
export function loadVocoder(): Promise<void> {
  return (loading ??= (async () => {
    try { setVocoder(await api.vocoder()); } catch { /* the notice stays hidden when the status is unknown */ } finally { loading = null; }
  })());
}

/** One click for a node without a vocoder: sets up as many software ones as it needs (two while both timeslots are in use), and installs the software.
 * `edited` is what the Vocoders page has that is not saved yet: it is saved with it. */
export async function setUpVocoder(edited?: { settings: AmbeSettings; keys: StationAdvanced }) {
  const [st, station] = await Promise.all([api.ambe(), api.station()]);
  if (!st.running || !st.settings) throw new Error('The AMBE server is not running. See Settings, Vocoders.');
  const now = station.advanced ?? {}, was = st.settings, want = edited?.settings ?? was;
  const had = want.encoders ?? [], a = edited ? withKeys(now, edited.keys, VOCODER_ADV_KEYS) : now;
  const q = quickSetUp(a, had, vocodersNeeded(app.node?.vocoder) > 1);
  const list = toSettings(want.idle, q.encoders), before = toSettings(was.idle, was.encoders ?? []);
  if (JSON.stringify(list) !== JSON.stringify(before)) await api.saveAmbe(list);
  const advanced = withKeys(a, q.keys, VOCODER_ADV_KEYS);
  if (JSON.stringify(advanced) !== JSON.stringify(now)) await api.saveStation({ ...station, advanced });
  if (q.encoders.some((r) => r.type === 'software') && !(vocoder.status?.installed && vocoder.status.active)) await installVocoder();
  else toast('Vocoder set up');
  await refreshNode();
}

/** Start the install; the status poll picks it up from there. */
export async function installVocoder() {
  const v = await api.installVocoder();
  setVocoder(v);
  if (v.job === 'running') toast('Installing the AMBE vocoder…');
}

/** The running modes without voice because the vocoder is missing. */
export const voiceless = (): ModeInfo[] => voicelessModes(app.node, app.modes, vocoder.status);

/** Listen has no digital voice to play: a hat's node says so itself; on any other node a running mode needs the vocoder. */
export const listenNoVocoder = (): boolean => !!app.node?.radio.vocoderMissing || (!isMMDVM(app.node?.radio.preset) && voiceless().length > 0);

const POLL_MS = 2000, SLOW = 15; // while a warning shows, every 15th poll (30 s) looks whether the vocoder came up some other way
let users = 0, ticks = 0;
let timer: ReturnType<typeof setInterval> | undefined;

/** Call from an $effect: loads the status and polls while an install runs (one poll, however many components track it). Returns the cleanup. */
export function trackVocoder(): () => void {
  if (users++ === 0) {
    ticks = 0;
    timer = setInterval(() => {
      const slow = ++ticks % SLOW === 0;
      if (vocoderBusy(vocoder.status) || (slow && (!vocoder.status || voiceless().length > 0))) void loadVocoder();
    }, POLL_MS);
  }
  void loadVocoder();
  return () => { if (--users === 0) clearInterval(timer); };
}
