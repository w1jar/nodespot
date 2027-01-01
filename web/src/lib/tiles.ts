// The Dashboard's radio tiles as plain data, shared by the tiles (SlotCards), the Listen bar and the keeper that has Listen follow its tile
// (ListenKeeper): one computation, so they always agree. Actions (disconnect, reconnect, follow a caller) are passed in.
import { effectiveSlot, hasModule, hdLinks, favoritesInOrder, modeTitle, perSlotActive, slotLocal, slotViews, targetTag, targetText } from './modes.ts';
import { canReconnect, modeStatics, orderFavorites, orderTgs, rowIsTarget, slotLine, staticsFit, staticsKnown, targetParts, type SlotLine, type StaticsFit } from './tglist.ts';
import { who } from './nowcalling.ts';
import { duplexFavorites, duplexSlotTiles, isSplit, singleModeSlot, slotCards, splitFavorites, usesSlotText } from './hatsplit.ts';
import type { BMState, Hang, Favorite, ModeInfo, ModeState, ModeStatus, NodeJSON, NowCall, NowCalling, Talker, Target } from './types';
import type { followTalker } from './callsheet.svelte';

/** The `rx` field of a DMR tile with statics or a connected talkgroup: the talkgroup of the network call playing now (a talker from the network whose target is all digits; not our own radio's call). */
function rxOf(on: boolean | undefined, t: { target?: string; via?: string } | undefined): { rx?: number } {
  return on && t?.target && !t.via && /^\d+$/.test(t.target) ? { rx: Number(t.target) } : {};
}

/** What one card shows. */
export interface Model {
  /** 1 or 2: a slot card of a duplex hat; 0: the one card of every other radio. */
  slot: 0 | 1 | 2; mode: string; state?: ModeState; info?: ModeInfo;
  /** The target line: "TG 91" (mono), its name, the state badge and the other statics; muted when it is no target ("Not connected", "No target"). */
  head?: string; /** Set when the head is a statics list: the component fits it to the width. */ fit?: StaticsFit; name?: string; badge?: string; others?: string; mono: boolean; listening: boolean;
  /** The call hang while the tile is Listening: its talkgroup and end. */
  hang?: Hang;
  /** The talkgroup a network call is playing on, on a slot with statics or a connected talkgroup (DMR modes with statics). */
  rx?: number;
  /** A talkgroup is connected on the slot (a DMR mode with statics): the badge is its countdown. */
  tuned?: boolean;
  /** The id of the target linked on this slot, for the highlighted favorite. */
  cur?: string;
  /** IPSC3: the tuned talkgroup's link on the server is down (timed out). The tune is kept: a key-up links it again, and so does `relink`. `downLabel` names it with its number, as the tile head shows the call channel by then: "TG 91 WorldWide" (the favorite's label or the network's name), else "TG 91".
   * When the slot has statics (the server's call channel) the server sends those again, so the line reads them (Listening) and the timed-out talkgroup is only named below. */
  linkDown?: boolean; downLabel?: string; relink?: () => void;
  /** IPSC3: the tuned talkgroup's link is up; it drops at `until` (ms) with no more voice on it, or `seconds` after the call that holds it now (no `until`). */
  drops?: { until?: number; seconds: number };
  /** D-Star REF: the linked reflector lets the node listen only (ModeStatus.receiveOnly). */
  listenOnly?: boolean;
  /** The HD badge. 'on': the AllStar link has Opus, 48 kHz audio. 'off': the ASL tile while HD connections are off in the mode's settings. */
  hd?: 'on' | 'off';
  /** The tile reads "Not connected": its talker row is hidden (its space is kept) and Listen waits. */
  idle?: boolean;
  /** Duplex: the mode uses the other slot only. */
  uses?: string;
  unlink?: { label: string; fn: () => void }; reconnect?: { t: Target; fn: () => void };
  talker?: Talker; local: boolean; get?: ReturnType<typeof followTalker>;
  localTx: boolean;
  /** The local transmission goes nowhere (radio.rxNotLinked). */
  notLinked?: boolean;
  /** Where the local transmission goes ("TG 91"), on an analog radio with something linked. */
  txTo?: string;
  now?: NowCalling['current'];
  live?: 'local' | 'remote'; favs: Favorite[];
  /** The talkgroups that are statics of this tile's slot, and the talkgroup of the call it plays now (when known): for the favorites' status dots. */
  statics?: number[]; liveTg?: string;
}

/** Who talks on the tile now, as push-to-talk sees it: null when nobody (the key is free). */
export function busyOf(c: Pick<Model, 'localTx' | 'talker' | 'now'>, own: string | undefined): string | null {
  if (c.localTx) return own || 'You';
  const t = c.talker;
  if (t) return t.callsign || (t.id ? `ID ${t.id}` : t.via === 'web' ? 'Web' : '');
  return c.now ? who(c.now) : null;
}

/** What the talker row says under the callsign while the local station transmits. */
export function localTxText(c: Pick<Model, 'notLinked' | 'txTo'>, title: string): string {
  return c.notLinked ? 'Not linked, transmission was not sent' : `Radio · sending to ${c.txTo || title}`;
}

/** The things a tile can do and the data it is built from. */
export interface TileInput { node: NodeJSON | null | undefined; modes: ModeInfo[]; favorites: Favorite[]; bm: BMState | null; nowcalling: NowCalling | null | undefined; /** Settings.staticOrder: the user's order of each mode's statics. */ staticOrder?: Record<string, number[]> }
export interface TileActs {
  unlinkSlot(slot: number): void; unlinkMode(): void; reconnectSlot(mode: string, t: Target, slot: number): void;
  followTalker: typeof followTalker;
}

/** Whether the tiles read BrandMeister's state (statics): the caller keeps it loaded (trackBM) while this is true. */
export function bmWatched(node: NodeJSON | null | undefined, modes: ModeInfo[]): boolean {
  const active = node?.active ?? '';
  const modeInfo = modes.find((m) => m.name === active);
  return isSplit(node) ? slotCards(node, modes).some((c) => c.mode === 'bm' && c.info?.connection === 'homebrew') : active === 'bm' && modeInfo?.connection === 'homebrew';
}

/** Whether the tuned target `id` has its IPSC3 link down (ModeStatus.linkDown); `slot` is a per-slot tile's timeslot, 0 to match any. */
export function linkIsDown(st: Pick<ModeStatus, 'linkDown'> | undefined, id: string | undefined, slot = 0): boolean {
  return !!id && (st?.linkDown ?? []).some((d) => String(d.tg) === id.trim() && (!slot || !d.slot || d.slot === slot));
}

/** When the IPSC3 link of the tuned target `id` drops (ModeStatus.linkUp), as Model.drops; undefined when it has none. `slot` as in linkIsDown. */
export function linkDrops(st: Pick<ModeStatus, 'linkUp'> | undefined, id: string | undefined, slot = 0): Model['drops'] {
  const u = id ? (st?.linkUp ?? []).find((d) => String(d.tg) === id.trim() && (!slot || !d.slot || d.slot === slot)) : undefined;
  if (!u) return undefined;
  const until = u.until ? Date.parse(u.until) : NaN;
  return Number.isNaN(until) ? { seconds: u.seconds } : { until, seconds: u.seconds };
}

/** "1:12": the time left of a link that drops (Model.drops) at `nowMs`. */
export function dropsText(d: NonNullable<Model['drops']>, nowMs: number): string {
  const left = d.until === undefined ? d.seconds : Math.max(0, Math.ceil((d.until - nowMs) / 1000));
  return `${Math.floor(left / 60)}:${String(left % 60).padStart(2, '0')}`;
}

export function tileModels(inp: TileInput, acts: TileActs): Model[] {
  const { node, modes, nowcalling } = inp;
  const favorites = orderFavorites(inp.favorites, inp.staticOrder);
  const { unlinkSlot, unlinkMode, reconnectSlot, followTalker } = acts;
  const split = isSplit(node);
  const duplex = duplexSlotTiles(node, modes, node?.active);
  // BrandMeister's statics and DMR+'s (the mode list) make a slot's line read "TG 91 Static" instead of "Not connected".
  const active = node?.active ?? '';
  const modeInfo = modes.find((m) => m.name === active);
  const bmWatch = bmWatched(node, modes);
  const statics = modeStatics(modeInfo, bmWatch ? inp.bm : null);
  const known = !!active && staticsKnown(modeInfo, bmWatch ? inp.bm : null);
  const staticTgs = (slot: number): number[] => orderTgs(statics.filter((x) => !slot || x.slot === slot).map((x) => x.tg), inp.staticOrder?.[active]);
  const talkersNow = () => [node?.mode?.talker, ...(node?.mode?.talkers ?? []), ...(node?.mode?.slots?.map((s) => s.talker) ?? [])];
  /** The label of the favorite that names this target on the mode (the one of this slot first). */
  const favLabel = (mode: string, t: Target | undefined, slot: number): string => {
    if (!t) return '';
    const fs = favorites.filter((f) => f.mode === mode && rowIsTarget(f.target, t.id, hasModule(mode)));
    return (fs.find((f) => effectiveSlot(f.slot) === slot) ?? fs[0])?.label ?? '';
  };
  /** How a timed-out tune is named: "TG 91". */
  const downName = (t: Target): string => (/^\d+$/.test(t.id.trim()) ? `TG ${t.id.trim()}` : targetText(t));
  /** Its name on the tile's line: the favorite's label or the network's name ("WorldWide"), else "TG 91". */
  const downLine = (mode: string, t: Target, slot: number): string => {
    const name = favLabel(mode, t, slot) || (t.name && t.name !== t.id ? t.name : '');
    return /^\d+$/.test(t.id.trim()) && name ? `${downName(t)} ${name}` : downName(t);
  };
  /** The link-down fields of a tile whose tune `t` (on `slot`, 0: the mode's own) has lost its IPSC3 link: Relink tunes it again, which links it. */
  const down = (st: Pick<ModeStatus, 'linkDown' | 'linkUp'> | undefined, mode: string, t: Target | undefined, slot: number): Pick<Model, 'linkDown' | 'downLabel' | 'relink' | 'drops'> => {
    if (!t) return {};
    if (linkIsDown(st, t.id, slot)) return { linkDown: true, downLabel: downLine(mode, t, slot), relink: () => reconnectSlot(mode, t, slot || (t.slot ?? 0)) };
    const d = linkDrops(st, t.id, slot);
    return d ? { drops: d } : {};
  };
  /** The listen-only field of a tile whose mode is linked (`linked`): set while the reflector lets the node listen only. */
  const ro = (st: Pick<ModeStatus, 'state' | 'receiveOnly'> | undefined, linked: boolean): Pick<Model, 'listenOnly'> => (linked && st?.state === 'connected' && st.receiveOnly ? { listenOnly: true } : {});
  /** The HD field of a tile: AllStar's status names the codec of a linked mode (`linked`). The link wins over the setting (an incoming link keeps its codec). */
  const hdOf = (st: Pick<ModeStatus, 'state' | 'link'> | undefined, linked: boolean, info: ModeInfo | undefined): Pick<Model, 'hd'> =>
    (linked && st?.state === 'connected' && st.link?.codec === 'opus' ? { hd: 'on' } : info?.name === 'allstar' && !hdLinks(info) ? { hd: 'off' } : {});
  /** IPSC3: the tune `t` has lost its link and the slot has statics `tgs` (the server's call channel, which the server sends again): the line reads the statics. */
  const lapsed = (st: Pick<ModeStatus, 'linkDown'> | undefined, t: Target | undefined, slot: number, tgs: number[]): boolean => !!t && tgs.length > 0 && linkIsDown(st, t.id, slot);
  /** The X of a lapsed tune: it ends the tune, so the slot stays on its statics. */
  const unlinkLapsed = (t: Target, fn: () => void): Pick<Model, 'unlink'> => ({ unlink: { label: `Disconnect ${downName(t)}`, fn } });
  const parts = (mode: string, slot: number, t: Target | undefined, line: SlotLine | undefined, detail: string | undefined) => ({ ...targetParts(t, { line, detail, bm: mode === 'bm', label: favLabel(mode, t, slot) }), fit: undefined as StaticsFit | undefined });
    if (split) {
      return slotCards(node, modes).map((c) => {
        const st = c.status;
        const linked = !!st?.target && (st.state === 'connected' || st.state === 'connecting');
        const bmCard = c.mode === 'bm' && c.info?.connection === 'homebrew';
        const bmStatics = bmCard ? orderTgs(modeStatics(c.info, inp.bm).map((x) => x.tg), inp.staticOrder?.[c.mode]) : [];
        const bmLine = bmCard && staticsKnown(c.info, inp.bm) ? slotLine({ slot: 0, statics: bmStatics, tuned: linked ? st?.target : undefined, last: c.info?.last, state: st?.state }) : undefined;
        const ours = [st?.talker, ...(st?.talkers ?? [])];
        const showLine = bmLine && bmLine.kind !== 'idle';
        const p = showLine && bmLine.kind === 'statics' ? { head: bmLine.text, fit: staticsFit(bmLine), name: '', badge: '', others: '' } : parts(c.mode, c.slot, st?.target, bmLine, st?.detail);
        return {
          slot: c.slot, mode: c.mode, state: st?.state, info: c.info,
          head: p.head || 'No target', name: p.name, badge: p.badge, others: p.others, fit: p.fit, mono: !!p.head, listening: !!showLine && bmLine.listening, ...(showLine && bmLine.listening && st?.hang ? { hang: st.hang } : {}), ...rxOf(!!showLine, st?.talker), tuned: bmLine?.kind === 'tuned', cur: linked ? st?.target?.id : undefined,
          ...down(st, c.mode, linked ? st?.target : undefined, 0),
          ...ro(st, linked), ...hdOf(st, linked, c.info),
          ...(linked && (!bmLine || bmLine.disconnect) ? { unlink: { label: bmLine?.disconnect ?? 'Disconnect', fn: () => unlinkSlot(c.slot) } } : {}),
          talker: st?.talker, local: st?.talker?.via === 'rf', get: st?.talker ? followTalker(st.talker, c.mode, false, () => ours) : undefined, localTx: false,
          live: st?.talker ? (st.talker.via === 'rf' ? 'local' : 'remote') : undefined,
          statics: bmStatics, liveTg: st?.talker?.target,
          favs: c.mode ? splitFavorites(favorites, c.mode) : [],
        } satisfies Model;
      });
    }
    const st = node?.mode;
    if (!duplex) {
      // Every other radio: one card for the active mode, the same layout as a slot card.
      const base = { slot: 0, mode: active, state: active ? st?.state : undefined, info: modeInfo, mono: false, listening: false, local: false, localTx: false, favs: [] } satisfies Model;
      if (!active) return [base];
      const linked = !!st?.target && (st.state === 'connected' || st.state === 'connecting');
      const gone = linked && lapsed(st, st?.target, 0, staticTgs(0));
      const single = known ? slotLine({ slot: 0, statics: staticTgs(0), tuned: linked && !gone ? st?.target : undefined, last: modeInfo?.last, state: st?.state }) : undefined;
      const showSingle = !!single && single.kind !== 'idle';
      const t = st?.talker;
      const localTx = !!node?.radio.rxActive;
      const notLinked = localTx && !!node?.radio.rxNotLinked;
      // On a hat the radio chooses the talkgroup, so the tuned one need not be where the call goes.
      const txTo = localTx && !notLinked && linked && st?.target && !node?.radio.kind ? `${targetTag(modeInfo) === 'TG' ? 'TG ' : ''}${targetText({ ...st.target, incoming: undefined })}` : undefined;
      const p = showSingle && single.kind === 'statics' ? { head: single.text, fit: staticsFit(single), name: '', badge: '', others: '' } : parts(active, 0, st?.target, single, st?.detail);
      const reTarget = !linked && !showSingle && modeInfo?.last && active !== 'echotest' && canReconnect(modeInfo.last, statics, 0) ? modeInfo.last : undefined;
      return [{
        ...base, favs: favoritesInOrder(favorites, active), head: p.head || (active === 'echotest' ? (st?.state === 'connected' ? 'Ready to record' : 'Not running') : 'Not connected'), idle: !p.head && active !== 'echotest', name: active === 'echotest' && !p.head ? 'Key up, talk, unkey: it plays you back' : p.name, badge: p.badge, others: p.others, fit: p.fit,
        cur: linked ? st?.target?.id : undefined, mono: !!p.head, listening: !!single?.listening, ...(single?.listening && st?.hang ? { hang: st.hang } : {}), ...rxOf(showSingle, st?.talker), tuned: single?.kind === 'tuned',
        ...down(st, active, linked ? st?.target : undefined, 0),
        ...ro(st, linked), ...hdOf(st, linked, modeInfo),
        ...(gone && st?.target ? unlinkLapsed(st.target, unlinkMode) : showSingle ? (single.disconnect ? { unlink: { label: single.disconnect, fn: unlinkMode } } : {}) : linked ? { unlink: { label: 'Disconnect', fn: unlinkMode } } : {}),
        ...(reTarget ? { reconnect: { t: reTarget, fn: () => reconnectSlot(active, reTarget, reTarget.slot ?? 0) } } : {}),
        talker: t, local: t?.via === 'rf', get: t ? followTalker(t, active, false, talkersNow) : undefined, localTx, notLinked, txTo, now: t ? undefined : nowcalling?.current,
        live: localTx ? 'local' : t || nowcalling?.current ? 'remote' : undefined,
        statics: staticTgs(0), liveTg: t ? t.target : nowcalling?.current?.target,
      }];
    }
    const info = modeInfo;
    const perSlot = !!active && perSlotActive(info, st);
    const only = singleModeSlot(info);
    const views = perSlot ? slotViews(info, st) : [];
    const localTx = !!node?.radio.rxActive && !!active;
    return ([1, 2] as const).map((slot): Model => {
      const base = { slot, mode: active, state: active ? st?.state : undefined, info, mono: false, listening: false, local: false, localTx: false, favs: [] } satisfies Model;
      if (!active) return base;
      const favs = duplexFavorites(favorites, active, info, slot);
      if (perSlot) {
        const v = views[slot - 1];
        const r = v.linked;
        const gone = lapsed(st, r?.target, slot, staticTgs(slot));
        const ln = known ? slotLine({ slot: 0, statics: staticTgs(slot), tuned: gone ? undefined : r?.target, last: v.last, state: st?.state }) : undefined;
        const sr = r ?? st?.slots?.find((x) => x.slot === slot);
        const shown = !!r || ln?.kind === 'statics';
        const reTarget = gone ? undefined : ln ? ln.reconnect : v.last && canReconnect(v.last, statics, slot) ? v.last : undefined;
        const p = shown ? (ln?.kind === 'statics' ? { head: ln.text, fit: staticsFit(ln), name: '', badge: '', others: '' } : parts(active, slot, r?.target, ln, r?.detail)) : { head: 'Not connected', name: v.last ? `Last: ${targetTag(info) === 'TG' ? 'TG ' : ''}${targetText(v.last)}` : '', badge: '', others: '', fit: undefined as StaticsFit | undefined };
        return {
          ...base, favs, idle: !shown, head: p.head, name: p.name, badge: p.badge, others: p.others, fit: p.fit, cur: r?.target?.id,
          mono: shown, listening: !!ln?.listening, ...(ln?.listening && sr?.hang ? { hang: sr.hang } : {}), ...rxOf(!!ln && ln.kind !== 'idle', sr?.talker), tuned: ln?.kind === 'tuned',
          ...down(st, active, r?.target, slot),
          ...(gone && r?.target ? unlinkLapsed(r.target, () => unlinkSlot(slot)) : r && (!ln || ln.disconnect) ? { unlink: { label: ln?.disconnect ?? 'Disconnect', fn: () => unlinkSlot(slot) } } : {}),
          ...(reTarget ? { reconnect: { t: reTarget, fn: () => reconnectSlot(active, reTarget, slot) } } : {}),
          talker: sr?.talker, local: !!sr && slotLocal(sr), get: sr?.talker ? followTalker(sr.talker, active, true, talkersNow) : undefined,
          live: sr?.talker ? (slotLocal(sr) ? 'local' : 'remote') : undefined,
          statics: staticTgs(slot), liveTg: sr?.talker?.target,
        };
      }
      if (slot !== only) return { ...base, uses: usesSlotText(modeTitle(active, modes), only) };
      const linked = !!st?.target && (st.state === 'connected' || st.state === 'connecting');
      const gone = linked && lapsed(st, st?.target, 0, staticTgs(0));
      const single = known ? slotLine({ slot: 0, statics: staticTgs(0), tuned: linked && !gone ? st?.target : undefined, last: info?.last, state: st?.state }) : undefined;
      const showSingle = !!single && single.kind !== 'idle';
      const t = st?.talker;
      const p = showSingle && single.kind === 'statics' ? { head: single.text, fit: staticsFit(single), name: '', badge: '', others: '' } : parts(active, slot, st?.target, single, st?.detail);
      return {
        ...base, favs, head: p.head || 'No target', name: p.name, badge: p.badge, others: p.others, fit: p.fit, cur: linked ? st?.target?.id : undefined,
        ...down(st, active, linked ? st?.target : undefined, 0),
        ...ro(st, linked), ...hdOf(st, linked, modeInfo),
        mono: !!p.head, listening: !!single?.listening, ...(single?.listening && st?.hang ? { hang: st.hang } : {}), ...rxOf(showSingle, st?.talker), tuned: single?.kind === 'tuned',
        ...(gone && st?.target ? unlinkLapsed(st.target, unlinkMode) : showSingle ? (single.disconnect ? { unlink: { label: single.disconnect, fn: unlinkMode } } : {}) : linked ? { unlink: { label: 'Disconnect', fn: unlinkMode } } : {}),
        talker: t, local: t?.via === 'rf', get: t ? followTalker(t, active, false, talkersNow) : undefined, localTx, now: t ? undefined : nowcalling?.current,
        live: localTx ? 'local' : t || nowcalling?.current ? 'remote' : undefined,
        statics: staticTgs(0), liveTg: t ? t.target : nowcalling?.current?.target,
      };
    });
}

/** A tile that can be listened to: it runs a mode on its own timeslot (or the one tile) and is connected ("Not connected" tiles are not). */
export const listenable = (m: Pick<Model, 'mode' | 'idle' | 'uses'>): boolean => !!m.mode && !m.idle && !m.uses;

/** What changes under Listen on the heard tile (mode or target), so the old audio still buffered is dropped; null when that tile is gone. */
export function heardKey(models: Pick<Model, 'slot' | 'mode' | 'cur' | 'head'>[], slot: number): string | null {
  const m = models.find((x) => x.slot === slot);
  // With a target the head is not part of it: a tune whose IPSC3 link times out keeps its target while the head reads the call channel ("Static 3100").
  return m ? `${m.mode}|${m.cur ?? ''}|${m.cur ? '' : m.head ?? ''}` : null;
}

type Run = Pick<Model, 'slot' | 'mode' | 'idle' | 'uses' | 'live'>;
/** The tiles Listen can choose from: with two of them the Listen bar has a TS1 | TS2 switch. */
export const listenTiles = <T extends Pick<Model, 'mode' | 'uses'>>(models: T[]): T[] => models.filter((m) => m.mode && !m.uses);

/** The timeslot Listen starts on: the one picked last in this browser (`saved`) if it is connected, else the one with a call, else the first connected one. */
export function startSlot(models: Run[], saved: number): number {
  const run = listenTiles(models), ok = run.filter(listenable), at = (l: Run[]) => l.find((m) => m.slot === saved);
  return (at(ok) ?? ok.find((m) => m.live) ?? ok[0] ?? at(run) ?? run[0])?.slot ?? 0;
}

/** What Listen plays now (`slot`, -1: nothing is connected there, it waits) and the timeslot it is on (`only`). It never goes to the other timeslot by itself while both
 *  run a mode, since that would also move where you talk. `bound` is the slot it played until now. */
export function followSlot(models: Run[], only: number, bound: number): { only: number; slot: number } {
  const run = listenTiles(models), has = (s: number) => run.some((m) => m.slot === s);
  const keep = run.length === 1 ? run[0].slot : has(only) ? only : has(bound) ? bound : startSlot(run, 0);
  const m = run.find((x) => x.slot === keep);
  return { only: keep || only, slot: m && listenable(m) ? keep : -1 };
}

/** Where a transmission from the browser goes on the heard tile: the connected target, or with none the talkgroup of the call hang (the node tunes that one). */
export interface Dest { slot: number; mode: string; to: string; /** `to` is connected (not a call hang, nor a target that has gone). */ on: boolean }
/** Follows the destination: `moved` when it is another one than before, so that talking waits a moment (settleTalk). A target that goes away and comes back has not moved, and
 *  neither has a call hang: it is the call just heard, and answering it is what the hang is for. `lost`: the target has just been disconnected, so a transmission to it ends. */
export function destStep(last: Dest | null, m: Pick<Model, 'slot' | 'mode' | 'cur' | 'hang'> | undefined): { last: Dest | null; moved: boolean; lost: boolean } {
  if (!m) return { last, moved: false, lost: false };
  const cur = m.cur ?? '', to = cur || (m.hang ? String(m.hang.tg) : '');
  if (!last || last.slot !== m.slot || last.mode !== m.mode) return { last: { slot: m.slot, mode: m.mode, to, on: !!cur }, moved: true, lost: false };
  return { last: { ...last, to: to || last.to, on: !!cur }, moved: !!cur && cur !== last.to, lost: last.on && !cur };
}

/** The destination in words for the talk button, after the mode's name: "93", "US-WolfDen"; '' when nothing is connected. */
export function destText(m: Pick<Model, 'cur' | 'head' | 'fit' | 'linkDown' | 'hang'>, nowMs: number): string {
  if (m.cur) return m.linkDown || m.fit || !m.head ? m.cur : m.head.replace(/^TG /, '');
  return m.hang && Date.parse(m.hang.until) > nowMs ? String(m.hang.tg) : '';
}
