// Pure helpers of the one target list of the mode sheet (ModePanel) and of the compact slot status lines of the Dashboard cards.
// The list is the favorites of a mode, plus its static talkgroups on BrandMeister (Homebrew) and DMR+. A slot line says what a slot
// listens to: the tuned talkgroup (Dynamic, or Static when it is one) and the statics, so a slot with statics is never "Not connected"
// while the mode is logged in.
import { rowGroup, keepText } from './bm.ts';
import { dmrDuplex, dmrSlot } from './dmr.ts';
import { effectiveSlot, hasSlots, isDMRPlus, targetText } from './modes.ts';
import type { BMState, Hang, MonitorStatus, TGIFState, Favorite, ModeInfo, ModeState, Target } from './types.ts';

/** A static of a mode: `slot` is the slot the API takes (BrandMeister's simplex slot, or DMR+'s TS2 on a simplex hat). */
export interface StaticEntry { slot: number; tg: number; kind: 'static' }

/** What the TGIF branch needs of its state. */
export type TGIFLike = Pick<TGIFState, 'tokenSet' | 'known' | 'statics'>;

/** BrandMeister over Homebrew and DMR+ keep statics; TGIF does when a TGIF API token is set; no other mode does. */
export const hasStatics = (info: Pick<ModeInfo, 'name' | 'connection'> | undefined, tgif?: Pick<TGIFState, 'tokenSet'> | null): boolean =>
  isDMRPlus(info?.name) || (info?.name === 'bm' && info.connection === 'homebrew') || (info?.name === 'tgif' && !!tgif?.tokenSet);

/** Are the statics known? DMR+ has them in the mode list; BrandMeister's come from /api/bm, so not before that is loaded; TGIF's after its login read. */
export const staticsKnown = (info: Pick<ModeInfo, 'name' | 'connection'> | undefined, bm: Pick<BMState, 'subscriptions'> | null | undefined, tgif?: TGIFLike | null): boolean =>
  isDMRPlus(info?.name) || (info?.name === 'tgif' ? !!tgif?.tokenSet && !!tgif.known : hasStatics(info) && !!bm);

/** The statics of the mode: DMR+ from the mode list, BrandMeister from its profile (real statics only; an auto-static entry is just BrandMeister's last-used talkgroup, shown like any linked talkgroup), TGIF from its static talkgroups API. */
export function modeStatics(info: Pick<ModeInfo, 'name' | 'connection' | 'statics' | 'staticsDuplex'> | undefined, bm: Pick<BMState, 'subscriptions'> | null | undefined, tgif?: TGIFLike | null): StaticEntry[] {
  if (info && isDMRPlus(info.name)) return (info.statics ?? []).map((s) => ({ slot: dmrSlot(dmrDuplex(info), s.slot), tg: s.group, kind: 'static' as const }));
  if (info?.name === 'tgif') return tgif?.tokenSet && tgif.known ? (tgif.statics ?? []).map((s) => ({ slot: s.slot, tg: s.talkgroup, kind: 'static' as const })) : [];
  if (hasStatics(info) && bm) {
    return (bm.subscriptions ?? []).filter((s) => s.kind === 'static').map((s) => ({ slot: s.slot, tg: s.talkgroup, kind: 'static' as const }));
  }
  return [];
}

/** The rows show a slot (TS1/TS2) when the mode runs on both slots, or DMR+ keeps each static on its own slot. */
export const rowsSlotted = (info: Pick<ModeInfo, 'name' | 'slots' | 'staticsDuplex'> | undefined): boolean => hasSlots(info) || (isDMRPlus(info?.name) && dmrDuplex(info));

export type RowKind = 'static' | 'dynamic';
/** One row: `slot` is the displayed slot (0 for none), `apiSlot` the one the static API takes, `target` the favorite's target text, `tg` its group number (0 when not a number). */
export interface ListRow { key: string; slot: number; apiSlot: number; target: string; tg: number; kind: RowKind; fav?: Favorite; /** A favorite row of its own (not merged into a static row): it can be dragged to a new place. */ movable?: boolean; /** tgOrder mode: a row that takes part in the shared talkgroup order (saved in `staticOrder`), also when it is alone on its slot. */ tgOrderable?: boolean; /** tgOrder mode: a talkgroup row (static, or a favorite of its own) of a displayed slot with two or more such rows: it can be dragged among them. */ tgMovable?: boolean; draft?: boolean; name?: string }

const groupOf = (target: string): number => (/^\d+$/.test(target.trim()) ? Number(target.trim()) : 0);

export interface MergeOpts { slotted: boolean; /** M17: a row target may carry a module ("M17-123 B"), so an extra "M17-123" is that row. */ m17?: boolean; /** The API slot of a row that is not a static (a favorite or the typed target) on a mode with no per-slot rows. */ singleSlot: number; /** The user's order of the statics of the mode (Settings.staticOrder): the listed ones first, in this order, the rest by number. */ staticOrder?: readonly number[]; /** The mode has statics: then statics and favorite talkgroups share one order, `staticOrder`. */ tgOrder?: boolean }

/** A comparator of talkgroup numbers: those in `order` first, in its order, the rest by number. */
export function staticCompare(order?: readonly number[]): (a: number, b: number) => number {
  const rank = new Map<number, number>();
  (order ?? []).forEach((t, i) => { if (!rank.has(t)) rank.set(t, i); });
  const r = (t: number) => rank.get(t) ?? rank.size;
  return (a, b) => r(a) - r(b) || a - b;
}

/** The distinct talkgroups in the user's order: the listed ones first (in the list's order), the rest by number. */
export const orderTgs = (tgs: readonly number[], order?: readonly number[]): number[] => [...new Set(tgs)].sort(staticCompare(order));

/** The favorites in the order the tile shows them: for a mode with a talkgroup order (Settings.staticOrder, the shared order of Connect on a mode with statics) the favorite
 * talkgroups it lists come first in that order, the rest keep the server's order; other modes keep the server's order. */
export function orderFavorites(favs: readonly Favorite[], order?: Record<string, readonly number[]>): Favorite[] {
  const out = [...favs];
  for (const [mode, l] of Object.entries(order ?? {})) {
    if (!l?.length) continue;
    const at = out.flatMap((f, i) => (f.mode === mode ? [i] : []));
    const rank = (f: Favorite): number => { const t = f.target.trim(), r = /^\d+$/.test(t) ? l.indexOf(Number(t)) : -1; return r >= 0 ? r : l.length; };
    const mine = at.map((i, k) => ({ f: out[i], k })).sort((a, b) => rank(a.f) - rank(b.f) || a.k - b.k);
    at.forEach((i, k) => { out[i] = mine[k].f; });
  }
  return out;
}

/** A target that is not a favorite or a static but belongs in the list: the one linked now, or the one typed in the input row (draft). */
export interface Extra { target: string; /** The slot, when the target has one (a linked target on a mode with no slot has none). */ slot?: number; name?: string; draft?: boolean }

/**
 * The favorites plus the statics, one row per slot and target. Default order: the statics first (by slot, then `opts.staticOrder`, unlisted ones by number), then the other favorites in the
 * order given (pinned first, as the server keeps them), then the extras (linked, then typed) that are in neither. A favorite row of its own is `movable`.
 * With `opts.tgOrder` (the mode has statics) the statics and the favorite talkgroups (all digits) share one order instead: per displayed slot, the talkgroups listed in
 * `staticOrder` come first in its order, then the rest in the default order, and the extras (never orderable) last. Those rows are `tgMovable` when their slot has two or more
 * (and `movable` is not set).
 */
export function mergeRows(favs: readonly Favorite[], statics: readonly StaticEntry[], opts: MergeOpts, extras: readonly Extra[] = []): ListRow[] {
  const show = (apiSlot: number) => (opts.slotted ? apiSlot : 0);
  const rows = new Map<string, ListRow>();
  const cmp = staticCompare(opts.staticOrder);
  const sorted = [...statics].sort((a, b) => show(a.slot) - show(b.slot) || cmp(a.tg, b.tg) || a.slot - b.slot);
  for (const s of sorted) {
    const slot = show(s.slot), key = `${slot}:${s.tg}`;
    const had = rows.get(key);
    if (had) continue;
    rows.set(key, { key, slot, apiSlot: s.slot, target: String(s.tg), tg: s.tg, kind: s.kind });
  }
  const statRows = [...rows.values()];
  // The row a favorite or extra belongs to: with no slot, the static row of the talkgroup on any slot, else the default-slot row. Extras also match
  // an M17 row that carries a module.
  const lookup = (target: string, rawSlot: number | undefined, extra: boolean): ListRow | undefined => {
    const slot = opts.slotted ? effectiveSlot(rawSlot) : 0;
    if (opts.slotted && !rawSlot) { const st = statRows.find((r) => r.target === target); if (st) return st; }
    const exact = rows.get(`${slot}:${target}`);
    if (exact) return exact;
    if (extra && opts.m17) return [...rows.values()].find((r) => (!opts.slotted || r.slot === slot) && rowIsTarget(r.target, target, true));
    return undefined;
  };
  for (const f of favs) {
    const slot = opts.slotted ? effectiveSlot(f.slot) : 0, target = f.target.trim();
    const had = lookup(target, f.slot, false);
    if (had) { had.fav ??= f; continue; }
    const key = `${slot}:${target}`;
    rows.set(key, { key, slot, apiSlot: opts.slotted ? slot : opts.singleSlot, target, tg: groupOf(target), kind: 'dynamic', fav: f, ...(opts.tgOrder ? {} : { movable: true }) });
  }
  for (const x of extras) {
    const target = x.target.trim();
    if (!target) continue;
    const slot = opts.slotted ? effectiveSlot(x.slot) : 0, key = `${slot}:${target}`;
    const had = lookup(target, x.slot, true);
    if (had) { if (x.name && !had.name) had.name = x.name; continue; }
    rows.set(key, { key, slot, apiSlot: opts.slotted ? slot : opts.singleSlot, target, tg: groupOf(target), kind: 'dynamic', ...(x.draft ? { draft: true } : {}), ...(x.name ? { name: x.name } : {}) });
  }
  const isStatRow = (r: ListRow) => statRows.includes(r);
  const base = [...statRows, ...[...rows.values()].filter((r) => !isStatRow(r))];
  if (!opts.tgOrder) return base;
  const order = opts.staticOrder ?? [], rank = new Map<number, number>();
  order.forEach((t, i) => { if (!rank.has(t)) rank.set(t, i); });
  const orderable = (r: ListRow) => !r.draft && (isStatRow(r) || (!!r.fav && /^\d+$/.test(r.target)));
  const key = new Map<ListRow, number>();
  base.forEach((r, i) => key.set(r, orderable(r) ? (rank.get(r.tg) ?? order.length + i) : 1e9 + i));
  const out = base.map((r, i) => ({ r, i })).sort((a, b) => a.r.slot - b.r.slot || key.get(a.r)! - key.get(b.r)! || a.i - b.i).map((x) => x.r);
  for (const r of out) if (orderable(r)) { r.tgOrderable = true; if (out.filter((x) => x.slot === r.slot && orderable(x)).length >= 2) r.tgMovable = true; }
  return out;
}

/** The plural of a target label for the list heading: "Talkgroup" is "Talkgroups", "Node" is "Nodes". */
export function pluralLabel(label: string | undefined): string {
  const l = (label || 'Target').trim();
  return /(s|x|ch|sh)$/i.test(l) ? `${l}es` : /[^aeiou]y$/i.test(l) ? `${l.slice(0, -1)}ies` : `${l}s`;
}

/** The line of an empty list. */
export function emptyListText(label: string | undefined, withLock: boolean): string {
  const noun = pluralLabel(label).toLowerCase();
  return `No ${noun} yet. Type one above, then star${withLock ? ' or lock' : ''} it.`;
}

/** TGIF keeps the last linked talkgroup of a slot until it is changed or unlinked (4000), with no timeout, so it is "Linked", not "Dynamic". */
export const TGIF_LINKED = 'Linked';

/** The badge of a row. Modes with statics: Static, or Dynamic (Linked on TGIF; none on BrandMeister, whose talkgroup shows plain). Others: only the linked row has one
 * (Listen only for a D-Star reflector that lets the node listen only). */
export function rowBadge(kind: RowKind, o: { statics: boolean; linked: boolean; bm: boolean; tgif?: boolean; detail?: string; state?: ModeState; receiveOnly?: boolean }): string {
  if (kind === 'static') return 'Static';
  if (o.statics) return o.bm ? '' : o.tgif ? TGIF_LINKED : 'Dynamic';
  return o.linked ? (o.state === 'connecting' ? 'Connecting' : o.receiveOnly ? 'Listen only' : 'Connected') : '';
}

/** A row's slot as the list names it: TS1, TS2, or "Simplex" for BrandMeister's simplex slot (0), which a static left over from a
 * simplex login can have on a duplex hotspot. */
export const rowSlotName = (slot: number): string => (slot === 1 || slot === 2 ? `TS${slot}` : 'Simplex');

/** The lock button's tooltip and label for a BrandMeister or DMR+ row. */
export function lockLabel(slotted: boolean, slot: number, tg: number, isStatic: boolean): string {
  const at = slotted ? ` ${isStatic ? 'from' : 'on'} ${slot === 1 || slot === 2 ? `TS${slot}` : 'the simplex slot'}` : '';
  return isStatic ? `Remove static TG ${tg}${at}` : `Make TG ${tg} static${at}`;
}
export const DMR_LOCK_TIP = 'DMR+ logs in again, so the link drops briefly';
export const TGIF_NO_TOKEN = 'Set a TGIF API token in the TGIF settings to change static talkgroups.';
export const TGIF_NOT_LOGGED_IN = 'TGIF must be logged in to change static talkgroups.';
/** TGIF refuses these as statics (they are service talkgroups). */
export const TGIF_PROTECTED = [9, 777, 4000, 9990, 31000];
/** Why a TGIF talkgroup cannot be made static on a slot, or ''. */
export function tgifLockOff(t: Pick<TGIFState, 'tokenSet' | 'loggedIn' | 'supportsTs1' | 'supportsTs2' | 'known'> | null | undefined, slot: number, tg: number, isStatic: boolean): string {
  if (!t?.tokenSet) return TGIF_NO_TOKEN;
  if (!t.loggedIn) return TGIF_NOT_LOGGED_IN;
  if (isStatic) return '';
  if (TGIF_PROTECTED.includes(tg)) return `TG ${tg} cannot be a static talkgroup on TGIF.`;
  if (tg > 16777215) return `TG ${tg} is not a valid talkgroup.`;
  if (slot === 1 && !t.supportsTs1) return 'This hotspot has no TS1 on TGIF.';
  if (slot === 2 && !t.supportsTs2) return 'This hotspot has no TS2 on TGIF.';
  return '';
}
export const BM_NO_KEY = 'Set a BrandMeister API key to change static talkgroups.';

// ---- The compact slot line.

/** The most statics the title lists before "+N". */
export const STATICS_MAX = 4;

/** "91", "91 · 93", truncated to `max` (default 4) talkgroups with "+N" for the rest: "91 · 93 · 94 · 95 +1". Empty for no statics. */
export function staticsList(tgs: readonly number[], max = STATICS_MAX): string {
  if (!tgs.length) return '';
  const shown = tgs.slice(0, max).join(' · ');
  return tgs.length > max ? `${shown} +${tgs.length - max}` : shown;
}

/** "Static 91 · 93" (see staticsList): the statics as they read in a slot line. */
export function staticsText(tgs: readonly number[], max = STATICS_MAX): string {
  return tgs.length ? `Static ${staticsList(tgs, max)}` : '';
}

/** What a statics-only slot line is made of, so a tile can list fewer statics when the title is narrow: the lead ("TS1 · ") and the statics. */
export interface StaticsFit { lead: string; tgs: number[] }
/** The pieces of a statics-only slot line (kind "statics"), or undefined for any other line. */
export function staticsFit(l: Pick<SlotLine, 'kind' | 'text' | 'others'>): StaticsFit | undefined {
  if (l.kind !== 'statics') return undefined;
  return { lead: l.text.slice(0, l.text.length - staticsText(l.others).length), tgs: l.others };
}
/** The head of a statics-only tile listing `n` talkgroups (at least 1) before "+N": the lead and the list, without the word "Static" (the tile shows that on the line under). */
export const staticsHead = (f: StaticsFit, n: number): string => f.lead + staticsList(f.tgs, Math.max(1, n));
/** The same head as parts, so the view can style the separators: the lead, the talkgroups shown (at least 1, at most `n`) and how many are left out. */
export const staticsParts = (f: StaticsFit, n: number): { lead: string; tgs: number[]; more: number } => {
  const k = Math.min(f.tgs.length, Math.max(1, n));
  return { lead: f.lead, tgs: f.tgs.slice(0, k), more: f.tgs.length - k };
};

/** Is the mode logged in (it can carry statics)? */
export const loggedIn = (state: ModeState | undefined): boolean => state === 'ready' || state === 'connected' || state === 'connecting';

export interface SlotLineIn {
  /** 1 or 2 on a per-slot mode, 0 on a single line. */
  slot: number;
  /** The statics of the slot (every static on a single line). */
  statics: readonly number[];
  /** What is tuned on the slot, if anything. */
  tuned?: Target;
  /** The last talkgroup of the slot. */
  last?: Target;
  state: ModeState | undefined;
  /** TGIF: a tuned talkgroup that is not static reads "Linked" (TGIF never drops it), not "Dynamic". */
  tgif?: boolean;
}
export interface SlotLine {
  text: string;
  /** What the slot holds: a tuned talkgroup, only statics, or nothing. */
  kind: 'tuned' | 'statics' | 'idle';
  /** The tuned talkgroup is itself a static. */
  tunedStatic: boolean;
  /** "Listening": the slot has statics and nothing tuned. */
  listening: boolean;
  /** The Disconnect button's label: a tuned talkgroup can always be disconnected; a tuned static stays static (only the tune ends, the lock removes the static). */
  disconnect?: string;
  /** The last target to offer Reconnect for: it was dynamic (not a static) and nothing is tuned. */
  reconnect?: Target;
  /** The same in pieces, for a layout of its own: the tuned target ("TG 93"), its state ("Dynamic", "Static", TGIF's "Linked") and the statics besides it. */
  head?: string;
  badge?: string;
  others: number[];
}

/** The text and buttons of a slot (or of the single line of a mode with no slots) of a mode with statics. */
export function slotLine(i: SlotLineIn): SlotLine {
  const lead = i.slot ? `TS${i.slot} · ` : '';
  const up = loggedIn(i.state);
  const group = rowGroup(i.tuned), lastGroup = rowGroup(i.last);
  const lastDynamic = i.last && !(lastGroup && i.statics.includes(lastGroup)) ? i.last : undefined;
  if (i.tuned) {
    const tunedStatic = !!group && i.statics.includes(group);
    const name = group ? `TG ${group}` : targetText(i.tuned);
    const others = staticsText(i.statics.filter((t) => t !== group));
    const badge = tunedStatic ? 'Static' : i.tgif ? TGIF_LINKED : 'Dynamic';
    const text = `${lead}${name} ${badge}${others ? ` · ${others}` : ''}`;
    return { text, kind: 'tuned', tunedStatic, listening: false, head: name, badge, others: i.statics.filter((t) => t !== group), disconnect: group ? `Disconnect TG ${group}` : 'Disconnect' };
  }
  if (up && i.statics.length) return { text: `${lead}${staticsText(i.statics)}`, kind: 'statics', tunedStatic: false, listening: true, others: [...i.statics], ...(lastDynamic ? { reconnect: lastDynamic } : {}) };
  return { text: i.slot ? `Not connected · TS${i.slot}` : 'Not connected', kind: 'idle', tunedStatic: false, listening: false, others: [], ...(lastDynamic && !(up && i.statics.length) ? { reconnect: lastDynamic } : {}) };
}

/** The pieces of a slot card's target line. `head` is "TG 91" (or the target id), `name` the favorite or network name, `badge` the state ("Dynamic · 14 min"), `others` the other statics. */
export interface TargetParts { head: string; name: string; badge: string; others: string }

/** The compact badge of a keepText value: "Dynamic, may have dropped" is "Dynamic · may have dropped". */
export function compactBadge(keep: string): string {
  return keep.replace(/^Dynamic, /, 'Dynamic · ');
}

/**
 * What a tuned slot says on its card, split into parts. `name` is the label of a matching favorite, else the name the target carries (never the id itself).
 * With a slot line of kind "tuned" the head is the talkgroup number ("91", no "TG"), and the badge is the node's countdown of the connect ("hang 14 min"),
 * after "may have dropped" when the node says the talkgroup may have dropped (DMR+, TGIF). Static, Dynamic and the other statics are not shown;
 * without a tuned line (other modes) the head is the target id and there is no badge. An incoming link keeps its whole text as the head.
 */
export function targetParts(t: Target | undefined, o: { line?: SlotLine; detail?: string; bm?: boolean; label?: string }): TargetParts {
  if (!t) return { head: '', name: '', badge: '', others: '' };
  if (t.incoming) return { head: targetText(t), name: '', badge: '', others: '' };
  const own = t.name && t.name !== t.id ? t.name : '';
  const label = o.label && o.label !== t.id ? o.label : '';
  const g = rowGroup(t), ln = o.line;
  if (ln?.kind === 'tuned' && g) {
    const dropped = !ln.tunedStatic && !o.bm && keepText(o.detail, false) !== 'Dynamic' ? 'may have dropped' : '';
    // The node's "hang 14 min" countdown (time left of the connect, a static's too). Nodes before 1.7.3 send "tuned 14 min".
    const left = /(?:hang|tuned) (\d+) min/.exec(o.detail ?? '');
    const badge = [dropped, left ? `hang ${left[1]} min` : ''].filter(Boolean).join(' · ');
    return { head: String(g), name: label || own, badge, others: '' };
  }
  return { head: t.id, name: label || own, badge: '', others: '' };
}

// ---- The action button of a list row.

/** What a row's button does: Connect (tunes the row's talkgroup, a static too: only it then plays on its timeslot) or Disconnect (the row is the tuned target; on a static it only ends the tune, the static stays). */
export type RowAction = 'connect' | 'disconnect' | 'none';

export function rowAction(o: { kind: RowKind; linked: boolean }): RowAction {
  return o.linked ? 'disconnect' : 'connect';
}

/** Does a row stand for the target `id`? An M17 row may carry a module after the reflector ("M17-123 B"). */
export const rowIsTarget = (rowTarget: string, id: string, m17 = false): boolean => {
  const a = rowTarget.trim().toUpperCase(), b = id.trim().toUpperCase();
  return !!b && (a === b || (m17 && a.startsWith(`${b} `)));
};

/**
 * The row each linked target is, one row per target (so a link never shows two Disconnect buttons). The slot counts on a mode with both slots; a target with
 * no slot there is the static row of its talkgroup if there is one, else the default-slot row. An M17 target matches a row with a module.
 */
export function linkedRows<T extends { id: string; slot?: number }>(rows: readonly ListRow[], linked: readonly T[], o: { slotted: boolean; m17?: boolean }): Map<ListRow, T> {
  const out = new Map<ListRow, T>();
  for (const t of linked) {
    let c = rows.filter((r) => rowIsTarget(r.target, t.id, o.m17));
    if (o.slotted && t.slot) c = c.filter((r) => r.slot === effectiveSlot(t.slot));
    const pick = o.slotted && !t.slot ? (c.find((r) => r.kind !== 'dynamic') ?? c.find((r) => r.slot === effectiveSlot(undefined)) ?? c[0]) : (c.find((r) => !out.has(r)) ?? c[0]);
    if (pick && !out.has(pick)) out.set(pick, t);
  }
  return out;
}

/** May Reconnect be offered for `last`? Never for a talkgroup known to be static (on `slot` when the statics are per slot, 0 for any). Unknown statics: pass none. */
export function canReconnect(last: Target | undefined, statics: readonly StaticEntry[], slot = 0): boolean {
  if (!last) return false;
  const g = rowGroup(last);
  return !(g && statics.some((s) => s.kind === 'static' && s.tg === g && (!slot || s.slot === slot)));
}

/** The rows of a mode that shows slots, split into the TS1 table and the TS2 table (row order kept; a row with no slot 1 goes to TS2, the default slot). */
export function splitBySlot(rows: readonly ListRow[]): { ts1: ListRow[]; ts2: ListRow[] } {
  return { ts1: rows.filter((r) => r.slot === 1), ts2: rows.filter((r) => r.slot !== 1) };
}

/** The statics a DMR mode needs before the analog warning shows. */
export const STATICS_WARN_MIN = 2;
export const ANALOG_STATICS_WARNING = "Static talkgroups are receive-only on an analog radio: you hear calls you can't answer. Tune a talkgroup to talk on it.";

/** The warning under the talkgroup list of a DMR mode on an analog radio with two or more statics (configured or reported); '' otherwise. A hat's radio picks the talkgroup itself, so it gets none. */
export function staticsAnalogWarning(info: Pick<ModeInfo, 'name' | 'connection' | 'statics' | 'staticsDuplex'> | undefined, bm: Pick<BMState, 'subscriptions'> | null | undefined, analog: boolean): string {
  if (!analog || !hasStatics(info)) return '';
  return modeStatics(info, bm).length >= STATICS_WARN_MIN ? ANALOG_STATICS_WARNING : '';
}

/** The call hang of a Listening tile: "TG 3100 · hang 7 s" (seconds left, rounded up), or '' when there is none or it is over. */
export function hangText(h: Hang | undefined, nowMs: number, what = 'TG'): string {
  if (!h) return '';
  const left = Math.ceil((Date.parse(h.until) - nowMs) / 1000);
  return left > 0 ? `${what} ${h.tg} · hang ${left} s` : '';
}

/** The line under the monitored nodes of an AllStar tile: "Monitoring", or with some not connected "Monitoring · 2001 not connected". `title` says why. */
export function monitorText(ms: readonly MonitorStatus[]): { text: string; title: string } {
  const down = ms.filter((m) => m.state !== 'connected');
  const title = down.filter((m) => m.error).map((m) => `${m.node}: ${m.error}`).join('; ');
  if (!down.length) return { text: 'Monitoring', title: 'Only listening: a key-up goes to a node just after its call' };
  return { text: `${down.length === ms.length ? '' : 'Monitoring · '}${down.map((m) => m.node).join(', ')} ${down.every((m) => m.state === 'connecting') ? 'connecting' : 'not connected'}`, title };
}

/** The small state after a DMR tile's talkgroup name ("91 / World-wide · receiving"). */
export interface TileState {
  /** The talkgroup the tile names instead of its statics: the one of the call or call hang on a slot with nothing connected. */
  tg?: number;
  text: string;
  /** The connect's countdown ("hang 14 min") is shown in the accent color. */
  accent: boolean;
}

/**
 * The state of a DMR tile: "receiving" while a network call plays on talkgroup `rx` (wins), else on a slot with nothing connected the running call hang
 * ("hang 7 s"), else on a connected slot the badge (the connect's countdown, "hang 14 min"). null when there is nothing to say (the statics wait for a call).
 */
export function tileState(o: { rx?: number; hang?: Hang; badge?: string; tuned?: boolean }, nowMs: number): TileState | null {
  if (o.rx !== undefined) return { ...(o.tuned ? {} : { tg: o.rx }), text: 'receiving', accent: false };
  if (!o.tuned && o.hang) {
    const left = Math.ceil((Date.parse(o.hang.until) - nowMs) / 1000);
    if (left > 0) return { tg: o.hang.tg, text: `hang ${left} s`, accent: false };
  }
  if (o.tuned && o.badge) return { text: o.badge, accent: true };
  return null;
}
