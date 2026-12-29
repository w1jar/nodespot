// The actions of the Dashboard's mode cards (every mode, Split timeslots included), its pinned favorites and the mode switch sheet. One `busy` flag and one slot picker state, so two components never open two dialogs or keep a stale flag.
// The node status and the mode list refresh through the store (SSE `node` events), as for every other action.
import { api } from './api';
import { app } from './store.svelte';
import { toast, toastError } from './toast.svelte';
import { modeTitle, needsVocoder, slotFor, targetBody } from './modes';
import { hostSlot, isSplit, slotChoice, tsName, type SlotNumber, type SlotOption } from './hatsplit';
import { vocoder } from './vocoder.svelte';
import { chipAction, chipBackground, chipTargets, firstBackground } from './dashboard';
import { added } from './modeset.svelte';
import type { Favorite, Target } from './types';

export const slotUi = $state<{ busy: string; pickOpen: boolean; pickFav: Favorite | null; pickMode: string; pickOptions: SlotOption[] }>({ busy: '', pickOpen: false, pickFav: null, pickMode: '', pickOptions: [] });

export async function unlinkSlot(n: number) {
  if (slotUi.busy) return;
  slotUi.busy = `unlink${n}`;
  try { await api.disconnect(n); toast(`Disconnected TS${n}`); } catch (e) { toastError(e); } finally { slotUi.busy = ''; }
}

/** A favorite whose mode is not running on a slot always asks which slot to run it on (a mode already on a slot just changes its talkgroup).
 * Returns what doTap does; nothing when it asked. */
export async function tap(f: Favorite): Promise<number | undefined> {
  if (slotUi.busy) return;
  const node = app.node;
  if (isSplit(node)) {
    const calls = app.nowcalling?.calls ?? (app.nowcalling?.current ? [app.nowcalling.current] : []);
    const ch = slotChoice(node, f.mode, calls);
    if (ch.kind === 'ask') { slotUi.pickFav = f; slotUi.pickMode = ''; slotUi.pickOptions = ch.options; slotUi.pickOpen = true; return; }
    return doTap(f, ch.slot);
  }
  return doTap(f);
}

/** `radioSlot`: Split, the slot the mode goes on (the stored favorite slot is ignored). Returns the timeslot it connected on; nothing when it failed or the radio has none. */
export async function doTap(f: Favorite, radioSlot?: SlotNumber): Promise<number | undefined> {
  if (slotUi.busy) return;
  slotUi.busy = String(f.id);
  const sl = radioSlot ?? slotFor(app.modes.find((m) => m.name === f.mode), f.slot);
  try {
    await api.select(f.mode, targetBody(f.target, { ...(f.label && f.label !== f.target ? { name: f.label } : {}), ...(sl ? { slot: sl } : {}) }));
    toast(`${modeTitle(f.mode, app.modes)}: connecting to ${f.label || f.target}${radioSlot ? ` on ${tsName(radioSlot)}` : ''}`);
    if (needsVocoder(app.modes.find((m) => m.name === f.mode), vocoder.status, app.node?.radio.preset, app.node?.vocoder)) toast('Connected, but no voice without a vocoder: see Settings, Vocoders.', 'info', 7000);
    return sl;
  } catch (e) { toastError(e); } finally { slotUi.busy = ''; }
}

/** The mode switch sheet of a card: run `name` on `slot` (Split timeslots; the other slot keeps running) or make it the node's mode (slot 0).
 * An empty name stops the slot's mode (slot 0: no mode is active). True when the node took it. */
export async function switchMode(slot: 0 | SlotNumber, name: string): Promise<boolean> {
  if (slotUi.busy) return false;
  slotUi.busy = `pick${slot}`;
  const stopped = !name && !slot && app.node?.active ? modeTitle(app.node.active, app.modes) : '';
  try {
    const next = !name && !slot ? await stopActive() : (await api.select(name, slot ? { slot } : undefined), '');
    toast(name ? (slot ? `${modeTitle(name, app.modes)} on ${tsName(slot)}` : `${modeTitle(name, app.modes)} is active`) : slot ? `${tsName(slot)} stopped` : next ? `${stopped || 'Mode'} stopped, ${modeTitle(next, app.modes)} is active` : stopped ? `${stopped} stopped` : 'No mode is active');
    if (name && needsVocoder(app.modes.find((m) => m.name === name), vocoder.status, app.node?.radio.preset, app.node?.vocoder)) toast('No voice without a vocoder: see Settings, Vocoders.', 'info', 7000);
    return true;
  } catch (e) { toastError(e); return false; } finally { slotUi.busy = ''; }
}

/** Turn the active mode off (one radio; in Split it idles both slots). A mode running in the background then becomes active, still connected (the first in
 * the mode row, see firstBackground), so the radio is not left on no mode; the stopped mode does not go to the background. Returns that mode, or ''. */
export async function stopActive(): Promise<string> {
  const node = app.node;
  const next = isSplit(node) || !node?.active ? '' : firstBackground(added.names, node, node.active);
  await api.select('');
  if (next) await api.select(next);
  return next;
}

/** Duplex: disconnect the mode's one target (a mode that does not hold a talkgroup per slot). */
export async function unlinkMode() {
  if (slotUi.busy) return;
  slotUi.busy = 'unlink';
  try { await api.disconnect(); toast('Disconnected'); } catch (e) { toastError(e); } finally { slotUi.busy = ''; }
}

/** Duplex: connect a slot to its last talkgroup again. */
export async function reconnectSlot(mode: string, t: Target, slot: number) {
  if (slotUi.busy || !mode) return;
  slotUi.busy = `re${slot}`;
  try { await api.select(mode, targetBody(t.id, { ...(t.name && t.name !== t.id ? { name: t.name } : {}), slot })); toast(`${modeTitle(mode, app.modes)}: connecting to ${t.id} on ${tsName(slot)}`); } catch (e) { toastError(e); } finally { slotUi.busy = ''; }
}

/** A mode chip of the Dashboard's mode row. One radio: make the mode active and reconnect its last target(s) (a duplex hat: each slot's own), or just start it
 * when it has none. Split: ask which timeslot (the slot picker of the favorites), then `chipOnSlot`. A running mode does nothing; a mode not set up is a link, not this. */
export async function chipSwitch(mode: string) {
  if (slotUi.busy) return;
  const m = app.modes.find((x) => x.name === mode);
  if (!m) return;
  const node = app.node, split = isSplit(node);
  const a = chipAction(m, { split, running: split ? hostSlot(node, mode) > 0 : node?.active === mode });
  if (a.kind === 'ask') {
    const calls = app.nowcalling?.calls ?? (app.nowcalling?.current ? [app.nowcalling.current] : []);
    const ch = slotChoice(node, mode, calls);
    if (ch.kind === 'ask') { slotUi.pickFav = null; slotUi.pickMode = mode; slotUi.pickOptions = ch.options; slotUi.pickOpen = true; }
    else await chipOnSlot(mode, ch.slot);
    return;
  }
  if (a.kind !== 'switch') return;
  // A background mode is linked already: it only becomes active (sending its target again would redial it).
  if (!a.targets.length || chipBackground(m, false, node)) { await switchMode(0, mode); return; }
  for (const t of a.targets) { await reconnectSlot(mode, t, t.slot ?? 0); }
}

/** Split, after the slot picker: run the mode on `slot` with its last target (or nothing linked). */
export async function chipOnSlot(mode: string, slot: SlotNumber) {
  const m = app.modes.find((x) => x.name === mode);
  const last = chipTargets(m)[0]; // none after a disconnect on purpose: just run the mode
  if (last?.id) await reconnectSlot(mode, last, slot); else await switchMode(slot, mode);
}
