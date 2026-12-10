// Pure helpers of the Dashboard (the radio's front panel): the status bar glyphs and when they ask for a look, the radio tiles' tone, timer and
// channel strip, the tuner (its mode chips) and the activity list.
import { evLabel, nodeParts } from './schedules.ts';
import { orderModes, visibleModes, hiddenModes, hasSlots, effectiveSlot, modeChip, slotSuffix, type Chip } from './modes.ts';
import { agoText, durationSec, mmss } from './nowcalling.ts';
import { rowIsTarget } from './tglist.ts';
import { singleModeSlot } from './hatsplit.ts';
import type { Favorite, ModeInfo, ModeState, NodeJSON, NowCall, SchedulesSnapshot, Target } from './types';

/** The status line's short schedule text, '' with no schedules: "Running: Net until 20:30", "Paused", "Next 07:00". */
export function scheduleBrief(snap: SchedulesSnapshot | null | undefined): { text: string; tone: 'ok' | 'warn' | 'muted' } {
  if (!snap || snap.schedules.length === 0) return { text: '', tone: 'muted' };
  const run = snap.active.map((a) => ({ a, s: snap.schedules.find((x) => x.id === a.id) })).find((r) => r.s);
  if (run?.s) return { text: `Running: ${run.s.name || evLabel({ ...run.s, action: 'connect' })} until ${nodeParts(run.a.end).time}`, tone: 'ok' };
  if (!snap.enabled) return { text: 'Schedules paused', tone: 'warn' };
  const next = snap.upcoming[0];
  return next ? { text: `Next ${nodeParts(next.at).time}`, tone: 'muted' } : { text: 'No schedule upcoming', tone: 'muted' };
}

/** Whether the status bar asks for a look (its attention dot, and the schedule notice): a schedule runs, schedules are paused or a window was cancelled, the node is down. */
export function statusOpen(o: { snap?: SchedulesSnapshot | null; nodeDown?: boolean; levelsWarn?: boolean }): boolean {
  const s = o.snap;
  return !!o.nodeDown || !!o.levelsWarn || (!!s && s.schedules.length > 0 && (s.active.length > 0 || !s.enabled || !!s.lastCancel));
}

/** One mode chip of the tuner. `other`: Split, the mode runs on the other slot (it cannot run on both). */
export interface SwitchOption { m: ModeInfo; current: boolean; other: boolean }

/**
 * The modes the Dashboard's mode row lists: every mode in its order, the hidden ones left out unless running.
 * `slot` 1 or 2: Split timeslots, `current` is that slot's mode and `otherMode` the other slot's. Returns the lines and the number of hidden modes.
 */
export function switchOptions(modes: ModeInfo[], hidden: readonly string[] | undefined, current: string, otherMode = '', order?: readonly string[]): { lines: SwitchOption[]; hidden: number } {
  const list = orderModes(modes, order), running = [current, otherMode].filter(Boolean);
  return {
    lines: visibleModes(list, hidden, running).map((m) => ({ m, current: !!current && m.name === current, other: !!otherMode && m.name === otherMode })),
    hidden: hiddenModes(list, hidden, running).length,
  };
}

/** The dot colors of a mode chip (the tuner's and the Dashboard's mode row). */
export const MODE_DOT = { ok: 'bg-ok', err: 'bg-danger', warn: 'bg-warn', off: 'bg-muted/50', unset: 'bg-muted/25' } as const;

/** The classes of a mode chip, `sel` for the one that is selected or running. */
export const modeChipClass = (sel: boolean): string =>
  `flex min-h-11 items-center gap-1.5 rounded border bg-surface-2 px-3.5 text-sm font-semibold text-fg disabled:opacity-40 ${sel ? 'border-accent' : 'border-transparent hover:bg-surface-2/70'}`;

/** The status dot of a mode's chip: in Split a mode is running when it is on a slot, else when it is the node's active one. */
export function modeChipState(m: ModeInfo, split: boolean, node: Pick<NodeJSON, 'active' | 'mode'> | null | undefined): Chip {
  return split ? modeChip(m, m.active ? m.name : '', m.status?.state) : modeChip(m, node?.active ?? '', node?.mode?.state);
}

/** The targets a mode chip reconnects: the remembered talkgroup of each slot of a mode that keeps one per slot, else its one last target.
 * None when the operator disconnected the mode on purpose (`unlinked`): the chip then only starts it, like the node does on start. A slot unlinked
 * on its own (`offSlots`) is left out. `last` itself stays for display and the Reconnect buttons. */
export function chipTargets(m: Pick<ModeInfo, 'last' | 'lastSlots' | 'slots' | 'unlinked' | 'offSlots'> | undefined): Target[] {
  if (!m || m.unlinked) return [];
  const off = (t: Target) => !!t.slot && !!m.offSlots?.includes(t.slot);
  if (hasSlots(m) && m.lastSlots?.length) return m.lastSlots.filter((t) => !!t?.id && !off(t));
  return m.last?.id && !off(m.last) ? [m.last] : [];
}

const tName = (t: Target): string => t.name || t.id;

/** What a click on a Dashboard mode chip does: nothing (it runs already), the setup link (not set up), switch at once (one radio) or ask which timeslot (Split). */
export type ChipAction = { kind: 'none' } | { kind: 'setup'; href: string } | { kind: 'switch'; targets: Target[] } | { kind: 'ask'; targets: Target[] };

export function chipAction(m: ModeInfo, o: { split: boolean; running: boolean }): ChipAction {
  if (!m.configured) return { kind: 'setup', href: connectionHref(m.name) };
  if (o.running) return { kind: 'none' };
  const targets = chipTargets(m);
  return o.split ? { kind: 'ask', targets } : { kind: 'switch', targets };
}

/** The accessible name of a Dashboard mode chip. `slot`: Split, the timeslot a running mode is on. */
export function chipLabel(title: string, m: ModeInfo, o: { running: boolean; slot?: number }): string {
  if (!m.configured) return `Set up ${title}`;
  if (o.running) return `${title}${slotSuffix(o.slot)} is running`;
  const targets = chipTargets(m);
  return `Switch to ${title}${targets.length ? ` and reconnect ${targets.map(tName).join(' and ')}` : ''}`;
}

/** The elapsed "mm:ss" of the call on a tile, '' when nobody talks. */
export const cardTimer = (call: NowCall | null | undefined, now: number): string => (call?.active ? mmss(durationSec(call, now) ?? 0) : '');

/** A link that opens a mode's settings popup on the Dashboard (the router opens it and drops the query again). */
export const connectionHref = (mode: string): string => `#/?mode=${encodeURIComponent(mode)}`;

/** The mode a Dashboard URL asks the settings popup for (#/?mode=ysf, also what the old #/connections?mode=ysf becomes), '' for none. */
export const settingsModeParam = (query: string): string => new URLSearchParams(query).get('mode') ?? '';

/**
 * The saved order after the shown modes were re-ordered: the hidden modes stay in their places, the shown ones fill the other places in the
 * new order. `all` is the whole list in its current order, `shown` the shown names in their new order. Unknown names in `shown` are ignored.
 */
export function mergeShownOrder(all: readonly string[], shown: readonly string[]): string[] {
  const set = new Set(shown), next = shown.filter((n) => all.includes(n));
  let i = 0;
  return all.map((n) => (set.has(n) ? next[i++] : n));
}

// ---- The status bar.

/** One glyph of the status bar: a short word, its tone and the full text for screen readers and the tooltip. */
export interface StatusGlyph { key: 'radio' | 'ptt' | 'cos' | 'id' | 'sched'; text: string; tone: 'ok' | 'warn' | 'danger' | 'muted'; label: string }

type StatusNode = Pick<NodeJSON, 'radio' | 'id'>;

/** The station ID glyph's word: "ID 3 min", "ID due", "ID off", "ID on". */
export function idShort(id: StatusNode['id'] | undefined, now: number): { text: string; owed: boolean; long: string } {
  if (!id) return { text: '', owed: false, long: '' };
  if (id.kind === 'cw-hat') {
    if (!id.enabled) return { text: 'ID off', owed: false, long: 'CW ID on the hat: off' };
    if (id.owed) return { text: 'ID due', owed: true, long: 'CW ID on the hat: on, ID due' };
    if (!id.last || id.last.startsWith('0001-')) return { text: 'ID on', owed: false, long: 'CW ID on the hat: on' };
    const ago = agoText((now - Date.parse(id.last)) / 1000);
    return { text: `ID ${ago.replace(/ ago$/, '')}`, owed: false, long: `CW ID on the hat: on, sent ${ago}` };
  }
  if (!id.enabled) return { text: 'ID off', owed: false, long: 'Station ID off' };
  if (id.owed) return { text: 'ID due', owed: true, long: `Station ID due${id.why ? ` (${id.why})` : ''}` };
  if (!id.last) return { text: 'ID on', owed: false, long: 'Station ID on' };
  const ago = agoText((now - Date.parse(id.last)) / 1000);
  return { text: `ID ${ago.replace(/ ago$/, '')}`, owed: false, long: `Station ID sent ${ago}` };
}

/**
 * The glyphs of the status bar, left to right: the radio (hat or sound chip), PTT, COS, the station ID and the schedule. Quiet (muted) unless
 * something is on or needs a look: PTT keyed is red, COS open is green, an ID due or a missing radio is amber/red.
 */
export function statusGlyphs(node: StatusNode, sched: { text: string; tone: 'ok' | 'warn' | 'muted' }, now: number): StatusGlyph[] {
  const r = node.radio;
  const hat = r.kind === 'mmdvm';
  const radio: StatusGlyph = hat
    ? { key: 'radio', text: 'Hat', tone: r.modem === 'ready' ? 'ok' : !r.modem || r.modem === 'starting' ? 'warn' : 'danger', label: `MMDVM hat ${r.modem || 'starting'}` }
    : r.present ? { key: 'radio', text: 'Radio', tone: 'ok', label: 'Radio ready' } : { key: 'radio', text: 'No radio', tone: 'warn', label: 'No radio interface found' };
  const out: StatusGlyph[] = [
    radio,
    { key: 'ptt', text: 'PTT', tone: r.ptt ? 'danger' : 'muted', label: r.ptt ? 'PTT on: the node is transmitting' : 'PTT off' },
    { key: 'cos', text: 'COS', tone: r.cos ? 'ok' : 'muted', label: r.cos ? 'COS active: the radio is receiving' : 'COS idle' },
  ];
  const id = idShort(node.id, now);
  if (id.text) out.push({ key: 'id', text: id.text, tone: id.owed ? 'warn' : 'muted', label: id.long });
  const short = schedShort(sched.text);
  if (short) out.push({ key: 'sched', text: short, tone: sched.tone, label: sched.text });
  return out;
}

/** The schedule glyph's word from scheduleBrief's text: "till 20:30" (one runs), "Paused", "07:00" (the next); '' when none is upcoming. */
export function schedShort(text: string): string {
  const until = / until (\S+)$/.exec(text);
  if (until) return `till ${until[1]}`;
  if (text === 'Schedules paused') return 'Paused';
  const next = /^Next (\S+)/.exec(text);
  return next ? next[1] : '';
}

// ---- The radio tiles.

/** The look of a tile: nothing running, idle, linked, the node transmitting a network call (red), receiving the local station (accent), working, or an error. */
export type TileTone = 'off' | 'idle' | 'linked' | 'busy' | 'tx' | 'rx' | 'error';

export function tileTone(o: { mode: string; state?: ModeState; live?: 'local' | 'remote'; linked: boolean }): TileTone {
  if (!o.mode) return 'off';
  if (o.live === 'remote') return 'tx';
  if (o.live === 'local') return 'rx';
  if (o.state === 'error') return 'error';
  if (o.state === 'connecting' || o.state === 'starting') return 'busy';
  return o.linked ? 'linked' : 'idle';
}

/** The words of a tile's state chip (screen readers hear them too). */
export const TONE_TEXT: Record<TileTone, string> = { off: 'Off', idle: 'Idle', linked: 'Linked', busy: 'Connecting', tx: 'TX', rx: 'RX', error: 'Error' };

/**
 * The pinned favorites of other modes a tile's channel strip offers after its own favorites (one tap switches the mode and connects).
 * `blocked`: modes that cannot go on this tile (Split: the mode running on the other slot).
 */
export const stripPins = (pins: readonly Favorite[], mode: string, blocked: readonly string[] = []): Favorite[] =>
  pins.filter((p) => p.mode !== mode && !blocked.includes(p.mode));

/** What a radio tile says about its link: its mode, timeslot (0: the one tile), the target id linked (if any) and the mode's info. */
export interface PinTile { mode: string; slot: number; cur?: string; info?: Pick<ModeInfo, 'slots'> }

/**
 * A pinned favorite is linked when a tile of its mode is linked to its target. On a duplex hat (the mode on two tiles, TS1 and TS2) the tile
 * must also be the favorite's slot, as for `duplexFavorites`; in Split (one tile per mode) and on one tile the slot plays no part.
 */
export function pinLinked(f: Pick<Favorite, 'mode' | 'target' | 'slot'>, tiles: readonly PinTile[]): boolean {
  const same = tiles.filter((c) => c.mode === f.mode);
  return same.some((c) => !!c.cur && rowIsTarget(f.target, c.cur, f.mode === 'm17')
    && (same.length < 2 || (hasSlots(c.info) ? effectiveSlot(f.slot) : singleModeSlot(c.info)) === c.slot));
}
