// Pure helpers of the BrandMeister card: grouping the hotspot's talkgroups by slot, the labels and the checks of the add box.
import type { BMState, BMSubscription } from './types.ts';

/** BrandMeister's highest talkgroup number. */
export const BM_MAX_GROUP = 16777215;
/** TG 4000 clears the dynamic and auto-static groups on BrandMeister, and 9990 is the parrot: neither is ever a static. */
export const BM_NOT_STATIC = [4000, 9990];

export interface BMSlotGroup { slot: number; label: string; statics: BMSubscription[]; dynamics: BMSubscription[]; auto: BMSubscription[] }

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

/** The subscriptions grouped by slot: statics, dynamic and timed groups, and the auto-static ones, each sorted by group. */
export function groupBySlot(st: Pick<BMState, 'duplex' | 'simplexSlot' | 'subscriptions'>): BMSlotGroup[] {
  const by = (a: BMSubscription, b: BMSubscription) => a.talkgroup - b.talkgroup;
  return slotsOf(st).map((slot) => {
    const mine = (st.subscriptions ?? []).filter((s) => s.slot === slot);
    return {
      slot, label: slotLabel(slot),
      statics: mine.filter((s) => s.kind === 'static').sort(by),
      dynamics: mine.filter((s) => s.kind === 'dynamic' || s.kind === 'timed').sort(by),
      auto: mine.filter((s) => s.kind === 'autostatic').sort(by),
    };
  });
}

/** When a dynamic or timed group lapses: "expires in 12 min" (or "expires 14:05" beyond an hour); "dynamic" when BrandMeister gave no expiry. */
export function expiryText(s: BMSubscription, now: number = Date.now()): string {
  if (!s.expiresAt) return 'dynamic';
  const t = Date.parse(s.expiresAt);
  if (Number.isNaN(t)) return 'dynamic';
  const left = Math.round((t - now) / 60000);
  if (left <= 0) return 'expiring';
  if (left < 60) return `expires in ${left} min`;
  return `expires ${new Date(t).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}`;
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

/** The BrandMeister mode's target as a comparable key (talkgroup and slot), or '' when BrandMeister is not the active mode or has no target. */
export function bmTargetKey(active: string | undefined, target?: { id?: string; slot?: number } | null): string {
  if (active !== 'bm' || !target || !target.id) return '';
  return `${target.id}/${target.slot ?? ''}`;
}
