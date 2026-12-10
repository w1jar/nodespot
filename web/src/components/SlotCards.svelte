<script lang="ts">
  // The Dashboard's radio tiles, the front panel of the radio. A Split or Duplex hat has one tile per timeslot; every other radio one tile for the
  // active mode. A tile: the small "TS2 · BRANDMEISTER ▾" label (opens the tuner), the state chip or call timer, the target (TG number and
  // name) in a medium size with a quiet × to disconnect or Reconnect, the live talker as the largest line with activity bars and TX/RX (or "Last heard …" when idle), and the
  // channel strip: on a computer the mode's favorites as wrapping pills (hidden on a phone), one tap connects, then "Tune" (the tuner; full width on a phone). Every pinned favorite, the
  // running mode's too, sits in one PINNED row under the tiles; a tap connects it (or switches the mode first; Split asks which timeslot unless the mode runs on one).
  // Split: each slot runs its own mode and its tuner changes that slot. Duplex: one mode on both slots, each tile its own talkgroup. Actions live in lib/slotactions.svelte.ts.
  import { app, clock, refreshFavorites } from '../lib/store.svelte';
  import { api } from '../lib/api';
  import { pastCount } from '../lib/pastqsos.svelte';
  import { pastAria, pastLabel } from '../lib/pastqsos';
  import { toastError } from '../lib/toast.svelte';
  import { sameOrder } from '../lib/reorder';
  import Reorder from './Reorder.svelte';
  import { effectiveSlot, favoritesInOrder, pinnedFavorites, isAnalogRadio, modeTitle, perSlotActive, slotLocal, slotViews, stateText, targetTag, targetText } from '../lib/modes';
  import { bmShared, trackBM } from '../lib/bmstate.svelte';
  import { canReconnect, modeStatics, rowIsTarget, slotLine, staticsKnown, targetParts, type SlotLine } from '../lib/tglist';
  import { duplexFavorites, duplexSlotTiles, hostSlot, isSplit, modeOnSlot, singleModeSlot, slotCards, splitFavorites, tsName, usesSlotText } from '../lib/hatsplit';
  import { router, navigate } from '../lib/router.svelte';
  import { cardTimer, pinLinked, tileTone, TONE_TEXT } from '../lib/dashboard';
  import { followNow, followTalker, openCaller } from '../lib/callsheet.svelte';
  import { startQso } from '../lib/qso.svelte';
  import NotebookPen from '@lucide/svelte/icons/notebook-pen';
  import History from '@lucide/svelte/icons/history';
  import PastQsos from './PastQsos.svelte';
  import type { Caller } from '../lib/nowcalling';
  import { agoText, callerFromNow, hasCaller, who, noModeNote, sinceSec, slotHalves, stripState } from '../lib/nowcalling';
  import { chipOnSlot, reconnectSlot, slotUi, switchMode, tap, unlinkMode, unlinkSlot, doTap } from '../lib/slotactions.svelte';
  import { hideHeard, noteTarget, tileKey, type TileMemory } from '../lib/tilelast';
  import CallerButton from './CallerButton.svelte';
  import SlotPickDialog from './SlotPickDialog.svelte';
  import Tuner from './Tuner.svelte';
  import SlidersHorizontal from '@lucide/svelte/icons/sliders-horizontal';
  import { onDestroy, untrack } from 'svelte';
  import { listen, stopListen, toggleListen } from '../lib/listen.svelte';
  import { installVocoder, vocoder } from '../lib/vocoder.svelte';
  import { loadHttps, mic, ptt, pttDown, pttToggle, pttUp, secureNow, stateFor } from '../lib/ptt.svelte';
  import { countdown, keyIgnored, listenKeyTarget, spaceTarget } from '../lib/ptt';
  import Mic from '@lucide/svelte/icons/mic';
  import MicOff from '@lucide/svelte/icons/mic-off';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import VolumeX from '@lucide/svelte/icons/volume-x';
  import X from '@lucide/svelte/icons/x';
  import Power from '@lucide/svelte/icons/power';
  import RotateCw from '@lucide/svelte/icons/rotate-cw';
  import ChevronDown from '@lucide/svelte/icons/chevron-down';
  import type { Favorite, ModeInfo, ModeState, NowCall, Talker, Target } from '../lib/types';

  const node = $derived(app.node);
  const split = $derived(isSplit(node));
  const duplex = $derived(duplexSlotTiles(node, app.modes, node?.active));
  const FAV_CAP = 8;
  // Hear in browser: the control in the talker row. One tile at a time.
  // On a DMR, YSF or NXDN hat without the software vocoder digital voice cannot be played; the control stays and explains it (same install action as the vocoder banner).
  const NOVOC_TEXT = "Digital voice can't be played without the vocoder";
  const noVoc = $derived(!!node?.radio.vocoderMissing);
  let warnOpen = $state(false);
  let pastCall = $state(''), pastOpen = $state(false); // the call whose past QSOs the dialog lists
  async function installVoc() { try { await installVocoder(); } catch (e) { toastError(e); } }
  onDestroy(() => { pttUp(); stopListen(); });
  // Push-to-talk (docs/MANUAL.md): hold the button or Space; on a touch screen tap to start and tap to stop. The node decides; this only keeps the page honest.
  const secure = secureNow();
  if (!secure) void loadHttps();
  const httpsHref = $derived(ptt.https?.enabled && ptt.https.running && ptt.https.url ? ptt.https.url : '#/settings/system/https');
  let pttNote = $state(-1); // the tile whose "why not" popover is open
  /** Who talks on the tile now, as PTT sees it: null when nobody (the key is free). */
  function busyOf(c: Model): string | null {
    if (c.localTx) return 'Local station';
    const t = c.talker;
    if (t) return t.callsign || (t.id ? `ID ${t.id}` : t.via === 'web' ? 'Web' : '');
    if (c.now) return who(c.now);
    return null;
  }
  const slotsOf = (): number[] => models.filter((m) => m.mode && !m.idle && !m.uses).map((m) => m.slot);
  const pttSlots = $derived.by(() => (app.pttOn ? slotsOf() : [])); // Space does nothing while the setting is off
  const pttOf = (c: Model) => stateFor(c.slot, busyOf(c), app.pttOn);
  let spaceDown = false;
  /** 1 / 2 toggle Listen on the TS1 / TS2 tile (either key on a single tile), the same as the speaker button. */
  function onListenKey(e: KeyboardEvent) {
    if (e.type !== 'keydown' || e.repeat || keyIgnored(e.target as HTMLElement | null, !!document.querySelector('dialog[open]'), e)) return;
    const slot = listenKeyTarget(e, models.map((m) => m.slot));
    const m = models.find((x) => x.slot === slot);
    if (!m || m.idle || noVoc) return;
    e.preventDefault();
    toggleListen(slot);
  }
  function onKey(e: KeyboardEvent) {
    if (e.key !== ' ' && e.code !== 'Space') { onListenKey(e); return; }
    const up = e.type === 'keyup';
    if (up && spaceDown) { e.preventDefault(); spaceDown = false; pttUp(); return; } // always unkey, whatever has focus now
    if (keyIgnored(e.target as HTMLElement | null, !!document.querySelector('dialog[open]'), e)) return;
    const slot = spaceTarget(pttSlots, listen.slot);
    if (slot < 0) return;
    e.preventDefault(); // no page scroll, no click on a focused button
    if (up || e.repeat || spaceDown) return;
    const m = models.find((x) => x.slot === slot);
    if (!m || pttOf(m).state !== 'idle') return;
    spaceDown = true;
    pttDown(slot);
  }
  $effect(() => { if (!ptt.keyed && ptt.slot < 0) spaceDown = false; });
  $effect(() => { if (ptt.slot >= 0 && (!app.pttOn || !pttSlots.includes(ptt.slot) || listen.slot !== ptt.slot)) pttUp(); }); // the tile is gone, or Listen left it
  const coarse = typeof matchMedia === 'function' && matchMedia('(pointer: coarse)').matches;
  // Touch is tap-to-start/tap-to-stop unless "Hold to talk on touch screens" is on (a per-browser pref); then it behaves like the mouse.
  const toggleTouch = $derived(coarse && !mic.touchHold);
  const isToggle = (e: PointerEvent): boolean => toggleTouch || (e.pointerType === 'touch' && !mic.touchHold);
  function pttPointerDown(e: PointerEvent, c: Model) {
    if (e.button !== 0 || pttOf(c).state === 'unavailable' && ptt.slot !== c.slot) return;
    e.preventDefault();
    if (isToggle(e)) { pttToggle(c.slot); return; } // tap to start, tap to stop
    (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
    if (pttOf(c).state === 'idle') pttDown(c.slot);
  }
  function pttPointerUp(e: PointerEvent) { if (!isToggle(e)) pttUp(); }
  // The small mic and the phone's big bar share these: a click on a button that cannot talk toggles its note (Listen off needs no note), Enter talks like a tap.
  type PttAvail = ReturnType<typeof pttOf>;
  const toggleNote = (c: Model, pa: PttAvail) => { if (pa.state === 'unavailable' && pa.why !== 'listen') pttNote = pttNote === c.slot ? -1 : c.slot; };
  function pttEnter(e: KeyboardEvent, c: Model, pa: PttAvail) {
    if (e.key !== 'Enter' || e.repeat) return;
    e.preventDefault();
    if (pa.state !== 'busy' && pa.state !== 'unavailable') pttToggle(c.slot); else toggleNote(c, pa);
  }
  /** On a phone a call of more than 10 characters is set one size smaller so it is not cut off. */
  const longCall = (s: string | undefined | null): string => ((s ?? '').length > 10 ? 'max-sm:text-2xl' : '');
  $effect(() => { if (listen.slot >= 0 && !models.some((m) => m.slot === listen.slot && !m.idle)) stopListen(); }); // the tile is gone or has disconnected
  // A change of mode or target on the heard tile (from here, another tab or a schedule) stops the audio; Listen is clicked again.
  const heardKey = $derived.by(() => { const m = models.find((x) => x.slot === listen.slot); return m ? `${m.mode}|${m.cur ?? ''}|${m.head ?? ''}` : null; });
  let heard: { slot: number; key: string | null } | null = null;
  $effect(() => {
    const key = heardKey, slot = listen.slot;
    untrack(() => {
      if (slot < 0) { heard = null; return; }
      if (!heard || heard.slot !== slot) heard = { slot, key };
      else if (heard.key !== key) { heard = null; stopListen(); }
    });
  });
  $effect(() => { if (!noVoc) warnOpen = false; });

  /** What one card shows. */
  interface Model {
    /** 1 or 2: a slot card of a duplex hat; 0: the one card of every other radio. */
    slot: 0 | 1 | 2; mode: string; state?: ModeState; info?: ModeInfo;
    /** The target line: "TG 91" (mono), its name, the state badge and the other statics; muted when it is no target ("Not connected", "No target"). */
    head?: string; name?: string; badge?: string; others?: string; mono: boolean; listening: boolean;
    /** The id of the target linked on this slot, for the highlighted favorite. */
    cur?: string;
    /** The tile reads "Not connected": its talker row is hidden (its space is kept) and Listen stops. */
    idle?: boolean;
    /** Duplex: the mode uses the other slot only. */
    uses?: string;
    unlink?: { label: string; fn: () => void }; reconnect?: { t: Target; fn: () => void };
    talker?: Talker; local: boolean; get?: ReturnType<typeof followTalker>;
    localTx: boolean; now?: NonNullable<typeof app.nowcalling>['current'];
    live?: 'local' | 'remote'; favs: Favorite[];
    /** The one card: where a key-up goes on a sound-chip radio. */
  }

  // BrandMeister's statics and DMR+'s (the mode list) make a slot's line read "TG 91 Static" instead of "Not connected".
  const active = $derived(node?.active ?? '');
  const modeInfo = $derived(app.modes.find((m) => m.name === active));
  const bmWatch = $derived(split ? (slotCards(node, app.modes).some((c) => c.mode === 'bm' && c.info?.connection === 'homebrew')) : active === 'bm' && modeInfo?.connection === 'homebrew');
  $effect(() => { if (bmWatch) return trackBM(); });
  const statics = $derived(modeStatics(modeInfo, bmWatch ? bmShared.st : null));
  const known = $derived(!!active && staticsKnown(modeInfo, bmWatch ? bmShared.st : null));
  const staticTgs = (slot: number): number[] => [...new Set(statics.filter((x) => !slot || x.slot === slot).map((x) => x.tg))].sort((a, b) => a - b);
  const talkersNow = () => [node?.mode?.talker, ...(node?.mode?.talkers ?? []), ...(node?.mode?.slots?.map((s) => s.talker) ?? [])];

  /** The label of the favorite that names this target on the mode (the one of this slot first). */
  const favLabel = (mode: string, t: Target | undefined, slot: number): string => {
    if (!t) return '';
    const fs = app.favorites.filter((f) => f.mode === mode && rowIsTarget(f.target, t.id, mode === 'm17'));
    return (fs.find((f) => effectiveSlot(f.slot) === slot) ?? fs[0])?.label ?? '';
  };
  const parts = (mode: string, slot: number, t: Target | undefined, line: SlotLine | undefined, detail: string | undefined) => targetParts(t, { line, detail, bm: mode === 'bm', label: favLabel(mode, t, slot) });
  const halves = $derived(slotHalves(app.nowcalling));

  const models = $derived.by((): Model[] => {
    if (split) {
      return slotCards(node, app.modes).map((c) => {
        const st = c.status;
        const linked = !!st?.target && (st.state === 'connected' || st.state === 'connecting');
        const bmCard = c.mode === 'bm' && c.info?.connection === 'homebrew';
        const bmStatics = bmCard ? [...new Set(modeStatics(c.info, bmShared.st).map((x) => x.tg))].sort((a, b) => a - b) : [];
        const bmLine = bmCard && staticsKnown(c.info, bmShared.st) ? slotLine({ slot: 0, statics: bmStatics, tuned: linked ? st?.target : undefined, last: c.info?.last, state: st?.state }) : undefined;
        const ours = [st?.talker, ...(st?.talkers ?? [])];
        const showLine = bmLine && bmLine.kind !== 'idle';
        const p = showLine && bmLine.kind === 'statics' ? { head: bmLine.text, name: '', badge: '', others: '' } : parts(c.mode, c.slot, st?.target, bmLine, st?.detail);
        return {
          slot: c.slot, mode: c.mode, state: st?.state, info: c.info,
          head: p.head || 'No target', name: p.name, badge: p.badge, others: p.others, mono: !!p.head, listening: !!showLine && bmLine.listening, cur: linked ? st?.target?.id : undefined,
          ...(linked && (!bmLine || bmLine.disconnect) ? { unlink: { label: bmLine?.disconnect ?? 'Disconnect', fn: () => unlinkSlot(c.slot) } } : {}),
          talker: st?.talker, local: st?.talker?.via === 'rf', get: st?.talker ? followTalker(st.talker, c.mode, false, () => ours) : undefined, localTx: false,
          live: st?.talker ? (st.talker.via === 'rf' ? 'local' : 'remote') : undefined,
          favs: c.mode ? splitFavorites(app.favorites, c.mode) : [],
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
      const p = showSingle && single.kind === 'statics' ? { head: single.text, name: '', badge: '', others: '' } : parts(active, 0, st?.target, single, st?.detail);
      const reTarget = !linked && !showSingle && modeInfo?.last && active !== 'echotest' && canReconnect(modeInfo.last, statics, 0) ? modeInfo.last : undefined;
      return [{
        ...base, favs: favoritesInOrder(app.favorites, active), head: p.head || (active === 'echotest' ? (st?.state === 'connected' ? 'Ready to record' : 'Not running') : 'Not connected'), idle: !p.head && active !== 'echotest', name: active === 'echotest' && !p.head ? 'Key up, talk, unkey: it plays you back' : p.name, badge: p.badge, others: p.others,
        cur: linked ? st?.target?.id : undefined, mono: !!p.head, listening: !!single?.listening,
        ...(showSingle ? (single.disconnect ? { unlink: { label: single.disconnect, fn: unlinkMode } } : {}) : linked ? { unlink: { label: 'Disconnect', fn: unlinkMode } } : {}),
        ...(reTarget ? { reconnect: { t: reTarget, fn: () => reconnectSlot(active, reTarget, reTarget.slot ?? 0) } } : {}),
        talker: t, local: t?.via === 'rf', get: t ? followTalker(t, active, false, talkersNow) : undefined, localTx, now: t ? undefined : app.nowcalling?.current,
        live: localTx ? 'local' : t || app.nowcalling?.current ? 'remote' : undefined,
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
      const favs = duplexFavorites(app.favorites, active, info, slot);
      if (perSlot) {
        const v = views[slot - 1];
        const r = v.linked;
        const ln = known ? slotLine({ slot: 0, statics: staticTgs(slot), tuned: r?.target, last: v.last, state: st?.state }) : undefined;
        const sr = r ?? st?.slots?.find((x) => x.slot === slot);
        const shown = !!r || ln?.kind === 'statics';
        const reTarget = ln ? ln.reconnect : v.last && canReconnect(v.last, statics, slot) ? v.last : undefined;
        const p = shown ? (ln?.kind === 'statics' ? { head: ln.text, name: '', badge: '', others: '' } : parts(active, slot, r?.target, ln, r?.detail)) : { head: 'Not connected', name: v.last ? `Last: ${targetTag(info) === 'TG' ? 'TG ' : ''}${targetText(v.last)}` : '', badge: '', others: '' };
        return {
          ...base, favs, idle: !shown, head: p.head, name: p.name, badge: p.badge, others: p.others, cur: r?.target?.id,
          mono: shown, listening: !!ln?.listening,
          ...(r && (!ln || ln.disconnect) ? { unlink: { label: ln?.disconnect ?? 'Disconnect', fn: () => unlinkSlot(slot) } } : {}),
          ...(reTarget ? { reconnect: { t: reTarget, fn: () => reconnectSlot(active, reTarget, slot) } } : {}),
          talker: sr?.talker, local: !!sr && slotLocal(sr), get: sr?.talker ? followTalker(sr.talker, active, true, talkersNow) : undefined,
          live: sr?.talker ? (slotLocal(sr) ? 'local' : 'remote') : undefined,
        };
      }
      if (slot !== only) return { ...base, uses: usesSlotText(modeTitle(active, app.modes), only) };
      const linked = !!st?.target && (st.state === 'connected' || st.state === 'connecting');
      const single = known ? slotLine({ slot: 0, statics: staticTgs(0), tuned: linked ? st?.target : undefined, last: info?.last, state: st?.state }) : undefined;
      const showSingle = !!single && single.kind !== 'idle';
      const t = st?.talker;
      const p = showSingle && single.kind === 'statics' ? { head: single.text, name: '', badge: '', others: '' } : parts(active, slot, st?.target, single, st?.detail);
      return {
        ...base, favs, head: p.head || 'No target', name: p.name, badge: p.badge, others: p.others, cur: linked ? st?.target?.id : undefined,
        mono: !!p.head, listening: !!single?.listening,
        ...(showSingle ? (single.disconnect ? { unlink: { label: single.disconnect, fn: unlinkMode } } : {}) : linked ? { unlink: { label: 'Disconnect', fn: unlinkMode } } : {}),
        talker: t, local: t?.via === 'rf', get: t ? followTalker(t, active, false, talkersNow) : undefined, localTx, now: t ? undefined : app.nowcalling?.current,
        live: localTx ? 'local' : t || app.nowcalling?.current ? 'remote' : undefined,
      };
    });
  });

  // The call on a tile (its timer) and the last one when idle: per slot from the Now Calling halves, the one tile from the strip state.
  const strip = $derived(stripState(app.nowcalling));
  const callOf = (c: Model): NowCall | null => (c.slot ? (halves[c.slot - 1]?.call ?? null) : strip.mode === 'talking' ? strip.call : null);
  // The last caller heard on a tile: calls heard before its target changed are hidden (lib/tilelast.ts).
  let mems = $state<Record<number, TileMemory>>({});
  $effect(() => {
    for (const c of models) {
      const prev = untrack(() => mems[c.slot]), next = noteTarget(prev, tileKey(c.mode, c.cur), untrack(() => app.nowcalling));
      if (next && next !== prev) mems[c.slot] = next;
    }
  });
  const lastOf = (c: Model): NowCall | null => {
    const n = hideHeard(app.nowcalling, mems[c.slot]);
    return c.slot ? (slotHalves(n)[c.slot - 1]?.last ?? null) : (n?.recent ?? []).find((x) => !x.kind || x.kind === c.mode) ?? null;
  };
  const pins = $derived(pinnedFavorites(app.favorites));
  // The PINNED row under the tiles: every pinned favorite, including those of the mode(s) a tile runs (doTap connects those, or picks the slot).
  const rowPins = $derived(pins);
  // Re-order: the pins in a draft list the Reorder component changes; Done saves the order of the whole row with one request, Cancel drops it.
  let reordering = $state(false);
  let draft = $state<Favorite[]>([]);
  let saving = $state(false);
  function startReorder() { draft = [...rowPins]; reordering = true; }
  async function doneReorder() {
    const ids = draft.map((f) => f.id);
    if (sameOrder(ids, rowPins.map((f) => f.id))) { reordering = false; return; }
    saving = true;
    try { await api.reorderPinned(ids); await refreshFavorites(); reordering = false; } catch (e) { toastError(e); } finally { saving = false; }
  }
  $effect(() => { if (rowPins.length < 2 && !saving) reordering = false; }); // nothing left to order
  /** Split: the tile's slot only; a duplex hat's tiles share one mode, so Stop ends it on both timeslots. */
  const stopText = (c: Model, title: string, where: string): string => (c.slot && !split ? `Stop ${title} (both timeslots)` : `Stop ${title}${where}`);
  const runs = (mode: string): boolean => (split ? [modeOnSlot(node, 1), modeOnSlot(node, 2)].includes(mode) : mode === active);

  // ---- The tuner: the tile label and "Tune" open it on the tile's mode and slot.
  let tunerOpen = $state(false), tunerMode = $state(''), tunerSlot = $state<0 | 1 | 2>(0);
  function openTuner(mode: string, slot: 0 | 1 | 2) { tunerMode = mode; tunerSlot = slot; tunerOpen = true; }
  // #/?panel=<mode>&slot=<n> (the Now Calling strip's links) opens the tuner on that mode; closing it drops the query again.
  $effect(() => {
    if (router.path !== '/') return;
    const q = new URLSearchParams(router.query), m = q.get('panel');
    if (!m) return;
    const n = Number(q.get('slot'));
    const sl = (n === 1 || n === 2 ? n : 0) as 0 | 1 | 2;
    untrack(() => openTuner(m, split ? (hostSlot(node, m) || sl) : sl));
  });
  $effect(() => { if (!tunerOpen && untrack(() => new URLSearchParams(router.query).has('panel'))) navigate('/'); });
  const CHIP = { off: 'text-muted', idle: 'text-muted', linked: 'text-ok', busy: 'text-warn', tx: 'text-danger', rx: 'text-accent', error: 'text-danger' } as const;
  const DOT = { off: 'bg-muted/50', idle: 'bg-muted/60', linked: 'bg-ok', busy: 'bg-warn animate-pulse', tx: 'bg-danger', rx: 'bg-accent', error: 'bg-danger' } as const;
</script>

<svelte:window onkeydown={onKey} onkeyup={onKey} />

{#snippet logQso(caller: Caller)}
  {#if app.user && caller.call?.trim() && (pastCount(caller.call) ?? 0) > 0}{@const n = pastCount(caller.call)!}<button type="button" class="btn btn-sm min-h-9 shrink-0 gap-1 px-2.5 max-sm:min-w-9" aria-label={pastAria(n, caller.call)} data-testid="slot-past-qsos" onclick={() => { pastCall = caller.call!.trim(); pastOpen = true; }}><History size={14} aria-hidden="true" /><span class="max-sm:hidden" aria-hidden="true">{pastLabel(n)}</span><span class="sm:hidden" aria-hidden="true">{n}</span></button>{/if}
  {#if app.user && hasCaller(caller)}<button type="button" class="btn btn-sm min-h-9 shrink-0 gap-1 px-2.5" aria-label="Log QSO with {caller.call || caller.node || caller.dmrId}" data-testid="slot-log-qso" onclick={() => startQso(caller)}><NotebookPen size={14} aria-hidden="true" />Log<span class="max-sm:hidden"> QSO</span></button>{/if}
{/snippet}
{#snippet pttNoteBox(c: Model, pa: PttAvail, pos: string)}
  {#if pttNote === c.slot && pa.state === 'unavailable'}
    <div class="{pos} rounded-md border border-line bg-surface p-3 text-sm shadow-lg" role="group" aria-label="Push to talk is not available" data-testid="slot-ptt-note">
      <p>{pa.reason}</p>
      {#if pa.why === 'https'}<p class="mt-1 text-xs text-muted">The microphone works only on the secure page.</p><a class="btn btn-primary mt-2 min-h-11" href={httpsHref} data-testid="slot-ptt-https">{ptt.https?.enabled && ptt.https.running && ptt.https.url ? 'Open the secure page' : 'Set up the secure page'}</a>{/if}
      {#if pa.why === 'mic' || pa.why === 'timeout' || pa.why === 'other'}<a class="mt-2 inline-block text-xs text-accent underline" href="#/settings/station/audio" data-testid="slot-ptt-tune">Tune your mic</a>{/if}
    </div>
  {/if}
{/snippet}
{#snippet pill(label: string, sub: string, on: boolean, title: string, onclick: () => void, testid: string, disabled = false)}
  <button type="button" class="flex min-h-12 max-w-[12rem] shrink-0 flex-col justify-center rounded border bg-surface-2 px-4 text-left leading-tight transition-colors disabled:opacity-45 {on ? 'border-accent' : 'border-transparent hover:bg-line/60'}" disabled={disabled || !!slotUi.busy} {title} aria-label={title} aria-pressed={on} aria-current={on ? 'true' : undefined} data-testid={testid} {onclick}>
    {#if sub}
      <span class="truncate text-[15px] font-semibold">{label}</span><span class="flex min-w-0 items-center gap-1 text-[11px] text-muted">{#if on}<span class="size-1.5 shrink-0 rounded-full bg-ok" aria-hidden="true"></span>{/if}<span class="truncate">{sub}</span></span>
    {:else}
      <span class="flex min-w-0 items-center gap-1">{#if on}<span class="size-1.5 shrink-0 rounded-full bg-ok" aria-hidden="true"></span>{/if}<span class="truncate text-[15px] font-semibold">{label}</span></span>
    {/if}
  </button>
{/snippet}

{#if models.length}
<div class="grid grid-cols-1 gap-2 {models.length > 1 ? 'md:grid-cols-2' : ''}" data-testid="slot-cards">
  {#each models as c (c.slot)}
  {@const title = c.mode ? modeTitle(c.mode, app.modes) : ''}
  {@const call = callOf(c)}
  {@const timer = cardTimer(call, clock.now)}
  {@const webTx = ptt.keyed && ptt.slot === c.slot}
  {@const tone = webTx ? 'tx' : tileTone({ mode: c.mode, state: c.state, live: c.live, linked: !!c.cur || (c.mode === 'echotest' && c.state === 'connected') })}
  {@const pa = pttOf(c)}
  {@const where = c.slot ? ` on ${tsName(c.slot)}` : ''}
  {@const last = lastOf(c)}
  {@const hear = listen.slot === c.slot}
  {@const own = c.favs.slice(0, FAV_CAP)}
  <article class="tile tile-{tone} rounded-md px-3 pb-3 pt-1.5" aria-label="{c.slot ? `${tsName(c.slot)}: ` : ''}{title || 'No mode'}" data-testid="slot-card" data-slot={c.slot || undefined} data-mode={c.mode || undefined} data-live={c.live} data-tone={tone}>
    <div class="flex min-h-11 items-center gap-2">
      <button type="button" class="-ml-2 inline-flex min-h-11 min-w-0 items-center gap-1.5 rounded px-2 text-xs font-semibold uppercase tracking-[0.14em] text-muted hover:bg-surface-2 hover:text-fg disabled:opacity-60"
        aria-haspopup="dialog" disabled={!!slotUi.busy} data-testid="slot-mode-pick" aria-label="{c.mode ? title : 'No mode'}{where}. Tune: change the mode or target" onclick={() => openTuner(c.mode, c.slot)}>
        {#if c.slot}<span class="text-fg/80">{tsName(c.slot)}</span><span aria-hidden="true">·</span>{/if}<span class="truncate">{c.mode ? title : split ? 'Nothing on' : 'No mode'}</span><ChevronDown size={14} class="shrink-0" aria-hidden="true" />
      </button>
      {#if c.mode}<button type="button" class="grid size-9 shrink-0 place-items-center rounded text-muted hover:bg-danger/10 hover:text-danger focus-visible:text-danger disabled:opacity-60" disabled={!!slotUi.busy} data-testid="slot-stop" title={stopText(c, title, where)} aria-label={stopText(c, title, where)} onclick={() => switchMode(split ? c.slot : 0, '')}><Power size={16} aria-hidden="true" /></button>{/if}
      <span class="ml-auto flex shrink-0 items-center gap-2">
        {#if timer}<span class="font-mono text-lg font-semibold tabular-nums {tone === 'rx' ? 'text-accent' : 'text-danger'}" data-testid="slot-timer" aria-label="Call time {timer}">{timer}</span>{/if}
        {#if c.mode && !c.uses}<span class="flex items-center gap-1.5 text-[11px] font-semibold uppercase tracking-wider {CHIP[tone]}" data-testid="slot-state" data-state={c.state} role="img" aria-label={stateText(c.state) || 'Idle'} title={stateText(c.state) || 'Idle'}><span class="size-2 rounded-full {DOT[tone]}" aria-hidden="true"></span>{timer ? '' : TONE_TEXT[tone === 'tx' || tone === 'rx' ? 'linked' : tone]}</span>{/if}
      </span>
    </div>
    {#if c.uses}
      <p class="pb-2 text-sm text-muted" data-testid="slot-uses">{c.uses}</p>
    {:else if c.mode}
      <div class="flex items-start gap-1" data-testid="slot-card-target" title={c.others ? `${c.head} ${c.name} · ${c.others}` : undefined}>
        <div class="min-h-[2.8125rem] min-w-0 flex-1">
          <p class="truncate {c.mono ? 'font-mono text-xl font-bold leading-tight tracking-tight' : c.mode === 'echotest' && c.state === 'connected' ? 'text-xl font-semibold leading-tight' : 'text-lg font-medium leading-[1.5625rem] text-muted'}">{c.head}</p>
          {#if c.name || c.badge || c.others || c.listening}
            <p class="truncate text-sm {c.mono ? 'text-fg/80' : 'text-muted'}">{c.name}{#if c.badge}<span class="{c.name ? 'ml-2 ' : ''}text-[11px] font-semibold uppercase tracking-wider text-accent" data-testid="slot-badge">{c.badge}</span>{/if}{#if c.others}<span class="{c.name || c.badge ? 'ml-2 ' : ''}text-xs text-muted">{c.others}</span>{/if}{#if c.listening}<span class="{c.name || c.badge || c.others ? 'ml-2 ' : ''}text-xs text-muted" data-testid="slot-listening">Listening</span>{/if}</p>
          {/if}
        </div>
        {#if c.unlink}<button type="button" class="-mr-2 grid size-11 shrink-0 place-items-center rounded text-danger hover:bg-danger/10 focus-visible:bg-danger/10" disabled={!!slotUi.busy} data-testid="slot-unlink" title={c.unlink.label} aria-label="{c.unlink.label}{where}" onclick={c.unlink.fn}><X size={20} aria-hidden="true" /></button>{/if}
        {#if c.reconnect}{@const rc = c.reconnect}<button type="button" class="btn -mr-2 h-11 min-h-11 shrink-0 rounded px-3 text-muted hover:text-fg" disabled={!!slotUi.busy} data-testid="slot-reconnect" title="Reconnect{where} to {rc.t.id}" aria-label="Reconnect{where} to {rc.t.id}" onclick={rc.fn}><RotateCw size={13} aria-hidden="true" />{rc.t.id.length <= 8 ? rc.t.id : 'Reconnect'}</button>{/if}
      </div>
      <div class="mt-2 flex min-h-[4.25rem] items-center gap-2 max-sm:flex-wrap max-sm:py-2 rounded-md {c.idle ? 'invisible' : ''} {c.live ? (tone === 'rx' ? 'bg-accent/10' : 'bg-danger/10') : 'bg-fg/5'} px-3" data-testid="slot-talker" data-live={c.live} aria-live="polite" aria-hidden={c.idle ? 'true' : undefined} inert={c.idle}>
        <span class="relative -ml-1 flex shrink-0 items-center" data-testid="slot-hear-wrap">
          <button type="button" class="relative grid size-11 shrink-0 place-items-center rounded transition-colors hover:bg-fg/10 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-accent {hear ? 'text-accent' : 'text-fg'}"
            aria-pressed={hear} aria-label={noVoc ? NOVOC_TEXT : hear ? 'Stop playing audio in this browser' : 'Play audio in this browser'} title={noVoc ? NOVOC_TEXT : hear ? 'Stop playing audio in this browser' : 'Play audio in this browser'} data-testid="slot-hear" data-status={noVoc ? 'novocoder' : hear ? listen.status : 'off'}
            onclick={() => { if (noVoc) warnOpen = !warnOpen; else toggleListen(c.slot); }}>
            {#if hear}
              <svg aria-hidden="true" class="listen-on" class:pulse={listen.status === 'connecting'} xmlns="http://www.w3.org/2000/svg" width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M11 4.702a.705.705 0 0 0-1.203-.498L6.413 7.587A1.4 1.4 0 0 1 5.416 8H3a1 1 0 0 0-1 1v6a1 1 0 0 0 1 1h2.416a1.4 1.4 0 0 1 .997.413l3.383 3.384A.705.705 0 0 0 11 19.298z" /><path class="arc1" d="M16 9a5 5 0 0 1 0 6" /><path class="arc2" d="M19.364 18.364a9 9 0 0 0 0-12.728" /></svg>
              <span class="absolute inset-x-[7px] bottom-0 flex h-[9px] items-center justify-center" aria-hidden="true"><span class="h-[3px] w-full overflow-hidden rounded-full bg-accent/25"><span class="block h-full rounded-full bg-accent" style="width: {Math.round(listen.level * 100)}%"></span></span></span>
            {:else if noVoc}
              <span class="relative" aria-hidden="true"><VolumeX size={22} /><TriangleAlert size={11} class="absolute -right-1.5 -top-1.5 text-warn" /></span>
            {:else}
              <VolumeX size={22} aria-hidden="true" /><span class="absolute inset-x-[7px] bottom-0 flex h-[9px] items-center justify-center text-[8px] font-semibold uppercase leading-none tracking-wider text-muted translate-x-[6px]" aria-hidden="true" data-testid="slot-hear-hint">{#if !coarse}{models.length > 1 ? c.slot : 1}{/if}</span>
            {/if}
          </button>
          {#if noVoc && warnOpen}
            <div class="absolute left-0 top-full z-20 mt-1 w-64 rounded-md border border-line bg-surface p-3 text-sm shadow-lg" role="group" aria-label="Digital voice needs the vocoder" data-testid="slot-hear-novoc">
              <p>{NOVOC_TEXT}</p>
              {#if vocoder.status?.supported !== false}
                <button type="button" class="btn btn-primary mt-2 min-h-11" disabled={vocoder.status?.job === 'running'} data-testid="slot-hear-install" onclick={installVoc}>{vocoder.status?.job === 'running' ? 'Installing…' : 'Install the vocoder'}</button>
              {/if}
            </div>
          {/if}
        </span>
        {#if app.pttOn}<span class="relative -ml-2 flex shrink-0 items-center max-sm:hidden" data-testid="slot-ptt-wrap">
          <button type="button" class="relative grid size-11 shrink-0 select-none place-items-center rounded transition-colors focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-accent {pa.state === 'tx' ? 'pulse bg-danger text-white' : pa.state === 'idle' ? 'text-fg hover:bg-fg/10' : 'text-muted hover:bg-fg/10'} {pa.state === 'busy' ? 'opacity-60' : ''}"
            style="touch-action: none; -webkit-touch-callout: none" aria-pressed={pa.state === 'tx'} aria-disabled={pa.state === 'busy' || pa.state === 'unavailable'}
            aria-label={pa.state === 'tx' ? 'Stop transmitting' : pa.state === 'idle' ? 'Push to talk: hold, or hold Space' : pa.reason} title={pa.state === 'tx' ? 'Release to stop' : pa.state === 'idle' ? (toggleTouch ? 'Tap to talk, tap again to stop' : coarse ? 'Hold to talk' : 'Hold to talk (or hold Space)') : pa.reason}
            data-testid="slot-ptt" data-state={pa.state} data-why={pa.why}
            onpointerdown={(e) => pttPointerDown(e, c)} onpointerup={pttPointerUp} onpointercancel={() => pttUp()} onlostpointercapture={() => { if (!toggleTouch) pttUp(); }} oncontextmenu={(e) => e.preventDefault()}
            onclick={() => toggleNote(c, pa)} onkeydown={(e) => pttEnter(e, c, pa)}>
            {#if pa.state === 'tx'}
              <Mic size={22} aria-hidden="true" /><span class="absolute inset-x-[7px] bottom-0 flex h-[9px] items-center justify-center" aria-hidden="true"><span class="h-[3px] w-full overflow-hidden rounded-full bg-white/30"><span class="block h-full rounded-full bg-white" style="width: {Math.round(ptt.level * 100)}%"></span></span></span>
            {:else if pa.state === 'idle'}
              <Mic size={22} aria-hidden="true" /><span class="absolute inset-x-[7px] bottom-0 flex h-[9px] items-center justify-center text-[8px] font-semibold uppercase leading-none tracking-wider text-muted" aria-hidden="true" data-testid="slot-ptt-hint">{#if !coarse && hear}Space{/if}</span>
            {:else}
              <span class="relative" aria-hidden="true"><MicOff size={22} />{#if pa.state === 'unavailable' && pa.why !== 'listen'}<TriangleAlert size={11} class="absolute -right-1.5 -top-1.5 text-warn" />{/if}</span>
            {/if}
          </button>
          {@render pttNoteBox(c, pa, 'absolute left-0 top-full z-20 mt-1 w-64')}
        </span>{/if}
        {#if webTx}
          <div class="min-w-0 flex-1" data-testid="web-tx"><p class="truncate text-3xl font-bold leading-tight {longCall(app.node?.callsign || 'You')}"><span class="font-mono">{app.node?.callsign || 'You'}</span></p><p class="truncate text-sm text-muted">Web{#if ptt.left !== null}{' · '}<span class="font-mono tabular-nums text-danger" data-testid="ptt-left">{countdown(ptt.left)}</span> left{/if}</p></div>
        {:else if pa.state === 'busy' && ptt.slot === c.slot}
          <div class="min-w-0 flex-1" data-testid="ptt-busy"><p class="truncate text-xl font-semibold leading-tight">Busy</p><p class="truncate text-sm text-muted">{pa.reason}</p></div>
        {:else if pa.state === 'unavailable' && ptt.slot === c.slot}
          <div class="min-w-0 flex-1" data-testid="ptt-denied"><p class="truncate text-xl font-semibold leading-tight">Not sent</p><p class="truncate text-sm text-muted">{pa.reason}</p></div>
        {:else if c.localTx}
          <div class="min-w-0 flex-1" data-testid="local-tx"><p class="truncate text-2xl font-semibold leading-tight">Local station</p><p class="truncate text-sm text-muted">Sending to {title}</p></div>
        {:else if c.talker}{@const t = c.talker}
          <div class="min-w-0 flex-1"><p class="truncate text-3xl font-bold leading-tight {longCall(t.callsign || (t.id ? `ID ${t.id}` : 'Someone'))}"><CallerButton get={c.get!}><span class="font-mono">{t.callsign || (t.id ? `ID ${t.id}` : 'Someone')}</span></CallerButton></p>{#if t.name || t.place}<p class="truncate text-base text-fg/80">{t.name}{#if t.name && t.place}{' · '}{/if}{#if t.place}<span class="text-muted">{t.place}</span>{/if}</p>{/if}</div>
        {:else if c.now}{@const n = c.now}
          <div class="min-w-0 flex-1"><p class="truncate text-3xl font-bold leading-tight {longCall(who(n))}"><CallerButton get={followNow(n, false)}><span class="font-mono">{who(n)}</span></CallerButton></p>{#if noModeNote(n)}<p class="truncate text-sm text-muted" data-testid="talker-note">{noModeNote(n)}</p>{/if}</div>
        {:else}
          <p class="min-w-0 flex-1 text-base text-muted max-sm:text-sm max-sm:leading-tight sm:truncate">{#if last}<span data-testid="slot-last">Last heard {#if hasCaller(callerFromNow(last, !!c.slot))}<button type="button" class="rounded font-mono font-semibold text-fg/80 hover:underline focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-current" aria-label="Details for {who(last)}" data-testid="slot-last-call" onclick={() => openCaller(() => callerFromNow(last, !!c.slot))}>{who(last)}</button>{:else}<b class="font-mono font-semibold text-fg/80">{who(last)}</b>{/if} · {agoText(sinceSec(last, clock.now))}</span>{:else}<span data-testid="slot-nothing-heard">Nothing heard yet</span>{/if}</p>
        {/if}
        <span class="contents max-sm:order-last max-sm:flex max-sm:basis-full max-sm:gap-2 max-sm:pl-11 max-sm:empty:hidden">{#if webTx || c.localTx}{:else if c.talker}{@render logQso(c.get!())}{:else if c.now}{@render logQso(followNow(c.now, false)())}{:else if last}{@render logQso(callerFromNow(last, !!c.slot))}{/if}</span>
        {#if c.live || webTx}<span class="shrink-0 rounded-md px-1.5 py-0.5 text-[11px] font-bold tracking-wider {tone === 'rx' ? 'bg-accent text-bg' : 'bg-danger text-white'}" title={tone === 'rx' ? 'Receiving the local station' : 'Transmitting the call on the radio'}>{tone === 'rx' ? 'RX' : 'TX'}</span>{/if}
      </div>
      {#if app.pttOn && !c.idle}
        <div class="relative mt-2 sm:hidden" data-testid="slot-ptt-bar-wrap">
          <button type="button" class="relative flex min-h-14 w-full select-none items-center justify-center gap-2 rounded border px-3 text-[15px] font-semibold transition-colors focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-accent {pa.state === 'tx' ? 'pulse border-danger bg-danger text-white' : pa.state === 'idle' ? 'border-line bg-surface-2 text-fg active:bg-fg/10' : 'border-line bg-surface-2 text-muted'} {pa.state === 'busy' ? 'opacity-60' : ''}"
            style="touch-action: none; -webkit-touch-callout: none" aria-pressed={pa.state === 'tx'} aria-disabled={pa.state === 'busy' || pa.state === 'unavailable'}
            aria-label={pa.state === 'tx' ? 'Stop transmitting' : pa.state === 'idle' ? (toggleTouch ? 'Push to talk: tap to talk, tap again to stop' : 'Push to talk: hold to talk') : pa.reason}
            data-testid="slot-ptt-bar" data-state={pa.state} data-why={pa.why}
            onpointerdown={(e) => pttPointerDown(e, c)} onpointerup={pttPointerUp} onpointercancel={() => pttUp()} onlostpointercapture={() => { if (!toggleTouch) pttUp(); }} oncontextmenu={(e) => e.preventDefault()}
            onclick={() => toggleNote(c, pa)} onkeydown={(e) => pttEnter(e, c, pa)}>
            {#if pa.state === 'tx'}
              <Mic size={22} class="shrink-0" aria-hidden="true" /><span class="truncate" aria-hidden="true">Transmitting · {toggleTouch ? 'tap' : 'release'} to stop{#if ptt.left !== null}{' · '}<span class="font-mono tabular-nums" data-testid="ptt-bar-left">{countdown(ptt.left)}</span>{/if}</span>
              <span class="absolute inset-x-3 bottom-1.5 h-[3px] overflow-hidden rounded-full bg-white/30" aria-hidden="true"><span class="block h-full rounded-full bg-white" style="width: {Math.round(ptt.level * 100)}%"></span></span>
            {:else if pa.state === 'idle'}
              <Mic size={22} class="shrink-0" aria-hidden="true" /><span aria-hidden="true">{toggleTouch ? 'Tap to talk' : 'Hold to talk'}</span>
            {:else}
              <span class="relative shrink-0" aria-hidden="true"><MicOff size={22} />{#if pa.state === 'unavailable' && pa.why !== 'listen'}<TriangleAlert size={11} class="absolute -right-1.5 -top-1.5 text-warn" />{/if}</span><span class="truncate" aria-hidden="true">{pa.state === 'unavailable' && pa.why === 'listen' ? 'Turn on Listen to talk' : pa.reason}</span>
            {/if}
          </button>
          {@render pttNoteBox(c, pa, 'mt-1 w-full')}
        </div>
      {/if}
    {:else}
      <p class="py-2 text-[15px] text-muted" data-testid="slot-empty">{split ? `Nothing runs on ${tsName(c.slot)}.` : 'The radio is idle.'} Tune to pick a mode.</p>
    {/if}
    {#if !c.uses}
    <div class="mt-2 flex items-start gap-2">
      <div class="hidden min-w-0 flex-1 flex-wrap gap-2 sm:flex" role="group" aria-label="Channels{where}" data-testid="slot-favorites">
        {#each own as f (f.id)}
          {@const on = !!c.cur && rowIsTarget(f.target, c.cur, c.mode === 'm17')}
          {@render pill(f.label || f.target, f.label && f.label !== f.target ? f.target : '', on, `Connect ${title} to ${f.label || f.target}${where}`, () => (split ? tap(f) : doTap(f)), 'slot-fav')}
        {/each}
      </div>
      <button type="button" class="flex min-h-12 w-full items-center justify-center gap-1.5 rounded px-3.5 text-[15px] font-semibold text-accent ring-1 ring-inset ring-accent/50 hover:bg-accent/10 sm:w-auto sm:shrink-0" aria-haspopup="dialog" data-testid="slot-more" aria-label="Tune{where}: modes, talkgroups, favorites{c.favs.length > FAV_CAP ? ` (${c.favs.length - FAV_CAP} more favorites)` : ''}" onclick={() => openTuner(c.mode, c.slot)}><SlidersHorizontal size={16} aria-hidden="true" />Tune</button>
    </div>
    {/if}
  </article>
  {/each}
</div>
{#if rowPins.length}
  <section class="mt-4" data-testid="pinned-row" aria-labelledby="pinned-h">
    <div class="mb-2 flex items-center justify-between gap-2">
      <h2 id="pinned-h" class="text-[11px] font-semibold uppercase tracking-[0.14em] text-muted">Pinned</h2>
      {#if reordering}
        <span class="flex items-center gap-1">
          <button type="button" class="inline-flex min-h-10 items-center rounded px-2 text-[13px] font-semibold text-accent hover:underline disabled:opacity-50" disabled={saving} data-testid="pinned-reorder-cancel" onclick={() => (reordering = false)}>Cancel</button>
          <button type="button" class="inline-flex min-h-10 items-center rounded px-2 text-[13px] font-semibold text-accent hover:underline disabled:opacity-50" disabled={saving} data-testid="pinned-reorder-done" onclick={doneReorder}>Done</button>
        </span>
      {:else if rowPins.length >= 2}
        <button type="button" class="inline-flex min-h-10 items-center rounded px-2 text-[13px] font-semibold text-accent hover:underline" data-testid="pinned-reorder" onclick={startReorder}>Re-order</button>
      {/if}
    </div>
    {#if reordering}
      <Reorder bind:items={draft} itemKey={(f) => f.id} name={(f) => f.label || f.target} label="Pinned favorites, in order" containerClass="grid min-w-0 grid-cols-2 gap-2 sm:flex sm:flex-wrap" cellClass="min-h-12 rounded border border-transparent bg-surface-2 sm:max-w-[14rem]">
        {#snippet children(f)}
          <span class="flex min-w-0 flex-col justify-center leading-tight"><span class="truncate text-[15px] font-semibold">{f.label || f.target}</span><span class="truncate text-[11px] text-muted">{modeTitle(f.mode, app.modes)}</span></span>
        {/snippet}
      </Reorder>
    {:else}
    <div class="grid min-w-0 grid-cols-2 gap-2 sm:flex sm:flex-wrap" role="group" aria-label="Pinned favorites">
      {#each rowPins as f (f.id)}
        {@render pill(f.label || f.target, modeTitle(f.mode, app.modes), pinLinked(f, models), `${runs(f.mode) ? 'Connect' : 'Switch to'} ${modeTitle(f.mode, app.modes)} ${runs(f.mode) ? 'to' : 'and connect to'} ${f.label || f.target}`, () => doTap(f), 'slot-pin')}
      {/each}
    </div>
    {/if}
  </section>
{/if}
<SlotPickDialog bind:open={slotUi.pickOpen} mode={slotUi.pickFav?.mode ?? slotUi.pickMode} options={slotUi.pickOptions} onpick={(n) => (slotUi.pickFav ? doTap(slotUi.pickFav, n) : slotUi.pickMode ? chipOnSlot(slotUi.pickMode, n) : undefined)} />
<Tuner bind:open={tunerOpen} mode={tunerMode} slot={tunerSlot} />
<PastQsos bind:open={pastOpen} call={pastCall} />
{/if}
