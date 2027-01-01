// The message of a connect: one toast from "connecting to" to "connected to" or why not. Every button that connects goes through connectTo.
import { untrack } from 'svelte';
import { app } from './store.svelte';
import { changeToast, dismiss, toast } from './toast.svelte';
import { fateOf, statusOf, taken, type Want } from './connectwatch';
import { modeTitle, needsVocoder } from './modes';
import { tsName } from './hatsplit';
import { vocoder } from './vocoder.svelte';
import type { NodeJSON } from './types';

/** With no answer for this long the message says so; the tile keeps showing the state, and the message comes back when it links. */
const SLOW_MS = 30000;
/** The status on the page can still be the one from before the connect: until it has shown the connect, "gone" must hold this long. */
const GONE_MS = 1500;

interface Watch extends Want { key: number; toast: number; label: string; since: string; asked: boolean; /** The status on the page has shown this connect. */ seen?: boolean; slow?: ReturnType<typeof setTimeout>; gone?: ReturnType<typeof setTimeout> }
const watches = new Map<number, Watch>(); // by timeslot (0: none)
const shown = new Map<number, number>(); // the last message of each: a new connect takes its place

const text = (w: Watch, what: string) => `${modeTitle(w.mode, app.modes)}: ${what} ${w.label}${w.radioSlot || w.slot ? ` on ${tsName(w.radioSlot || w.slot || 0)}` : ''}`;

function end(w: Watch) {
  clearTimeout(w.slow); clearTimeout(w.gone);
  if (watches.get(w.key) === w) watches.delete(w.key);
}

function look(w: Watch, node: NodeJSON | null) {
  const f = fateOf(node, w, w.since);
  if (f.kind !== 'gone') { clearTimeout(w.gone); w.gone = undefined; }
  if (f.kind === 'connected') {
    end(w);
    changeToast(w.toast, text(w, 'connected to'), 'ok');
    if (needsVocoder(app.modes.find((m) => m.name === w.mode), vocoder.status, app.node?.radio.preset, app.node?.vocoder)) toast('No voice without a vocoder: see Settings, Vocoders.', 'info', 7000);
  } else if (f.kind === 'failed') {
    end(w);
    changeToast(w.toast, text(w, 'could not connect to') + (f.why ? `: ${f.why}` : ''), 'error');
  } else if (f.kind === 'wait') {
    w.seen ||= node === app.node;
  } else if (f.kind === 'gone') {
    w.gone ??= setTimeout(() => { end(w); dismiss(w.toast); }, w.seen ? 0 : GONE_MS);
  }
}

$effect.root(() => { $effect(() => { const n = app.node; untrack(() => { for (const w of [...watches.values()]) if (w.asked) look(w, n); }); }); });

/** Runs `select` (the request that connects) and shows what becomes of it. It throws what the request throws; the message is then gone. */
export async function connectTo(want: Want, label: string, select: () => Promise<NodeJSON>): Promise<void> {
  const k = want.radioSlot || want.slot || 0, old = watches.get(k);
  if (old) end(old);
  dismiss(shown.get(k) ?? 0);
  const w: Watch = { ...want, key: k, toast: 0, label, since: '', asked: false };
  w.toast = toast(text(w, 'connecting to'), 'busy', 0);
  shown.set(k, w.toast);
  watches.set(k, w);
  try {
    const n = await select();
    if (watches.get(k) !== w) return;
    w.asked = true;
    w.since = statusOf(n, w)?.since ?? '';
    Object.assign(w, taken(n, w));
    w.slow = setTimeout(() => changeToast(w.toast, text(w, 'no answer yet from') + ', still trying', 'info'), SLOW_MS);
    look(w, n);
    if (watches.get(k) === w) look(w, app.node); // the page may have it already
  } catch (e) { end(w); dismiss(w.toast); throw e; }
}
