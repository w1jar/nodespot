// Pure helpers of the Dashboard (the radio's front panel): the status bar glyphs and when they ask for a look, the radio tiles' tone, timer and
// channel strip, the tuner (its mode chips) and the activity list.
import { evLabel, nodeParts } from './schedules.ts';
import { rowModes, hasModule, hasSlots, hasTarget, effectiveSlot, modeChip, modeTitle, slotSuffix, type Chip } from './modes.ts';
import { agoText, durationSec, mmss } from './nowcalling.ts';
import { hangText, hasStatics, modeStatics, rowIsTarget, staticsKnown, type TGIFLike } from './tglist.ts';
import { singleModeSlot } from './hatsplit.ts';
import type { BMState, Favorite, Hang, ModeInfo, ModeState, NodeJSON, NowCall, NowCalling, SchedulesSnapshot, Talker, Target } from './types';

/** The Dashboard's ASL registration alert text, '' for none: only a failed registration attempt (a lastError) raises it, not the moment before the first one lands. */
export function regAlertText(node: Pick<NodeJSON, 'active' | 'registration'> | null | undefined): string {
  const r = node?.registration;
  const err = r?.lastError?.trim() ?? '';
  return node?.active === 'allstar' && r && !r.registered && err ? `ASL registration: ${err}` : '';
}

/** The Dashboard's alert when a node refused our outgoing ASL link right after we registered, '' for none (or once `until` has passed). The text stays the same while it shows, so hiding it sticks. */
export function refusedAlertText(node: Pick<NodeJSON, 'refusedOut'> | null | undefined, now: number): string {
  const r = node?.refusedOut;
  if (!r) return '';
  const until = Date.parse(r.until);
  if (Number.isNaN(until) || now >= until) return '';
  const cause = r.cause?.trim() ? ` (${r.cause.trim()})` : '';
  return `ASL: node ${r.node} refused the link${cause}. This node registered with AllStarLink at ${nodeParts(r.registered).time}, and other nodes may refuse it for up to ~10 min until their node lists update. Try again after ${nodeParts(r.until).time}.`;
}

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
 * The modes the Dashboard's mode row lists: the added modes in their order, and a running mode that was not added (so it can be seen and stopped).
 * `current` is the running mode (Split: slot 1's) and `otherMode` the other slot's.
 */
export function switchOptions(modes: ModeInfo[], added: readonly string[], current: string, otherMode = '', order?: readonly string[]): { lines: SwitchOption[] } {
  const running = [current, otherMode].filter(Boolean);
  return { lines: rowModes(modes, added, running, order).map((m) => ({ m, current: !!current && m.name === current, other: !!otherMode && m.name === otherMode })) };
}

/** The dot colors of a mode chip (the tuner's and the Dashboard's mode row). */
/** The label of a chip of a mode that is not set up yet (a cue besides the dot's colour). */
export const SETUP_TEXT = 'Set up';

export const MODE_DOT = { ok: 'bg-ok', err: 'bg-danger', warn: 'bg-warn', off: 'bg-muted/50', unset: 'bg-muted/25' } as const;

/** The classes of a mode chip, `sel` for the one that is selected or running. */
export const modeChipClass = (sel: boolean): string =>
  `flex min-h-11 items-center gap-1.5 rounded border px-3.5 text-sm font-semibold text-fg disabled:opacity-40 ${sel ? 'border-accent bg-surface-2' : 'border-transparent bg-surface-2 hover:bg-surface-2/70'}`;

/** The status dot of a background mode's chip: green (running, not the active mode). */
export const BG_DOT = 'bg-ok';

/** The status dot of a mode's chip while it transmits (a background mode: while a call is heard on it): pulsing red. */
export const BG_TALK_DOT = 'bg-danger motion-safe:animate-pulse';

/** The status dot of a mode's chip while the mode is on and connected but waiting: nothing is tuned and it has no statics (pale green). */
export const IDLE_DOT = 'bg-ok/25';

/**
 * Whether a mode that is on (the running one, or one in the background) is logged in (ready or connected) with nothing to listen to: no target is tuned (on any slot) and the mode
 * has no statics (BrandMeister Homebrew, DMR+, TGIF with a token keep them). A mode with no targets at all (Parrot) is never idle. When the statics cannot be
 * told yet (BrandMeister's or TGIF's are not loaded) the answer is false, so the dot stays plain green rather than claiming "no statics".
 */
export function chipIdle(m: ModeInfo, o: { running: boolean; split: boolean; node: Pick<NodeJSON, 'mode' | 'background'> | null | undefined; bm?: Pick<BMState, 'subscriptions'> | null; tgif?: TGIFLike | null }): boolean {
  if (!m.configured || !hasTarget(m)) return false;
  const b = o.running ? undefined : o.node?.background?.find((x) => x.mode === m.name);
  const st = o.running ? (o.split ? m.status : o.node?.mode) : b;
  if (!st || (st.state !== 'ready' && st.state !== 'connected')) return false; // ready: logged in, nothing linked
  if (st.target || st.slots?.some((x) => !!x.target)) return false;
  if (m.name === 'tgif' ? !o.tgif : hasStatics(m, o.tgif) && !staticsKnown(m, o.bm, o.tgif)) return false;
  return modeStatics(m, o.bm, o.tgif).length === 0;
}

/** The status dot of a favorite (tuner row, dashboard favorite or pin), by our own node only: grey when it is not connected, green when it is (the tuned target,
 * or a DMR static of the slot), pulsing red while a call comes through our node on it. `tx` counts only when `linked`. The label is the dot's accessible name. */
export function favStatusDot(linked: boolean, tx: boolean): { cls: string; label: string } {
  if (!linked) return { cls: 'bg-muted/50', label: 'Not connected' };
  return tx ? { cls: BG_TALK_DOT, label: 'Call in progress' } : { cls: BG_DOT, label: 'Connected' };
}

/** Whether a running mode's chip shows a call: a network call of that mode is in progress (Now calling, live; one per timeslot in Split) or, with one
 * radio, the node's mode has a network talker, unless the local station has the receiver. Both follow the air per mode. The radio's PTT is not
 * used: after a switch the hat still sends the previous mode's call out of its buffer, which lit the new mode's chip. The mode list's status
 * (m.status) is a snapshot read now and then, so it is not used either: it missed calls and kept old ones. */
export function chipTx(m: ModeInfo, running: boolean, split: boolean, node: Pick<NodeJSON, 'radio' | 'mode'> | null | undefined, nowcalling?: Pick<NowCalling, 'current' | 'calls'> | null): boolean {
  if (!running) return false;
  const calls = nowcalling?.calls?.length ? nowcalling.calls : nowcalling?.current ? [nowcalling.current] : [];
  const call = calls.some((c) => c.active !== false && c.kind === m.name && c.via !== 'rf');
  if (split) return call;
  const t = node?.mode;
  const net = [t?.talker, ...(t?.talkers ?? []), ...(t?.slots?.map((x) => x.talker) ?? [])].some((x) => !!x && x.via !== 'rf');
  return !node?.radio?.rxActive && (net || call);
}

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

/** A background mode's chip: 'talking' while a call is in progress on it, 'on' while it only runs, '' for a mode that is not in the background (or is the active one). The node status (pushed live) decides; the mode list's flag is the fallback until it arrives. */
export function chipBackground(m: ModeInfo, running: boolean, node?: Pick<NodeJSON, 'background'> | null): '' | 'on' | 'talking' {
  if (running) return '';
  const b = node?.background?.find((x) => x.mode === m.name);
  if (b) return b.talker ? 'talking' : 'on';
  return node?.background || !m.background ? '' : 'on';
}

/** The mode to make active when the active mode `except` is turned off: the first mode of the mode row (`row`, the added modes in their order) that runs
 * in the background, or '' (no mode). A mode taken off the row never comes back this way. Only the node status counts (a mode only flagged for the
 * background but not running is not one); the parrot never stays in the background. */
export function firstBackground(row: readonly string[], node: Pick<NodeJSON, 'background'> | null | undefined, except: string): string {
  const bg = new Set((node?.background ?? []).map((b) => b.mode));
  return row.find((n) => n !== except && n !== 'echotest' && bg.has(n)) ?? '';
}

/** The accessible name of a Dashboard mode chip. `slot`: Split, the timeslot a running mode is on. */
export function chipLabel(title: string, m: ModeInfo, o: { running: boolean; slot?: number; node?: Pick<NodeJSON, 'background'> | null }): string {
  const bg = chipBackground(m, o.running, o.node);
  if (bg) return `${title}: running in the background${bg === 'talking' ? ', call in progress' : ''}. Switch to ${title}`;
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
 * The first one names the kind of node, MMDVM or Analog: a SHARI PiHat is a hat too, and "radio" is the one in your hand. Its label says only what the node
 * sees: behind a USB interface the radio itself may be off.
 */
export function statusGlyphs(node: StatusNode, sched: { text: string; tone: 'ok' | 'warn' | 'muted' }, now: number): StatusGlyph[] {
  const r = node.radio;
  const hat = r.kind === 'mmdvm';
  const radio: StatusGlyph = hat
    ? { key: 'radio', text: 'MMDVM', tone: r.modem === 'ready' ? 'ok' : !r.modem || r.modem === 'starting' ? 'warn' : 'danger', label: `MMDVM hat ${r.modem || 'starting'}` }
    : r.present ? { key: 'radio', text: 'Analog', tone: 'ok', label: r.sa818 || r.preset?.startsWith('k4h818') ? 'Radio board ready' : 'USB radio interface ready' } : { key: 'radio', text: 'No radio', tone: 'warn', label: 'No radio interface found' };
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

/** The look of a tile: nothing running, idle, linked, the node transmitting a network call (red), receiving the local station (accent), receiving it with nothing linked (flashing), working, or an error. */
export type TileTone = 'off' | 'idle' | 'linked' | 'busy' | 'tx' | 'rx' | 'nolink' | 'error';

export function tileTone(o: { mode: string; state?: ModeState; live?: 'local' | 'remote'; linked: boolean; notLinked?: boolean }): TileTone {
  if (!o.mode) return 'off';
  if (o.live === 'remote') return 'tx';
  if (o.notLinked) return 'nolink';
  if (o.live === 'local') return 'rx';
  if (o.state === 'error') return 'error';
  if (o.state === 'connecting' || o.state === 'starting') return 'busy';
  return o.linked ? 'linked' : 'idle';
}

/** The words of a tile's state chip (screen readers hear them too). */
export const TONE_TEXT: Record<TileTone, string> = { off: 'Off', idle: 'Idle', linked: 'Linked', busy: 'Connecting', tx: 'TX', rx: 'RX', nolink: 'Not linked', error: 'Error' };

/** The state word of a tile: the echo test links to nothing, so a "linked" parrot is "Ready". */
/** The title of a radio tile: the mode's title; the AllStar mode's carries this station's node number ("ASL 1999"). */
export function tileTitle(name: string, list?: ModeInfo[]): string {
  const t = modeTitle(name, list);
  const node = name === 'allstar' ? list?.find((m) => m.name === name)?.settings?.values?.node?.trim() : '';
  return node ? `${t} ${node}` : t;
}

/** Only an analog radio or a D-Star hat (`onAir`) transmits a D-Star call. Elsewhere it is heard in the browser only, so its tile says "Call", not "TX". */
export const toneText = (tone: TileTone, mode = '', onAir = false): string => (tone === 'linked' && mode === 'echotest' ? 'Ready' : tone === 'tx' && mode === 'dstar' && !onAir ? 'Call' : TONE_TEXT[tone]);

/**
 * The pinned favorites that show on the Dashboard: those of the modes in the mode row. The others are only hidden (they stay stored, with their
 * place in the Pinned order), so adding the mode again brings them back in the same positions.
 */
export const shownPins = <T extends { mode: string }>(pins: readonly T[], rowModeNames: readonly string[]): T[] => pins.filter((p) => rowModeNames.includes(p.mode));

/** The whole Pinned order after the shown pins were re-ordered: the hidden pins keep their places, the shown ones fill the others in the new order. */
export function mergePinOrder(all: readonly number[], shown: readonly number[]): number[] {
  const set = new Set(shown), next = shown.filter((n) => all.includes(n));
  let i = 0;
  return all.map((n) => (set.has(n) ? next[i++] : n));
}

/**
 * The pinned favorites of other modes a tile's channel strip offers after its own favorites (one tap switches the mode and connects).
 * `blocked`: modes that cannot go on this tile (Split: the mode running on the other slot).
 */
export const stripPins = (pins: readonly Favorite[], mode: string, blocked: readonly string[] = []): Favorite[] =>
  pins.filter((p) => p.mode !== mode && !blocked.includes(p.mode));

/** What a radio tile (or a background mode) says about its link: its mode, timeslot (0: the one tile), the target id linked (if any) and the mode's
 * info. `tx`: the node transmits a network call there (a background mode: a call is heard on it). */
export interface PinTile {
  mode: string; slot: number; cur?: string; info?: Pick<ModeInfo, 'slots'>; tx?: boolean;
  /** The talkgroups that are statics of the tile's slot (the status dot counts them as linked, the pin highlight does not). */
  statics?: readonly number[];
  /** The talkgroup of the network call the tile plays now, when known. */
  liveTg?: string;
  /** A mode running in the background, not on the radio: it lights a pin's dot, never its outline (pinOn). */
  background?: boolean;
}

/** The targets the background modes are tuned to, as PinTiles: one per linked slot of a mode on both slots of a duplex hat, else one. Each carries
 * the statics of its slot (modeStatics: BrandMeister's need `bm`, DMR+'s come with the mode) and the talkgroup of the call heard on it, so the pins'
 * dots follow a background mode as they follow a tile. */
export function backgroundPinTiles(node: Pick<NodeJSON, 'background'> | null | undefined, modes: readonly ModeInfo[], bm: Pick<BMState, 'subscriptions'> | null = null): PinTile[] {
  return (node?.background ?? []).flatMap((b) => {
    const info = modes.find((m) => m.name === b.mode);
    const st = modeStatics(info, bm);
    const tgs = (slot: number): number[] => [...new Set(st.filter((x) => !slot || x.slot === slot).map((x) => x.tg))];
    if (b.slots?.length) return b.slots.map((s) => ({ mode: b.mode, slot: s.slot, cur: s.target?.id, info, tx: !!s.talker, statics: tgs(s.slot), liveTg: s.talker?.target, background: true }));
    return [{ mode: b.mode, slot: 0, cur: b.target?.id, info, tx: !!b.talker, statics: tgs(0), liveTg: b.talker?.target, background: true }];
  });
}

/**
 * A pinned favorite is linked when a tile of its mode (or the mode in the background) is linked to its target. On a duplex hat (the mode on two tiles, TS1 and TS2) the tile
 * must also be the favorite's slot, as for `duplexFavorites`; in Split (one tile per mode) and on one tile the slot plays no part.
 */
const pinTiles = (f: Pick<Favorite, 'mode' | 'target' | 'slot'>, tiles: readonly PinTile[]): PinTile[] => {
  const same = tiles.filter((c) => c.mode === f.mode);
  return same.filter((c) => !!c.cur && rowIsTarget(f.target, c.cur, hasModule(f.mode))
    && (same.length < 2 || (hasSlots(c.info) ? effectiveSlot(f.slot) : singleModeSlot(c.info)) === c.slot));
};

export const pinLinked = (f: Pick<Favorite, 'mode' | 'target' | 'slot'>, tiles: readonly PinTile[]): boolean => pinTiles(f, tiles).length > 0;

/** The pin has the blue outline: the radio is on it now, so its mode is on a tile and tuned to it. A pin linked by a background mode has only its dot. */
export const pinOn = (f: Pick<Favorite, 'mode' | 'target' | 'slot'>, tiles: readonly PinTile[]): boolean => pinLinked(f, tiles.filter((c) => !c.background));

/** The tuned target plays a call when its tile plays a network call that is on it: a call to a static of the slot is not. A call with no talkgroup
 * known (and a background mode) counts, as before. */
const tunedTalking = (f: Pick<Favorite, 'target'>, c: Pick<PinTile, 'tx' | 'liveTg'>, m17 = false): boolean => !!c.tx && (!c.liveTg || rowIsTarget(f.target, c.liveTg, m17));

/** A pinned favorite transmits when a tile linked to it plays a call to it. */
export const pinTx = (f: Pick<Favorite, 'mode' | 'target' | 'slot'>, tiles: readonly PinTile[]): boolean => pinTiles(f, tiles).some((c) => tunedTalking(f, c, hasModule(f.mode)));

/** The tiles where the favorite's talkgroup is a static of the tile's slot (same slot rule as pinTiles). */
const staticTiles = (f: Pick<Favorite, 'mode' | 'target' | 'slot'>, tiles: readonly PinTile[]): PinTile[] => {
  const same = tiles.filter((c) => c.mode === f.mode);
  return same.filter((c) => !!c.statics?.some((t) => String(t) === f.target)
    && (same.length < 2 || (hasSlots(c.info) ? effectiveSlot(f.slot) : singleModeSlot(c.info)) === c.slot));
};

/** A static plays a call when the tile plays a network call whose talkgroup is this one (unknown talkgroup: not lit). */
const staticTalking = (f: Pick<Favorite, 'target'>, c: Pick<PinTile, 'tx' | 'liveTg'>, m17 = false): boolean => !!c.tx && !!c.liveTg && rowIsTarget(f.target, c.liveTg, m17);

/** The pin's status dot is linked like pinLinked, and also when the talkgroup is a static of a tile's slot. The outline is pinOn's. */
export const pinDotLinked = (f: Pick<Favorite, 'mode' | 'target' | 'slot'>, tiles: readonly PinTile[]): boolean => pinLinked(f, tiles) || staticTiles(f, tiles).length > 0;

/** The pin's dot pulses red like pinTx, and for a static while its tile plays a network call to that talkgroup. */
export const pinDotTx = (f: Pick<Favorite, 'mode' | 'target' | 'slot'>, tiles: readonly PinTile[]): boolean =>
  pinTx(f, tiles) || staticTiles(f, tiles).some((c) => staticTalking(f, c, hasModule(f.mode)));

/** The pin has the red outline: the node transmits a call to it now, on a mode the radio is on (not one in the background). */
export const pinOnTx = (f: Pick<Favorite, 'mode' | 'target' | 'slot'>, tiles: readonly PinTile[]): boolean => pinDotTx(f, tiles.filter((c) => !c.background));

/** The tiles as the Now Calling map shows them on one timeslot (0: all): a call on the other timeslot outlines no pin there. The links stay; the dots take the tiles as they are. */
export const slotView = (tiles: readonly PinTile[], slot: number): PinTile[] => tiles.map((c) => (slot && !c.background && c.slot && c.slot !== slot ? { ...c, tx: false } : c));

/** The dot of a favorite under one tile (hang: the tile's call hang is on this favorite's talkgroup, so its dot pulses): linked when tuned or a static of the tile; red when tuned and the tile plays a network call (tx), or a static and the call is its talkgroup. */
export function favDot(f: Pick<Favorite, 'mode' | 'target'>, c: Pick<PinTile, 'cur' | 'tx' | 'statics' | 'liveTg'> & { hang?: Hang; nowMs?: number }): { linked: boolean; tx: boolean; hang: boolean } {
  const dot = (linked: boolean, tx: boolean) => ({ linked, tx, hang: !tx && !!c.hang && String(c.hang.tg) === f.target && hangText(c.hang, c.nowMs ?? Date.now()) !== '' });
  if (c.cur && rowIsTarget(f.target, c.cur, hasModule(f.mode))) return dot(true, tunedTalking(f, c, hasModule(f.mode)));
  if (c.statics?.some((t) => String(t) === f.target)) return dot(true, staticTalking(f, c));
  return dot(false, false);
}
