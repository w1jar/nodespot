// Pure helpers of the BrandMeister card: grouping the hotspot's talkgroups by slot, the labels and the checks of the add box.
import type { BMState, BMSubscription } from './types.ts';

/** BrandMeister's highest talkgroup number. */
export const BM_MAX_GROUP = 16777215;
/** TG 4000 clears the dynamic and auto-static groups on BrandMeister, and 9990 is the parrot: neither is ever a static. */
export const BM_NOT_STATIC = [4000, 9990];

export interface BMSlotGroup { slot: number; label: string; statics: BMSubscription[]; auto: BMSubscription[] }

/** The slot as the card labels it: TS1 and TS2, and "simplex" for 0. */
export function slotLabel(slot: number): string {
  return slot === 0 ? 'simplex' : `TS${slot}`;
}

/** The slots the card shows: 1 and 2 for a duplex hat, else the simplex slot; a slot only the subscriptions mention is added. */
export function slotsOf(st: Pick<BMState, 'duplex' | 'simplexSlot' | 'subscriptions'>): number[] {
  const base = st.duplex ? [1, 2] : [st.simplexSlot ?? 0];
  for (const s of st.subscriptions ?? []) if (!base.includes(s.slot)) base.push(s.slot);
  return base.sort((a, b) => a - b);
}

/** The subscriptions grouped by slot: statics and the auto-static ones, each sorted by group. Dynamic groups are left out on purpose: BrandMeister's profile lags behind changes. */
export function groupBySlot(st: Pick<BMState, 'duplex' | 'simplexSlot' | 'subscriptions'>): BMSlotGroup[] {
  const by = (a: BMSubscription, b: BMSubscription) => a.talkgroup - b.talkgroup;
  return slotsOf(st).map((slot) => {
    const mine = (st.subscriptions ?? []).filter((s) => s.slot === slot);
    return {
      slot, label: slotLabel(slot),
      statics: mine.filter((s) => s.kind === 'static').sort(by),
      auto: mine.filter((s) => s.kind === 'autostatic').sort(by),
    };
  });
}

/** The add box is a text input (a number input once crashed on .trim): the group as a number, or why it is not one. */
export function parseGroup(text: unknown): { group: number; error: '' } | { group: 0; error: string } {
  const t = text == null ? '' : String(text).trim();
  if (t === '') return { group: 0, error: 'Enter a talkgroup number.' };
  if (!/^\d+$/.test(t)) return { group: 0, error: 'A talkgroup is a whole number.' };
  const n = Number(t);
  if (n < 1 || n > BM_MAX_GROUP) return { group: 0, error: `A talkgroup is 1 to ${BM_MAX_GROUP}.` };
  if (BM_NOT_STATIC.includes(n)) return { group: 0, error: n === 4000 ? 'TG 4000 clears groups; it cannot be a static.' : 'TG 9990 is the parrot; it cannot be a static.' };
  return { group: n, error: '' };
}

/** "Last refreshed" text of the header. */
export function refreshedText(at?: string): string {
  if (!at) return 'not yet';
  const t = Date.parse(at);
  return Number.isNaN(t) ? 'not yet' : new Date(t).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' });
}

// ---- The "Static" toggle on a per-slot row of the mode card: BrandMeister's profile is the truth, the pin only mirrors it.

/** The pin shows on the BrandMeister mode over Homebrew with a talkgroup per slot (the per-slot rows), for administrators. */
export function keepAvailable(info: { name?: string; connection?: string; slots?: number[] } | undefined, admin: boolean): boolean {
  return admin && info?.name === 'bm' && info.connection === 'homebrew' && (info.slots?.length ?? 0) >= 2;
}

/** The group talkgroup a row is linked to, or 0 when it is not one (a private call, an incoming link, a non-number). */
export function rowGroup(t: { id?: string; private?: boolean; incoming?: boolean; app?: boolean } | undefined): number {
  if (!t || t.private || t.incoming || t.app || !/^\d+$/.test(t.id ?? '')) return 0;
  const n = Number(t.id);
  return n >= 1 && n <= BM_MAX_GROUP ? n : 0;
}

/** Is the talkgroup a static of the slot in BrandMeister's profile (whoever set it)? */
export function isPinned(st: Pick<BMState, 'subscriptions'> | null | undefined, slot: number, tg: number): boolean {
  return !!st?.subscriptions?.some((s) => s.kind === 'static' && s.slot === slot && s.talkgroup === tg);
}

/** The other statics of the slot (not the row's talkgroup), sorted. */
export function alsoStatic(st: Pick<BMState, 'subscriptions'> | null | undefined, slot: number, tg: number): number[] {
  return (st?.subscriptions ?? []).filter((s) => s.kind === 'static' && s.slot === slot && s.talkgroup !== tg).map((s) => s.talkgroup).sort((a, b) => a - b);
}

/** "Also static: 3100 Name, 3101", or "" when there are none. */
export function alsoStaticText(tgs: readonly number[], name: (tg: number) => string = () => ''): string {
  return tgs.length ? `Also static: ${tgs.map((t) => `${t}${name(t) ? ' ' + name(t) : ''}`).join(', ')}` : '';
}

/** The accessible name of the pin toggle. */
export const keepLabel = (slot: number, tg: number, pinned: boolean): string =>
  pinned ? `Remove static TG ${tg} from TS${slot}` : `Make TG ${tg} static on TS${slot}`;

/** The text of the pin toggle: "Static" when pinned, else the state parsed from the node's slot detail ("Dynamic, drops in 12 min", "Dynamic, may have dropped", "Auto-static", or plain "Dynamic"). */
export function keepText(detail: string | undefined, pinned: boolean): string {
  if (pinned) return 'Static';
  const d = (detail ?? '').toLowerCase();
  if (d.includes('auto-static')) return 'Auto-static';
  const m = /drops (?:it )?in (\d+) min/.exec(d);
  if (m) return `Dynamic, drops in ${m[1]} min`;
  if (d.includes('may have dropped') || d.includes('dropped;')) return 'Dynamic, may have dropped';
  return 'Dynamic';
}
