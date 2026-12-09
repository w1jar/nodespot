// Pure helpers of BrandMeister's static talkgroups: the slots, the talkgroup check, the refreshed time and the dynamic state text.
import type { BMState } from './types.ts';

/** BrandMeister's highest talkgroup number. */
export const BM_MAX_GROUP = 16777215;
/** TG 4000 clears the dynamic and auto-static groups on BrandMeister, and 9990 is the parrot: neither is ever a static. */
export const BM_NOT_STATIC = [4000, 9990];

/** The slots of the hotspot: 1 and 2 for a duplex hat, else the simplex slot; a slot only the subscriptions mention is added. */
export function slotsOf(st: Pick<BMState, 'duplex' | 'simplexSlot' | 'subscriptions'>): number[] {
  const base = st.duplex ? [1, 2] : [st.simplexSlot ?? 0];
  for (const s of st.subscriptions ?? []) if (!base.includes(s.slot)) base.push(s.slot);
  return base.sort((a, b) => a - b);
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

/** The short note of a static on a slot BrandMeister does not deliver for the login type, or ''. */
export function wrongSlotText(st: Pick<BMState, 'duplex'> | null | undefined, s: { wrongSlot?: boolean } | undefined): string {
  if (!st || !s?.wrongSlot) return '';
  return `BrandMeister doesn't send this while the hotspot is ${st.duplex ? 'duplex' : 'simplex'}.`;
}

// ---- The state of a row: BrandMeister's profile is the truth, the lock only mirrors it.

/** The group talkgroup a row is linked to, or 0 when it is not one (a private call, an incoming link, a non-number). */
export function rowGroup(t: { id?: string; private?: boolean; incoming?: boolean; app?: boolean } | undefined): number {
  if (!t || t.private || t.incoming || t.app || !/^\d+$/.test(t.id ?? '')) return 0;
  const n = Number(t.id);
  return n >= 1 && n <= BM_MAX_GROUP ? n : 0;
}

/** The state badge of a row: "Static" when pinned, else the state parsed from the node's slot detail ("Dynamic, may have dropped", or plain "Dynamic"). */
export function keepText(detail: string | undefined, pinned: boolean): string {
  if (pinned) return 'Static';
  const d = (detail ?? '').toLowerCase();
  if (d.includes('may have dropped') || d.includes('dropped;')) return 'Dynamic, may have dropped';
  return 'Dynamic';
}

/** What of the status details tells the node has new profile facts: the details with any "N min" left out, so only a real change ("(static in SelfCare)" arriving, a talkgroup dropped, a new talkgroup) differs. */
export function bmDetailKey(details: (string | undefined)[]): string {
  return details.map((d) => (d ?? '').replace(/\d+ min/g, 'N min')).join('|');
}
