// Pure helpers of the DMR+ static talkgroups: DMR+ has no API, so the node keeps the list in the mode's settings and sends it in the login.
import type { DMRStatic, ModeInfo } from './types.ts';

/** The highest talkgroup number. */
export const DMR_MAX_GROUP = 16777215;

/** The Static button and the Static Talkgroups card show on the DMR+ mode, for administrators. */
export const dmrStaticAvailable = (info: Pick<ModeInfo, 'name'> | undefined, admin: boolean): boolean => admin && info?.name === 'dmr';

/** A duplex hat gives each static its own slot; otherwise every static is on TS2 and the UI shows no slot. */
export const dmrDuplex = (info: Pick<ModeInfo, 'staticsDuplex'> | undefined): boolean => !!info?.staticsDuplex;

/** The slot a static is kept on: the given one on a duplex hat, else TS2. */
export const dmrSlot = (duplex: boolean, slot: number | undefined): 1 | 2 => (duplex && slot === 1 ? 1 : 2);

/** Is the talkgroup a static (on that slot, on a duplex hat; on any slot otherwise)? */
export function isDmrStatic(info: Pick<ModeInfo, 'statics' | 'staticsDuplex'> | undefined, slot: number | undefined, tg: number): boolean {
  const duplex = dmrDuplex(info), want = dmrSlot(duplex, slot);
  return !!info?.statics?.some((s) => s.group === tg && dmrSlot(duplex, s.slot) === want);
}

/** The statics ordered TS1 then TS2, then by talkgroup. */
export const sortedStatics = (l: readonly DMRStatic[] | undefined): DMRStatic[] =>
  [...(l ?? [])].sort((a, b) => a.slot - b.slot || a.group - b.group);

/** The accessible name of the toggle. On a simplex hat there is one slot, so the label names none. */
export function dmrKeepLabel(duplex: boolean, slot: number, tg: number, isStatic: boolean): string {
  const at = duplex ? ` ${isStatic ? 'from' : 'on'} TS${slot}` : '';
  return isStatic ? `Remove static TG ${tg}${at}` : `Make TG ${tg} static${at}`;
}

/** The text of the toggle: no countdown, DMR+ has no API to ask. */
export const dmrKeepText = (isStatic: boolean): string => (isStatic ? 'Static' : 'Dynamic');

/** The group talkgroup of a linked target, or 0 when it is not one (a private call, an incoming link, a non-number). */
export function dmrRowGroup(t: { id?: string; private?: boolean; incoming?: boolean; app?: boolean } | undefined): number {
  if (!t || t.private || t.incoming || t.app || !/^\d+$/.test(t.id ?? '')) return 0;
  const n = Number(t.id);
  return n >= 1 && n <= DMR_MAX_GROUP ? n : 0;
}

/** The add box is a text input: the talkgroup as a number, or why it is not one. */
export function parseDmrGroup(text: unknown): { group: number; error: '' } | { group: 0; error: string } {
  const t = text == null ? '' : String(text).trim();
  if (t === '') return { group: 0, error: 'Enter a talkgroup number.' };
  if (!/^\d+$/.test(t)) return { group: 0, error: 'A talkgroup is a whole number.' };
  const n = Number(t);
  if (n < 1 || n > DMR_MAX_GROUP) return { group: 0, error: `A talkgroup is 1 to ${DMR_MAX_GROUP}.` };
  return { group: n, error: '' };
}

/** The text of a static in the card: "TG 91 · TS2" on a duplex hat, "TG 91" otherwise. */
export const dmrStaticText = (duplex: boolean, s: DMRStatic): string => `TG ${s.group}${duplex ? ` · TS${dmrSlot(true, s.slot)}` : ''}`;

/** The sides of the Static Talkgroups card: TS1 and TS2 on a duplex hat, else one side with no label (every static is on TS2). */
export function dmrSides(info: Pick<ModeInfo, 'statics' | 'staticsDuplex'> | undefined): { slot: 1 | 2; label: string; statics: DMRStatic[] }[] {
  const duplex = dmrDuplex(info), l = sortedStatics(info?.statics);
  if (!duplex) return [{ slot: 2, label: '', statics: [...l].sort((a, b) => a.group - b.group) }];
  return ([1, 2] as const).map((slot) => ({ slot, label: `TS${slot}`, statics: l.filter((s) => dmrSlot(true, s.slot) === slot) }));
}
