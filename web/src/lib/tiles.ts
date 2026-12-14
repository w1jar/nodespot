// The Dashboard's radio tiles as plain data, shared by the tiles (SlotCards), the Now Calling bar's Listen buttons and the keeper that stops Listen
// when its tile goes away (ListenKeeper): one computation, so they always agree. Actions (disconnect, reconnect, follow a caller) are passed in.
import { effectiveSlot, favoritesInOrder, modeTitle, perSlotActive, slotLocal, slotViews, targetTag, targetText } from './modes.ts';
import { canReconnect, modeStatics, orderFavorites, orderTgs, rowIsTarget, slotLine, staticsFit, staticsKnown, targetParts, type SlotLine, type StaticsFit } from './tglist.ts';
import { duplexFavorites, duplexSlotTiles, isSplit, singleModeSlot, slotCards, splitFavorites, usesSlotText } from './hatsplit.ts';
import type { BMState, Hang, Favorite, ModeInfo, ModeState, NodeJSON, NowCall, NowCalling, Talker, Target } from './types';
import type { followTalker } from './callsheet.svelte';

/** The `rx` field of a Listening tile: the talkgroup of the network call playing now (a talker from the network whose target is all digits; not our own radio's call). */
function rxOf(listening: boolean | undefined, t: { target?: string; via?: string } | undefined): { rx?: number } {
  return listening && t?.target && !t.via && /^\d+$/.test(t.target) ? { rx: Number(t.target) } : {};
}

/** What one card shows. */
export interface Model {
  /** 1 or 2: a slot card of a duplex hat; 0: the one card of every other radio. */
  slot: 0 | 1 | 2; mode: string; state?: ModeState; info?: ModeInfo;
  /** The target line: "TG 91" (mono), its name, the state badge and the other statics; muted when it is no target ("Not connected", "No target"). */
  head?: string; /** Set when the head is a statics list: the component fits it to the width. */ fit?: StaticsFit; name?: string; badge?: string; others?: string; mono: boolean; listening: boolean;
  /** The call hang while the tile is Listening: its talkgroup and end. */
  hang?: Hang;
  /** The talkgroup a call is playing on while the tile is Listening. */
  rx?: number;
  /** The id of the target linked on this slot, for the highlighted favorite. */
  cur?: string;
  /** The tile reads "Not connected": its talker row is hidden (its space is kept) and Listen stops. */
  idle?: boolean;
  /** Duplex: the mode uses the other slot only. */
  uses?: string;
  unlink?: { label: string; fn: () => void }; reconnect?: { t: Target; fn: () => void };
  talker?: Talker; local: boolean; get?: ReturnType<typeof followTalker>;
  localTx: boolean; now?: NowCalling['current'];
  live?: 'local' | 'remote'; favs: Favorite[];
  /** The talkgroups that are statics of this tile's slot, and the talkgroup of the call it plays now (when known): for the favorites' status dots. */
  statics?: number[]; liveTg?: string;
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
    const fs = favorites.filter((f) => f.mode === mode && rowIsTarget(f.target, t.id, mode === 'm17'));
    return (fs.find((f) => effectiveSlot(f.slot) === slot) ?? fs[0])?.label ?? '';
  };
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
          head: p.head || 'No target', name: p.name, badge: p.badge, others: p.others, fit: p.fit, mono: !!p.head, listening: !!showLine && bmLine.listening, ...(showLine && bmLine.listening && st?.hang ? { hang: st.hang } : {}), ...rxOf(showLine && bmLine.listening, st?.talker), cur: linked ? st?.target?.id : undefined,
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
      const single = known ? slotLine({ slot: 0, statics: staticTgs(0), tuned: linked ? st?.target : undefined, last: modeInfo?.last, state: st?.state }) : undefined;
      const showSingle = !!single && single.kind !== 'idle';
      const t = st?.talker;
      const localTx = !!node?.radio.rxActive;
      const p = showSingle && single.kind === 'statics' ? { head: single.text, fit: staticsFit(single), name: '', badge: '', others: '' } : parts(active, 0, st?.target, single, st?.detail);
      const reTarget = !linked && !showSingle && modeInfo?.last && active !== 'echotest' && canReconnect(modeInfo.last, statics, 0) ? modeInfo.last : undefined;
      return [{
        ...base, favs: favoritesInOrder(favorites, active), head: p.head || (active === 'echotest' ? (st?.state === 'connected' ? 'Ready to record' : 'Not running') : 'Not connected'), idle: !p.head && active !== 'echotest', name: active === 'echotest' && !p.head ? 'Key up, talk, unkey: it plays you back' : p.name, badge: p.badge, others: p.others, fit: p.fit,
        cur: linked ? st?.target?.id : undefined, mono: !!p.head, listening: !!single?.listening, ...(single?.listening && st?.hang ? { hang: st.hang } : {}), ...rxOf(single?.listening, st?.talker),
        ...(showSingle ? (single.disconnect ? { unlink: { label: single.disconnect, fn: unlinkMode } } : {}) : linked ? { unlink: { label: 'Disconnect', fn: unlinkMode } } : {}),
        ...(reTarget ? { reconnect: { t: reTarget, fn: () => reconnectSlot(active, reTarget, reTarget.slot ?? 0) } } : {}),
        talker: t, local: t?.via === 'rf', get: t ? followTalker(t, active, false, talkersNow) : undefined, localTx, now: t ? undefined : nowcalling?.current,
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
        const ln = known ? slotLine({ slot: 0, statics: staticTgs(slot), tuned: r?.target, last: v.last, state: st?.state }) : undefined;
        const sr = r ?? st?.slots?.find((x) => x.slot === slot);
        const shown = !!r || ln?.kind === 'statics';
        const reTarget = ln ? ln.reconnect : v.last && canReconnect(v.last, statics, slot) ? v.last : undefined;
        const p = shown ? (ln?.kind === 'statics' ? { head: ln.text, fit: staticsFit(ln), name: '', badge: '', others: '' } : parts(active, slot, r?.target, ln, r?.detail)) : { head: 'Not connected', name: v.last ? `Last: ${targetTag(info) === 'TG' ? 'TG ' : ''}${targetText(v.last)}` : '', badge: '', others: '', fit: undefined as StaticsFit | undefined };
        return {
          ...base, favs, idle: !shown, head: p.head, name: p.name, badge: p.badge, others: p.others, fit: p.fit, cur: r?.target?.id,
          mono: shown, listening: !!ln?.listening, ...(ln?.listening && sr?.hang ? { hang: sr.hang } : {}), ...rxOf(ln?.listening, sr?.talker),
          ...(r && (!ln || ln.disconnect) ? { unlink: { label: ln?.disconnect ?? 'Disconnect', fn: () => unlinkSlot(slot) } } : {}),
          ...(reTarget ? { reconnect: { t: reTarget, fn: () => reconnectSlot(active, reTarget, slot) } } : {}),
          talker: sr?.talker, local: !!sr && slotLocal(sr), get: sr?.talker ? followTalker(sr.talker, active, true, talkersNow) : undefined,
          live: sr?.talker ? (slotLocal(sr) ? 'local' : 'remote') : undefined,
          statics: staticTgs(slot), liveTg: sr?.talker?.target,
        };
      }
      if (slot !== only) return { ...base, uses: usesSlotText(modeTitle(active, modes), only) };
      const linked = !!st?.target && (st.state === 'connected' || st.state === 'connecting');
      const single = known ? slotLine({ slot: 0, statics: staticTgs(0), tuned: linked ? st?.target : undefined, last: info?.last, state: st?.state }) : undefined;
      const showSingle = !!single && single.kind !== 'idle';
      const t = st?.talker;
      const p = showSingle && single.kind === 'statics' ? { head: single.text, fit: staticsFit(single), name: '', badge: '', others: '' } : parts(active, slot, st?.target, single, st?.detail);
      return {
        ...base, favs, head: p.head || 'No target', name: p.name, badge: p.badge, others: p.others, fit: p.fit, cur: linked ? st?.target?.id : undefined,
        mono: !!p.head, listening: !!single?.listening, ...(single?.listening && st?.hang ? { hang: st.hang } : {}), ...rxOf(single?.listening, st?.talker),
        ...(showSingle ? (single.disconnect ? { unlink: { label: single.disconnect, fn: unlinkMode } } : {}) : linked ? { unlink: { label: 'Disconnect', fn: unlinkMode } } : {}),
        talker: t, local: t?.via === 'rf', get: t ? followTalker(t, active, false, talkersNow) : undefined, localTx, now: t ? undefined : nowcalling?.current,
        live: localTx ? 'local' : t || nowcalling?.current ? 'remote' : undefined,
        statics: staticTgs(0), liveTg: t ? t.target : nowcalling?.current?.target,
      };
    });
}

/** A tile that can be listened to: it runs a mode on its own timeslot (or the one tile) and is connected ("Not connected" tiles are not). */
export const listenable = (m: Pick<Model, 'mode' | 'idle' | 'uses'>): boolean => !!m.mode && !m.idle && !m.uses;

/** The slots of the tiles that can be listened to, in tile order. */
export const listenSlots = (models: Pick<Model, 'slot' | 'mode' | 'idle' | 'uses'>[]): number[] => models.filter(listenable).map((m) => m.slot);

/** What changes under Listen on the heard tile (mode or target) and ends it; null when that tile is gone. */
export function heardKey(models: Pick<Model, 'slot' | 'mode' | 'cur' | 'head'>[], slot: number): string | null {
  const m = models.find((x) => x.slot === slot);
  return m ? `${m.mode}|${m.cur ?? ''}|${m.head ?? ''}` : null;
}

/** The tile Auto Listen binds: the `bound` slot while that tile is still listenable (it stays, whatever else is live); else the only listenable tile, else the first listenable tile with a call in progress; -1 when none. */
export function autoPick(models: Pick<Model, 'slot' | 'mode' | 'idle' | 'uses' | 'live'>[], bound: number): number {
  const ok = models.filter(listenable);
  if (bound >= 0 && ok.some((m) => m.slot === bound)) return bound;
  if (ok.length === 1) return ok[0].slot;
  return ok.find((m) => m.live)?.slot ?? -1;
}

/**
 * The target shown after a caller's callsign in the tile ("N0CALL · TG 91"), or '' when it says nothing new:
 * the slot can carry only one target (the linked one, or its single static) and the call is on it. It shows when
 * the call could have come from more than one place (a tuned talkgroup plus statics, several statics), or from
 * somewhere the tile does not know. "TG" goes in front only on a talkgroup mode (`tag` is targetTag of the mode).
 */
export function callTarget(target: string | undefined, cur: string | undefined, statics: number[] | undefined, tag: string): string {
  const t = (target ?? '').trim();
  if (!t) return '';
  const known = new Set((statics ?? []).map(String));
  if (cur) known.add(cur.trim());
  if (known.size === 1 && known.has(t)) return '';
  return tag === 'TG' ? `TG ${t}` : t;
}
