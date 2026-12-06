// Split timeslots: the actions of the slot cards, shared by the Dashboard (its pinned favorites) and the SplitSlots cards (Dashboard and
// Modes page). One `busy` flag and one slot picker state, so two components never open two dialogs or keep a stale flag.
// The node status and the mode list refresh through the store (SSE `node` events), as for every other action.
import { api } from './api';
import { app } from './store.svelte';
import { toast, toastError } from './toast.svelte';
import { modeTitle, needsVocoder, slotFor, targetBody } from './modes';
import { isSplit, slotChoice, tsName, type SlotNumber, type SlotOption } from './hatsplit';
import { vocoder } from './vocoder.svelte';
import type { Favorite, Target } from './types';

export const slotUi = $state<{ busy: string; pickOpen: boolean; pickFav: Favorite | null; pickOptions: SlotOption[] }>({ busy: '', pickOpen: false, pickFav: null, pickOptions: [] });

export async function unlinkSlot(n: number) {
  if (slotUi.busy) return;
  slotUi.busy = `unlink${n}`;
  try { await api.disconnect(n); toast(`Disconnected TS${n}`); } catch (e) { toastError(e); } finally { slotUi.busy = ''; }
}

/** A favorite whose mode is not running on a slot always asks which slot to run it on (a mode already on a slot just changes its talkgroup). */
export async function tap(f: Favorite) {
  if (slotUi.busy) return;
  const node = app.node;
  if (isSplit(node)) {
    const calls = app.nowcalling?.calls ?? (app.nowcalling?.current ? [app.nowcalling.current] : []);
    const ch = slotChoice(node, f.mode, calls);
    if (ch.kind === 'ask') { slotUi.pickFav = f; slotUi.pickOptions = ch.options; slotUi.pickOpen = true; return; }
    return doTap(f, ch.slot);
  }
  return doTap(f);
}

/** `radioSlot`: Split, the slot the mode goes on (the stored favorite slot is ignored). */
export async function doTap(f: Favorite, radioSlot?: SlotNumber) {
  if (slotUi.busy) return;
  slotUi.busy = String(f.id);
  const sl = radioSlot ?? slotFor(app.modes.find((m) => m.name === f.mode), f.slot);
  try {
    await api.select(f.mode, targetBody(f.target, { ...(f.label && f.label !== f.target ? { name: f.label } : {}), ...(sl ? { slot: sl } : {}) }));
    toast(`${modeTitle(f.mode, app.modes)}: connecting to ${f.label || f.target}${radioSlot ? ` on ${tsName(radioSlot)}` : ''}`);
    if (needsVocoder(app.modes.find((m) => m.name === f.mode), vocoder.status, app.node?.radio.preset)) toast('Connected, but no voice until the AMBE vocoder is installed.', 'info', 7000);
  } catch (e) { toastError(e); } finally { slotUi.busy = ''; }
}

/** The mode picker of a slot card. An empty value stops the slot's mode; the other slot keeps running. */
export async function pickMode(slot: SlotNumber, name: string, el: HTMLSelectElement, was: string) {
  if (slotUi.busy || name === was) return;
  slotUi.busy = `pick${slot}`;
  try { await api.select(name, { slot }); toast(name ? `${modeTitle(name, app.modes)} on ${tsName(slot)}` : `${tsName(slot)} stopped`); } catch (e) { toastError(e); el.value = was; } finally { slotUi.busy = ''; }
}

/** Duplex: disconnect the mode's one target (a mode that does not hold a talkgroup per slot). */
export async function unlinkMode() {
  if (slotUi.busy) return;
  slotUi.busy = 'unlink';
  try { await api.disconnect(); toast('Disconnected'); } catch (e) { toastError(e); } finally { slotUi.busy = ''; }
}

/** Duplex: the mode picker of either card. The mode changes for both slots; an empty value stops it. */
export async function pickModeBoth(name: string, el: HTMLSelectElement, was: string) {
  if (slotUi.busy || name === was) return;
  slotUi.busy = 'pick';
  try { await api.select(name); toast(name ? `${modeTitle(name, app.modes)} is active` : 'No mode is active'); } catch (e) { toastError(e); el.value = was; } finally { slotUi.busy = ''; }
}

/** Duplex: connect a slot to its last talkgroup again. */
export async function reconnectSlot(mode: string, t: Target, slot: number) {
  if (slotUi.busy || !mode) return;
  slotUi.busy = `re${slot}`;
  try { await api.select(mode, targetBody(t.id, { ...(t.name && t.name !== t.id ? { name: t.name } : {}), slot })); toast(`${modeTitle(mode, app.modes)}: connecting to ${t.id} on ${tsName(slot)}`); } catch (e) { toastError(e); } finally { slotUi.busy = ''; }
}
