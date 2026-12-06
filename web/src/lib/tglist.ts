// Pure helpers of the one target list on the Modes page and of the compact slot status lines (Modes and the Dashboard).
// The list is the favorites of a mode, plus its static talkgroups on BrandMeister (Homebrew) and DMR+. A slot line says what a slot
// listens to: the tuned talkgroup (Dynamic, or Static when it is one) and the statics, so a slot with statics is never "Not connected"
// while the mode is logged in.
import { rowGroup, keepText } from './bm.ts';
import { dmrDuplex, dmrSlot } from './dmr.ts';
import { effectiveSlot, hasSlots, targetText } from './modes.ts';
import type { BMState, Favorite, ModeInfo, ModeState, Target } from './types.ts';

/** A static of a mode: `slot` is the slot the API takes (BrandMeister's simplex slot, or DMR+'s TS2 on a simplex hat). */
export interface StaticEntry { slot: number; tg: number; kind: 'static' | 'auto' }

/** BrandMeister over Homebrew and DMR+ keep statics; no other mode does. */
export const hasStatics = (info: Pick<ModeInfo, 'name' | 'connection'> | undefined): boolean =>
  info?.name === 'dmr' || (info?.name === 'bm' && info.connection === 'homebrew');

/** Are the statics known? DMR+ has them in the mode list; BrandMeister's come from /api/bm, so not before that is loaded. */
export const staticsKnown = (info: Pick<ModeInfo, 'name' | 'connection'> | undefined, bm: Pick<BMState, 'subscriptions'> | null | undefined): boolean =>
  info?.name === 'dmr' || (hasStatics(info) && !!bm);

/** The statics of the mode: DMR+ from the mode list, BrandMeister from its profile (static and auto-static). */
export function modeStatics(info: Pick<ModeInfo, 'name' | 'connection' | 'statics' | 'staticsDuplex'> | undefined, bm: Pick<BMState, 'subscriptions'> | null | undefined): StaticEntry[] {
  if (info?.name === 'dmr') return (info.statics ?? []).map((s) => ({ slot: dmrSlot(dmrDuplex(info), s.slot), tg: s.group, kind: 'static' as const }));
  if (hasStatics(info) && bm) {
    return (bm.subscriptions ?? []).filter((s) => s.kind === 'static' || s.kind === 'autostatic').map((s) => ({ slot: s.slot, tg: s.talkgroup, kind: s.kind === 'static' ? 'static' as const : 'auto' as const }));
  }
  return [];
}

/** The rows show a slot (TS1/TS2) when the mode runs on both slots, or DMR+ keeps each static on its own slot. */
export const rowsSlotted = (info: Pick<ModeInfo, 'name' | 'slots' | 'staticsDuplex'> | undefined): boolean => hasSlots(info) || (info?.name === 'dmr' && dmrDuplex(info));

export type RowKind = 'static' | 'auto' | 'dynamic';
/** One row: `slot` is the displayed slot (0 for none), `apiSlot` the one the static API takes, `target` the favorite's target text, `tg` its group number (0 when not a number). */
export interface ListRow { key: string; slot: number; apiSlot: number; target: string; tg: number; kind: RowKind; fav?: Favorite; draft?: boolean; name?: string }

const groupOf = (target: string): number => (/^\d+$/.test(target.trim()) ? Number(target.trim()) : 0);

export interface MergeOpts { slotted: boolean; /** M17: a row target may carry a module ("M17-123 B"), so an extra "M17-123" is that row. */ m17?: boolean; /** The API slot of a row that is not a static (a favorite or the typed target) on a mode with no per-slot rows. */ singleSlot: number }

/** A target that is not a favorite or a static but belongs in the list: the one linked now, or the one typed in the input row (draft). */
export interface Extra { target: string; /** The slot, when the target has one (a linked target on a mode with no slot has none). */ slot?: number; name?: string; draft?: boolean }

/**
 * The favorites plus the statics, one row per slot and target. Order: the statics first (by slot, then talkgroup), then the other favorites in the
 * order given (pinned first, as the server keeps them), then the extras (linked, then typed) that are in neither.
 */
export function mergeRows(favs: readonly Favorite[], statics: readonly StaticEntry[], opts: MergeOpts, extras: readonly Extra[] = []): ListRow[] {
  const show = (apiSlot: number) => (opts.slotted ? apiSlot : 0);
  const rows = new Map<string, ListRow>();
  const sorted = [...statics].sort((a, b) => show(a.slot) - show(b.slot) || a.tg - b.tg || a.slot - b.slot);
  for (const s of sorted) {
    const slot = show(s.slot), key = `${slot}:${s.tg}`;
    const had = rows.get(key);
    if (had) { if (s.kind === 'static' && had.kind === 'auto') had.kind = 'static'; continue; }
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
    rows.set(key, { key, slot, apiSlot: opts.slotted ? slot : opts.singleSlot, target, tg: groupOf(target), kind: 'dynamic', fav: f });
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
  return [...statRows, ...[...rows.values()].filter((r) => !isStatRow(r))];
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

/** The badge of a row. Modes with statics: Static, Auto-static, or Dynamic (with the countdown of the linked BrandMeister row). Others: only the linked row has one. */
export function rowBadge(kind: RowKind, o: { statics: boolean; linked: boolean; bm: boolean; detail?: string; state?: ModeState }): string {
  if (kind === 'static') return 'Static';
  if (kind === 'auto') return 'Auto-static';
  if (o.statics) return o.linked && o.bm ? keepText(o.detail, false) : 'Dynamic';
  return o.linked ? (o.state === 'connecting' ? 'Connecting' : 'Connected') : '';
}

/** The lock button's tooltip and label for a BrandMeister or DMR+ row. */
export function lockLabel(slotted: boolean, slot: number, tg: number, isStatic: boolean): string {
  const at = slotted ? ` ${isStatic ? 'from' : 'on'} TS${slot}` : '';
  return isStatic ? `Remove static TG ${tg}${at}` : `Make TG ${tg} static${at}`;
}
export const AUTO_STATIC_TIP = 'Auto-static comes from your BrandMeister profile; change it in SelfCare';
export const DMR_LOCK_TIP = 'DMR+ logs in again, so the link drops briefly';
export const BM_NO_KEY = 'Set a BrandMeister API key to change static talkgroups.';

// ---- The compact slot line.

/** "Static TG 91", "Static TG 91, TG 93", truncated to `max` talkgroups with "+N" for the rest. */
export function staticsText(tgs: readonly number[], max = 2): string {
  if (!tgs.length) return '';
  const shown = tgs.slice(0, max).map((t, i) => (i === 0 ? `Static TG ${t}` : `TG ${t}`)).join(', ');
  return tgs.length > max ? `${shown} +${tgs.length - max}` : shown;
}

/** Is the mode logged in (it can carry statics)? */
export const loggedIn = (state: ModeState | undefined): boolean => state === 'ready' || state === 'connected' || state === 'connecting';

export interface SlotLineIn {
  /** 1 or 2 on a per-slot mode, 0 on a single line. */
  slot: number;
  /** The statics of the slot (every static on a single line). */
  statics: readonly number[];
  /** Of `statics`, the talkgroups that are only auto-static (BrandMeister's last-used talkgroup, which a disconnect clears): they can be disconnected. */
  auto?: readonly number[];
  /** What is tuned on the slot, if anything. */
  tuned?: Target;
  /** The last talkgroup of the slot. */
  last?: Target;
  state: ModeState | undefined;
}
export interface SlotLine {
  text: string;
  /** What the slot holds: a tuned talkgroup, only statics, or nothing. */
  kind: 'tuned' | 'statics' | 'idle';
  /** The tuned talkgroup is itself a static. */
  tunedStatic: boolean;
  /** "Listening": the slot has statics and nothing tuned. */
  listening: boolean;
  /** The Disconnect button's label: a tuned dynamic or auto-static talkgroup can be disconnected (a static is removed with its lock). */
  disconnect?: string;
  /** The last target to offer Reconnect for: it was dynamic (not a static) and nothing is tuned. */
  reconnect?: Target;
}

/** The text and buttons of a slot (or of the single line of a mode with no slots) of a mode with statics. */
export function slotLine(i: SlotLineIn): SlotLine {
  const lead = i.slot ? `TS${i.slot} · ` : '';
  const up = loggedIn(i.state);
  const group = rowGroup(i.tuned), lastGroup = rowGroup(i.last);
  const auto = i.auto ?? [];
  const trueStatic = (g: number) => i.statics.includes(g) && !auto.includes(g);
  const lastDynamic = i.last && !(lastGroup && trueStatic(lastGroup)) ? i.last : undefined;
  if (i.tuned) {
    const tunedStatic = !!group && i.statics.includes(group);
    const name = group ? `TG ${group}` : targetText(i.tuned);
    const others = staticsText(i.statics.filter((t) => t !== group));
    const text = `${lead}${name} ${tunedStatic ? 'Static' : 'Dynamic'}${others ? ` · ${others}` : ''}`;
    return { text, kind: 'tuned', tunedStatic, listening: false, ...(group && trueStatic(group) ? {} : { disconnect: group ? `Disconnect TG ${group}` : 'Disconnect' }) };
  }
  if (up && i.statics.length) return { text: `${lead}${staticsText(i.statics)}`, kind: 'statics', tunedStatic: false, listening: true, ...(lastDynamic ? { reconnect: lastDynamic } : {}) };
  return { text: i.slot ? `Not connected · TS${i.slot}` : 'Not connected', kind: 'idle', tunedStatic: false, listening: false, ...(lastDynamic && !(up && i.statics.length) ? { reconnect: lastDynamic } : {}) };
}

/** The pieces of a slot card's target line. `head` is "TG 91" (or the target id), `name` the favorite or network name, `badge` the state ("Dynamic · 14 min"), `others` the other statics. */
export interface TargetParts { head: string; name: string; badge: string; others: string }

/** The compact badge of a keepText value: "Dynamic, drops in 14 min" is "Dynamic · 14 min", "Dynamic, may have dropped" is "Dynamic · may have dropped". */
export function compactBadge(keep: string): string {
  return keep.replace(/^Dynamic, drops in (\d+) min$/, 'Dynamic · $1 min').replace(/^Dynamic, /, 'Dynamic · ');
}

/**
 * What a tuned slot says on its card, split into parts. `name` is the label of a matching favorite, else the name the target carries (never the id itself).
 * With a slot line of kind "tuned" the head is "TG 91", the badge is Static, Auto-static or the Dynamic countdown of `detail`, and the other statics follow in `others`;
 * without one (other modes) the head is the target id and there is no badge. An incoming link keeps its whole text as the head.
 */
export function targetParts(t: Target | undefined, o: { line?: SlotLine; detail?: string; auto?: readonly number[]; label?: string }): TargetParts {
  if (!t) return { head: '', name: '', badge: '', others: '' };
  if (t.incoming) return { head: targetText(t), name: '', badge: '', others: '' };
  const own = t.name && t.name !== t.id ? t.name : '';
  const label = o.label && o.label !== t.id ? o.label : '';
  const g = rowGroup(t), ln = o.line;
  if (ln?.kind === 'tuned' && g) {
    const badge = ln.tunedStatic ? ((o.auto ?? []).includes(g) ? 'Auto-static' : 'Static') : compactBadge(keepText(o.detail, false));
    return { head: `TG ${g}`, name: label || own, badge, others: ln.text.split(' · ').slice(1).join(' · ') };
  }
  return { head: t.id, name: label || own, badge: '', others: '' };
}

// ---- The action button of a list row.

/** What a row's button does: Connect, Disconnect (a linked dynamic or auto-static row), or no button (a static row, or an auto-static one not linked). */
export type RowAction = 'connect' | 'disconnect' | 'none';

export function rowAction(o: { kind: RowKind; linked: boolean }): RowAction {
  if (o.kind === 'static') return 'none';
  if (o.kind === 'auto') return o.linked ? 'disconnect' : 'none';
  return o.linked ? 'disconnect' : 'connect';
}

/** The talkgroups of `statics` (those on `slot`, or any with 0) that are auto-static only: a true static of the same talkgroup makes it a static. */
export function autoOnlyTgs(statics: readonly StaticEntry[], slot = 0): number[] {
  const on = statics.filter((x) => !slot || x.slot === slot);
  const real = new Set(on.filter((x) => x.kind === 'static').map((x) => x.tg));
  return [...new Set(on.filter((x) => x.kind === 'auto' && !real.has(x.tg)).map((x) => x.tg))];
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

/** May Reconnect be offered for `last`? Never for a talkgroup known to be static (an auto-static one may: disconnecting it clears it) (on `slot` when the statics are per slot, 0 for any). Unknown statics: pass none. */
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
