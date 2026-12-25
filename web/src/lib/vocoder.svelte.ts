// The software AMBE vocoder install status, shared by the mode settings popup and the Dashboard: one load, one poll while an install runs.
import { api } from './api';
import { app, refreshModes } from './store.svelte';
import { toast } from './toast.svelte';
import { voicelessModes, vocoderBusy, vocoderLastLine } from './modes';
import { isMMDVM } from './mmdvm';
import type { ModeInfo, Vocoder } from './types';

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
