// Split timeslots: each slot of a duplex DMR hat runs its own mode (Settings > Radio > Timeslots). Pure helpers, tested in hatsplit.test.ts.
import { effectiveSlot, favoriteActive, hasSlots } from './modes.ts';
import type { Favorite, HatSlot, ModeInfo, ModeStatus, NodeJSON, NowCall } from './types';

/** The status fields the helpers read. */
export type SplitStatus = Pick<NodeJSON, 'split' | 'slots'> | null | undefined;
export type SlotNumber = 1 | 2;

/** The node runs Split timeslots. */
export const isSplit = (st: SplitStatus): boolean => !!st?.split;

/** "TS1" or "TS2". */
export const tsName = (slot: number): string => `TS${slot === 1 ? 1 : 2}`;

/** The slot a mode runs on in Split (1 or 2), 0 when it is on neither or the node is not in Split. */
export function hostSlot(st: SplitStatus, mode: string): 0 | SlotNumber {
  if (!st?.split || !mode) return 0;
  const s = st.slots?.find((x) => x.active === mode);
  return s?.slot === 1 ? 1 : s?.slot === 2 ? 2 : 0;
}

/** The slot to stop `mode` on in Split: the one it runs on (its `onSlot` from the mode list when the status does not say), 0 when it is on neither, so no stop is sent (a slot-less stop idles both slots). */
export function stopSlot(st: SplitStatus, mode: string, onSlot?: number): 0 | SlotNumber {
  const s = hostSlot(st, mode);
  if (s) return s;
  return onSlot === 1 ? 1 : onSlot === 2 ? 2 : 0;
}

/** The mode running on a slot in Split; '' when the slot is empty. */
export const modeOnSlot = (st: SplitStatus, slot: number): string => st?.slots?.find((x) => x.slot === slot)?.active ?? '';

/** Both slots, TS1 then TS2, whether a mode runs on them or not. */
export const hatSlots = (st: SplitStatus): HatSlot[] => ([1, 2] as const).map((n) => st?.slots?.find((x) => x.slot === n) ?? { slot: n });

/** A call is going on a slot: its mode has a talker, or Now calling has an active call of that mode on that slot. */
export function callInProgress(st: SplitStatus, slot: number, calls: Pick<NowCall, 'kind' | 'slot' | 'active'>[] = []): boolean {
  const s = st?.slots?.find((x) => x.slot === slot);
  if (!s?.active) return false;
  return !!s.mode?.talker || calls.some((c) => c.active && c.kind === s.active && c.slot === slot);
}

/** One line of the "Run <Mode> on" picker. */
export interface SlotOption { slot: SlotNumber; /** The mode running there now. */ now: string; busy: boolean }
export type SlotChoice = { kind: 'slot'; slot: SlotNumber } | { kind: 'ask'; options: SlotOption[] };

/**
 * Where a mode goes when it is picked in Split without a slot (a favorite, Connect or Make active). The mode is already on a slot, so that slot
 * (that is only a change of its talkgroup); otherwise always ask, whether the slots are empty or busy. The stored slot of a favorite plays no part.
 */
export function slotChoice(st: SplitStatus, mode: string, calls: Pick<NowCall, 'kind' | 'slot' | 'active'>[] = []): SlotChoice {
  const on = hostSlot(st, mode);
  if (on) return { kind: 'slot', slot: on };
  if (mode === 'beacon') return { kind: 'slot', slot: 2 }; // Beacon is timeslot 2 only: no picker
  return { kind: 'ask', options: ([1, 2] as const).map((slot) => ({ slot, now: modeOnSlot(st, slot), busy: callInProgress(st, slot, calls) })) };
}

/** A picker line: "TS1 (empty)" or "TS1 (now BrandMeister)", with "(call in progress)" after it while a call runs on that slot. */
export const slotOptionText = (o: SlotOption, title: (mode: string) => string): string => `${tsName(o.slot)} (${o.now ? `now ${title(o.now)}` : 'empty'})${o.busy ? ' (call in progress)' : ''}`;

/** The title of the picker. */
export const slotPickTitle = (modeTitle: string): string => `Run ${modeTitle} on`;

/** The favorites of a mode on a split card: one per target (the stored slot is ignored, so TS1 and TS2 copies are one). */
export function splitFavorites(all: Favorite[], mode: string): Favorite[] {
  const seen = new Set<string>();
  return all.filter((f) => f.mode === mode && !seen.has(f.target) && !!seen.add(f.target));
}

/** In Split a favorite is active when its mode runs on a slot linked to its target; the slots of the favorite and of the link play no part. */
export function splitFavoriteActive(st: SplitStatus, f: Pick<Favorite, 'mode' | 'target'>): boolean {
  const t = st?.slots?.find((x) => x.active === f.mode)?.mode?.target;
  const ok = (st?.slots?.find((x) => x.active === f.mode)?.mode?.state);
  return !!t && (ok === 'connected' || ok === 'connecting') && favoriteActive({ ...f, slot: undefined }, f.mode, { ...t, slot: undefined });
}

/** The text of a 409 on_other_slot answer. */
export const OTHER_SLOT_TEXT = 'That mode is already running on the other timeslot. Pick another mode, or stop it there first.';
export const isOtherSlot = (e: unknown): boolean => (e as { code?: string } | null)?.code === 'on_other_slot';

/** The network tag of a row of Last heard (the mode's label), only in Split; '' otherwise. */
export const networkTag = (split: boolean, label: string): string => (split ? label : '');

/** The Timeslots choice shows only for a duplex DMR hat. */
export const hatSplitShown = (f: { duplex: boolean; hatMode: string }): boolean => f.duplex && f.hatMode === 'dmr';

/** The mode card of one slot: the mode on it, its status and what to offer. */
export interface SlotCard { slot: SlotNumber; mode: string; status?: ModeStatus; info?: ModeInfo }
export function slotCards(st: SplitStatus, modes: ModeInfo[]): SlotCard[] {
  return hatSlots(st).map((s) => ({ slot: s.slot as SlotNumber, mode: s.active ?? '', status: s.mode, info: s.active ? modes.find((m) => m.name === s.active) : undefined }));
}

// ---- Duplex: one mode on both slots of a duplex DMR hat, shown as the same two cards as Split.

/** A duplex DMR hat in Duplex (not Split): some mode runs on both slots (`slots` [1, 2] on the mode list, only ever set with a hat). */
export const isDuplexHat = (st: SplitStatus, modes: Pick<ModeInfo, 'slots'>[]): boolean => !isSplit(st) && modes.some(hasSlots);

/** A duplex hat shows a tile per timeslot only while the running mode has timeslots (DMR on both); YSF, NXDN, P25, a DMR mode limited to one
 *  slot or no mode at all get the one tile every other radio has. */
export const duplexSlotTiles = (st: SplitStatus, modes: Pick<ModeInfo, 'name' | 'slots'>[], active: string | undefined): boolean =>
  isDuplexHat(st, modes) && !!active && hasSlots(modes.find((m) => m.name === active));

/** The one slot a mode uses in Duplex when it is not a per-slot mode: the slot a Timeslots limit names (`slots` [n]), else TS2. */
export const singleModeSlot = (info: Pick<ModeInfo, 'slots'> | undefined): SlotNumber => (info?.slots?.length === 1 && info.slots[0] === 1 ? 1 : 2);

/** The favorites on a Duplex card: those of the mode stored on that slot; a mode with no slot of its own puts them all on the slot it uses. */
export function duplexFavorites(all: Favorite[], mode: string, info: Pick<ModeInfo, 'slots'> | undefined, slot: number): Favorite[] {
  return all.filter((f) => f.mode === mode && (hasSlots(info) ? effectiveSlot(f.slot) : singleModeSlot(info)) === slot);
}

/** The note on the card of the slot a single-slot mode does not use. */
export const usesSlotText = (modeTitle: string, slot: number): string => `${modeTitle} uses ${tsName(slot)}`;
