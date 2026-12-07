<script lang="ts">
  // The body of the Dashboard's tuner for one mode: a slim status (what it is linked to, Start/Stop, Disconnect, Drop dynamics), the search
  // field with a dial pad for numbers, then the rows: Always on (the statics on BrandMeister, TGIF and DMR+), Favorites as large tiles, Recent,
  // and the mode's whole talkgroup or reflector list filtered by the field. Tapping a row connects (and closes the tuner through `onconnected`);
  // its ⋯ opens one action sheet: connect on a timeslot, disconnect, favorite, pin, order, make or remove static.
  // `slot`: Split timeslots, the hat slot the tile is for (connect and Start go there without asking); Duplex, the TS switch starts there and
  // the rows of that timeslot show.
  import { api } from '../lib/api';
  import { app, refreshFavorites, refreshModes } from '../lib/store.svelte';
  import { toast, toastError } from '../lib/toast.svelte';
  import {
    CONFIRM_MS, isDMRPlus, defaultFavName, defaultSlot, effectiveSlot, hasSlots, perSlotActive, slotViews, slotFor, slotLocal, slotName, targetLine, favoritesInOrder, hasTarget, linkStatsText, linkStatsTitle, linkedTargets, m17Pick, modeChip, modeTitle, movedIds,
    needsVocoder, rfNotPassedText, notReadyShort, pendingOutcome, pickerKind, recentTargets, M17_MODULES, sortModes, stateText, targetBody, targetPlaceholder, targetText, targetValue,
    vocoderBusy, reconnectLabel, isAnalogRadio, txLine, targetLabel, targetTag, ECHO_CODECS, echoCodecOptions, echoCodec, echoCodecValues, visibleModes, hiddenModes, toggleHidden, detailLine, radioLine, radioWarning, noteLine, inboundText, refusedText,
  } from '../lib/modes';
  import { hostSlot, isSplit, slotChoice, stopSlot, tsName, type SlotNumber, type SlotOption } from '../lib/hatsplit';
  import SlotPickDialog from './SlotPickDialog.svelte';
  import { bmKey, revealBmKey } from '../lib/bmkey.svelte';
  import { bmShared, loadBM, setBM, trackBM } from '../lib/bmstate.svelte';
  import { tgifShared, loadTGIF, setTGIF } from '../lib/tgifstate.svelte';
  import { dmrStaticAvailable } from '../lib/dmr';
  import { bmDetailKey, parseGroup, slotsOf } from '../lib/bm';
  import { BM_NO_KEY, DMR_LOCK_TIP, TGIF_NO_TOKEN, tgifLockOff, canReconnect, hasStatics, linkedRows, lockLabel, mergeRows, modeStatics, pluralLabel, rowBadge, rowsSlotted, slotLine, staticsAnalogWarning, staticsKnown } from '../lib/tglist';
  import type { ListRow } from '../lib/tglist';
  import { dialPress, dialable, filterItems, tunerGroups } from '../lib/dashboard';
  import { setVocoder, trackVocoder, vocoder } from '../lib/vocoder.svelte';
  import type { Pending } from '../lib/modes';
  import type { BMState, EchoStation, Favorite, HostItem, HostList, ModeState, NodeInfo, Target } from '../lib/types';
  import FavoriteDialog from './FavoriteDialog.svelte';
  import Confirm from './Confirm.svelte';
  import Dialog from './Dialog.svelte';
  import NodePicker from './NodePicker.svelte';
  import { emptyListNote, tgName, tgSearch } from '../lib/hostlists';
  import { loadTGList, tgItems } from '../lib/tglists.svelte';
  import Plug from '@lucide/svelte/icons/plug';
  import Unplug from '@lucide/svelte/icons/unplug';
  import Lock from '@lucide/svelte/icons/lock';
  import LockOpen from '@lucide/svelte/icons/lock-open';
  import Star from '@lucide/svelte/icons/star';
  import StarOff from '@lucide/svelte/icons/star-off';
  import Ellipsis from '@lucide/svelte/icons/ellipsis';
  import Search from '@lucide/svelte/icons/search';
  import Plus from '@lucide/svelte/icons/plus';
  import Power from '@lucide/svelte/icons/power';
  import Pin from '@lucide/svelte/icons/pin';
  import Pencil from '@lucide/svelte/icons/pencil';
  import ArrowUp from '@lucide/svelte/icons/arrow-up';
  import ArrowDown from '@lucide/svelte/icons/arrow-down';
  import Grid from '@lucide/svelte/icons/grid-3x3';
  import Delete from '@lucide/svelte/icons/delete';
  import Trash from '@lucide/svelte/icons/trash-2';
  import ChevronRight from '@lucide/svelte/icons/chevron-right';

  import { navigate } from '../lib/router.svelte';

  let { mode, slot: hatSlot = 0, onconnected }: { mode: string; slot?: 0 | 1 | 2; /** A connect went through (the tuner closes). */ onconnected?: () => void } = $props();

  const list = $derived(sortModes(app.modes));
  const active = $derived(app.node?.active ?? '');
  // Split timeslots: a mode on either slot is active (`active` mirrors TS2 only), and "on TS1" / "on TS2" says where.
  const hatSplit = $derived(isSplit(app.node));
  const onHat = (name: string) => (hatSplit ? hostSlot(app.node, name) > 0 : !!name && name === active);
  const activeAll = $derived(hatSplit ? (app.node?.slots ?? []).map((x) => x.active ?? '').filter(Boolean) : active);
  const sel = $derived(mode);
  const info = $derived(list.find((m) => m.name === sel));
  const isActive = $derived(!!sel && onHat(sel));
  const st = $derived(isActive && !hatSplit ? app.node?.mode : info?.status);
  const selSlot = $derived(hostSlot(app.node, sel));
  // Split: stopping needs the slot the mode is on; on neither there is nothing to stop.
  const stopOn = $derived(hatSplit ? stopSlot(app.node, sel, info?.onSlot) : 0);
  const canStop = $derived(!hatSplit || stopOn !== 0);
  const linked = $derived(isActive && (st?.state === 'connected' || st?.state === 'connecting') && !!st?.target);
  const kind = $derived(pickerKind(info));
  const title = $derived(info?.title || modeTitle(sel));

  // ---- Activating a mode: highlighted at once, confirmed by the node status, "Not confirmed" after CONFIRM_MS.
  let busy = $state(false);
  let pending = $state<Pending | null>(null), now = $state(Date.now());
  let timer: ReturnType<typeof setTimeout> | undefined;
  const outcome = $derived(pendingOutcome(pending, active, now));
  $effect(() => { if (outcome === 'confirmed') { pending = null; clearTimeout(timer); } });
  $effect(() => () => clearTimeout(timer));
  function expect(m: string) {
    clearTimeout(timer);
    now = Date.now();
    pending = { mode: m, since: now };
    timer = setTimeout(() => { now = Date.now(); }, CONFIRM_MS + 50);
  }
  async function run(fn: () => Promise<unknown>, ok: string, expected?: string): Promise<boolean> {
    if (busy) return false;
    busy = true;
    if (expected !== undefined && expected !== active && !hatSplit) expect(expected);
    try { await fn(); toast(ok); return true; } catch (e) { pending = null; toastError(e); return false; } finally { busy = false; }
  }

  // ---- The input row.
  let text = $state(''), module = $state('C'), pickedName = $state('');
  $effect(() => { void sel; text = ''; pickedName = ''; tsel = null; lockErr = ''; dial = false; });
  // The dial pad (numeric targets): big keys that edit the field; it never pops the phone keyboard.
  let dial = $state(false);
  const canDial = $derived(dialable(info));
  function press(k: string) { text = dialPress(text, k); pickedName = ''; }
  // The timeslot of a mode that runs on both slots: the choice on the TS1/TS2 toggle, else the slot last used on the mode (TS2 at first).
  let tsel = $state<1 | 2 | null>(null);
  // The TS1/TS2 toggle: on a duplex hat only. In Split the tile fixes the timeslot (the title says "Tune TS2").
  const slotted = $derived(!hatSplit && hasSlots(info));
  const slot = $derived(tsel ?? (!hatSplit && hatSlot ? hatSlot : defaultSlot(info)));
  const value = $derived(targetValue(sel, text, module));
  let hostLists = $state<Record<string, HostList>>({});
  const tried = new Set<string>();
  $effect(() => {
    const m = sel;
    if (kind !== 'hosts' || tried.has(m)) return;
    tried.add(m);
    api.hostLists(m).then((h) => { hostLists[m] = h; }).catch(() => { hostLists[m] = { mode: m, items: [], etag: '' }; });
  });
  const hosts = $derived(hostLists[sel]?.items ?? []);
  // BrandMeister and TGIF: the talkgroup list names the numbers; a bare number is accepted without it.
  const tgs = $derived(kind === 'talkgroups' ? tgItems(sel) : []);
  $effect(() => { if (kind === 'talkgroups') loadTGList(sel); });
  $effect(() => { if (kind === 'talkgroups') pickedName = tgName(tgs, text); });
  function pickHost(o: HostItem) {
    pickedName = o.name;
    const s = sel === 'm17' ? m17Pick(o.value, module) : null;
    if (s) { text = s.reflector; module = s.module; }
  }
  function pickTG(o: HostItem) { pickedName = o.name; }
  function pickNode(i: NodeInfo) { pickedName = i.callsign || ''; }
  function pickEcho(e: EchoStation) { pickedName = e.location || ''; }
  /** A warning toast when an AMBE mode was just selected and the vocoder is missing or installing. */
  function noVoiceWarning() { if (needsVocoder(info, voc, preset)) toast('Connected, but no voice until the AMBE vocoder is installed.', 'info', 7000); }
  // Split: a mode not running always asks which slot to run on; one already on a slot goes there.
  let pickOpen = $state(false), pickOptions = $state<SlotOption[]>([]), pickThen = $state<((n: SlotNumber) => unknown) | null>(null);
  function inSlot(then: (n: SlotNumber) => unknown) {
    const fixed = hostSlot(app.node, sel) || hatSlot; // a card's sheet runs the mode on that card's slot
    if (fixed) return then(fixed);
    const ch = slotChoice(app.node, sel, app.nowcalling?.calls ?? (app.nowcalling?.current ? [app.nowcalling.current] : []));
    if (ch.kind === 'slot') return then(ch.slot);
    pickOptions = ch.options; pickThen = then; pickOpen = true;
  }
  const done = (ok: boolean) => { if (ok) onconnected?.(); };
  const connect = (t = value, name = pickedName, sl: number | undefined = slot) => {
    if (!t) { toast(sel === 'm17' ? 'Enter a reflector such as M17-XXX' : 'Enter a target', 'error'); return; }
    if (hatSplit) return inSlot((n) => run(async () => { await api.select(sel, targetBody(t, { ...(name ? { name } : {}), slot: n })); text = ''; noVoiceWarning(); }, `${title}: connecting to ${t} on ${tsName(n)}`, sel).then(done));
    const s = slotFor(info, sl); // a single-slot connection sends none
    return run(async () => { await api.select(sel, targetBody(t, { ...(name ? { name } : {}), ...(s ? { slot: s } : {}) })); text = ''; noVoiceWarning(); }, `${title}: connecting to ${t}${s ? ` on TS${s}` : ''}`, sel).then(done);
  };
  const activate = () => (hatSplit ? inSlot((n) => run(async () => { await api.select(sel, { slot: n }); noVoiceWarning(); }, `${title} is active on ${tsName(n)}`, sel)) : run(async () => { await api.select(sel); noVoiceWarning(); }, `${title} is active`, sel));
  const startStop = () => (isActive ? (canStop ? run(() => api.select('', hatSplit ? { slot: stopOn } : undefined), 'Parrot stopped', '') : undefined) : activate());
  const stop = () => (canStop ? run(() => api.select('', hatSplit ? { slot: stopOn } : undefined), hatSplit ? `${tsName(stopOn)} stopped` : 'No mode is active', '') : undefined);
  // A disconnect can come back with a notice (BrandMeister would not remove a static talkgroup); the disconnect itself went through.
  async function disconnectCall(slot?: number) {
    const r = await api.disconnect(slot);
    if (r.notice) toast(r.notice, 'error', 9000);
    if (bmTrack) void loadBM();
  }
  const disconnect = () => run(() => disconnectCall(hatSplit ? selSlot : undefined), 'Disconnected');
  const disconnectSlot = (n: number) => run(() => disconnectCall(n), `Disconnected TS${n}`);

  const recent = $derived(recentTargets(app.heard, app.nowcalling?.recent ?? [], sel).filter((t) => !app.favorites.some((f) => f.mode === sel && f.target === t)));
  const favs = $derived(favoritesInOrder(app.favorites, sel));

  // ---- The one list of the mode: its favorites and, on BrandMeister (Homebrew) and DMR+, its static talkgroups. The star saves a favorite, the lock makes a
  // talkgroup static (BrandMeister's API with a key; DMR+ saves it in the settings and logs in again). The statics come from BrandMeister's profile (the
  // state is shared and polled while the page shows BrandMeister) or from the mode list (DMR+).
  const listTitle = $derived(pluralLabel(targetLabel(info)));
  const isTG = $derived(targetTag(info) === 'TG');
  const bmTrack = $derived(sel === 'bm' && info?.connection === 'homebrew');
  $effect(() => {
    if (!bmTrack) return;
    bmKey.version; // the key was saved or removed in the settings
    return trackBM();
  });
  // The node reads the BrandMeister profile right after a tune and then every few seconds until it lists the talkgroup, and refreshes its cache; the
  // status detail changes when those facts arrive ("(static in SelfCare)"), so read the state then instead of waiting for the poll. It answers from the cache.
  let bmDetailSeen: string | null = null;
  $effect(() => {
    const key = bmTrack ? bmDetailKey([st?.detail, ...(st?.slots?.map((x) => x.detail) ?? [])]) : null;
    if (key !== null && bmDetailSeen !== null && key !== bmDetailSeen) void loadBM();
    bmDetailSeen = key;
  });
  const bmSt = $derived(bmTrack ? bmShared.st : null);
  // TGIF (optional API token): the node reads the static talkgroups once after each login and caches them. Opening the mode asks for one paced refresh; a
  // login (the state turning ready) reads the cache again. Nothing is polled.
  const tgifTrack = $derived(sel === 'tgif');
  let tgifSeen = false;
  $effect(() => {
    if (!tgifTrack) { tgifSeen = false; return; }
    void loadTGIF(!tgifSeen);
    tgifSeen = true;
  });
  let tgifLogin = '';
  $effect(() => {
    const k = tgifTrack ? st?.state ?? '' : '';
    if (k !== tgifLogin && (k === 'ready' || k === 'connected')) void loadTGIF();
    tgifLogin = k;
  });
  const tgifSt = $derived(tgifTrack ? tgifShared.st : null);
  const withStatics = $derived(hasStatics(info, tgifSt));
  const statics = $derived(modeStatics(info, bmSt, tgifSt));
  const known = $derived(staticsKnown(info, bmSt, tgifSt));
  // In Split a mode logs in as a simplex hotspot on its tile's timeslot: its statics all come down there, so the rows carry no slot.
  const rowsSlot = $derived(!hatSplit && rowsSlotted(info));
  const singleSlot = $derived(isDMRPlus(sel) ? 2 : sel === 'tgif' ? (info?.slots?.[0] ?? 2) : bmSt?.duplex ? (info?.slots?.[0] ?? 2) : (bmSt?.simplexSlot ?? 0));
  const lockShown = $derived(sel === 'bm' ? bmTrack : sel === 'tgif' ? !!tgifSt?.tokenSet : dmrStaticAvailable(info));
  const linkedNow = $derived(isActive && (st?.state === 'connected' || st?.state === 'connecting') ? linkedTargets(st).filter((t) => !t.incoming && !t.app && !t.private) : []);
  const draftOk = $derived(!!value && (isTG ? /^\d+$/.test(value) : !!pickedName || kind !== 'nodes'));
  const rows = $derived(mergeRows(favs, statics, { slotted: rowsSlot, singleSlot, m17: sel === 'm17' }, [
    ...linkedNow.map((t) => ({ target: t.id, slot: t.slot, ...(t.name && t.name !== t.id ? { name: t.name } : {}) })),
    ...(draftOk ? [{ target: value, slot, name: pickedName, draft: true }] : []),
  ]));
  // The rows of the timeslot being tuned (a mode with per-slot rows), grouped: Always on, Favorites, the linked target that is neither.
  const groups = $derived(tunerGroups(rows, rowsSlot ? (slot === 1 ? 1 : 2) : 0));
  /** The linked target each row is: one row per link, so a link never has two Disconnect buttons. */
  const linkMap = $derived(linkedRows(rows, linkedNow, { slotted: rowsSlot, m17: sel === 'm17' }));
  const linkKeys = $derived(new Map([...linkMap].map(([r, t]) => [r.key, t] as const)));
  const rowLinked = (r: ListRow): Target | undefined => linkMap.get(r) ?? linkKeys.get(r.key);
  const rowTag = (r: ListRow) => (isTG ? `TG ${r.target}` : r.target);
  const rowName = (r: ListRow) => (r.fav?.label && r.fav.label !== r.fav.target ? r.fav.label : r.name || (kind === 'talkgroups' ? tgName(tgs, r.target) : ''));
  const rowDetail = (r: ListRow) => (rowsSlot ? views.find((v) => v.slot === r.slot)?.linked?.detail : st?.detail);
  const rowBadgeText = (r: ListRow) => rowBadge(r.kind, { statics: withStatics && known, linked: !!rowLinked(r), bm: sel === 'bm', tgif: sel === 'tgif', detail: rowDetail(r), state: st?.state });
  /** A row for a target of Recent or the whole list, so the action sheet and the star work the same: the list's row when there is one. */
  function rowOf(target: string, name = ''): ListRow {
    const sl = rowsSlot ? (slot === 1 ? 1 : 2) : 0;
    const t = target.trim();
    const had = rows.find((r) => r.slot === sl && r.target.toUpperCase() === t.toUpperCase());
    if (had) return had;
    return { key: `x:${sl}:${t}`, slot: sl, apiSlot: rowsSlot ? sl : singleSlot, target: t, tg: /^\d+$/.test(t) ? Number(t) : 0, kind: 'dynamic', ...(name ? { name } : {}) };
  }
  /** Tap a row: connect it; a static or the linked one has nothing to connect, so it opens its actions. */
  function go(r: ListRow) {
    if (r.kind === 'static' || rowLinked(r)) { openActions(r); return; }
    const nm = rowName(r);
    void connect(r.target, nm && nm !== r.target ? nm : '', r.slot || undefined);
  }
  // ---- The action sheet of a row (its ⋯).
  let act = $state.raw<ListRow | null>(null), actOpen = $state(false);
  // Recent: the rows that are neither statics nor favorites and the recent targets, not what is linked now (the status block shows that).
  const recentRows = $derived.by(() => {
    const out = groups.other.filter((r) => !rowLinked(r));
    for (const t of recent) if (!out.some((r) => r.target === t)) { const r = rowOf(t, kind === 'talkgroups' ? tgName(tgs, t) : ''); if (!rowLinked(r) && !r.fav && r.kind !== 'static') out.push(r); }
    return out;
  });
  function openActions(r: ListRow) { act = r; actOpen = true; }
  const later = (fn: () => unknown) => { actOpen = false; void fn(); };
  /** Why the lock of a row is off, or '' when it can be pressed. */
  function lockOff(r: ListRow): string {
    if (!r.tg) return 'Only a talkgroup number can be static';
    if (sel === 'bm') {
      if (!bmSt?.keySet) return BM_NO_KEY;
      if (r.kind !== 'static' && parseGroup(String(r.tg)).error) return parseGroup(String(r.tg)).error;
    }
    if (sel === 'tgif') {
      const w = tgifLockOff(tgifSt, r.apiSlot, r.tg, r.kind === 'static');
      if (w) return w;
    }
    return lockBusy ? 'Working…' : '';
  }
  const lockTip = (r: ListRow) => lockOff(r) || lockLabel(rowsSlot, r.slot, r.tg, r.kind === 'static') + (isDMRPlus(sel) ? `. ${DMR_LOCK_TIP}` : '');
  let lockBusy = $state(false), lockErr = $state('');
  async function toggleLock(r: ListRow) {
    if (lockBusy || lockOff(r)) return;
    lockBusy = true;
    lockErr = '';
    const on = r.kind === 'static', at = rowsSlot ? ` on TS${r.slot}` : '';
    try {
      if (sel === 'bm') setBM(await (on ? api.bmRemoveStatic(r.apiSlot, r.tg) : api.bmAddStatic(r.apiSlot, r.tg)));
      else if (sel === 'tgif') setTGIF(await (on ? api.tgifRemoveStatic(r.apiSlot, r.tg) : api.tgifAddStatic(r.apiSlot, r.tg)));
      else { await (on ? api.dmrRemoveStatic(sel, r.apiSlot, r.tg) : api.dmrAddStatic(sel, r.apiSlot, r.tg)); await refreshModes(); }
      toast(on ? `TG ${r.tg} is no longer static${at}` : `TG ${r.tg} is static${at}`);
    } catch (e) { lockErr = e instanceof Error ? e.message : 'Cannot reach the server'; } finally { lockBusy = false; }
  }
  async function dropDynamics() {
    if (lockBusy || !bmSt) return;
    lockBusy = true;
    lockErr = '';
    try {
      let s: BMState | undefined;
      for (const n of slotsOf(bmSt)) s = await api.bmDropDynamic(n);
      if (s) setBM(s);
      toast('Dynamic groups dropped');
    } catch (e) { lockErr = e instanceof Error ? e.message : 'Cannot reach the server'; } finally { lockBusy = false; }
  }

  // ---- Favorites: Favorite saves the row (no name asked: the list's name, if any), pin puts it on every tile's channel strip and the tuner's Pinned.
  let dlg = $state(false), editing = $state<Favorite | null>(null), delFav = $state<Favorite | null>(null), delOpen = $state(false);
  async function toggleStar(r: ListRow) {
    if (busy) return;
    const f = r.fav;
    if (f) {
      if (f.pinned || (f.label && f.label !== f.target && f.label !== defaultFavName(f.target, rowName(r)))) { delFav = f; delOpen = true; return; }
      delFav = f;
      await remove();
      return;
    }
    busy = true;
    try {
      const n = rowName(r);
      await api.addFavorite({ mode: sel, target: r.target, ...(n && n !== r.target ? { label: defaultFavName(r.target, n) } : {}), ...(rowsSlot ? { slot: r.slot } : {}) });
      await refreshFavorites();
      toast('Favorite saved');
    } catch (x) { toastError(x); } finally { busy = false; }
  }
  async function pin(f: Favorite) {
    try { await api.updateFavorite(f.id, { pinned: !f.pinned }); await refreshFavorites(); toast(f.pinned ? 'Removed from the dashboard' : 'Pinned to the dashboard'); } catch (e) { toastError(e); }
  }
  async function move(f: Favorite, delta: number) {
    const ids = movedIds(favs, f.id, delta);
    if (!ids) return;
    try { await api.reorder(sel, ids); await refreshFavorites(); } catch (e) { toastError(e); }
  }
  async function remove() {
    const f = delFav; if (!f) return;
    try { await api.deleteFavorite(f.id); await refreshFavorites(); toast('Favorite removed'); } catch (e) { toastError(e); }
  }
  $effect(() => { if (!app.modes.length) refreshModes().catch(() => {}); });

  const voc = $derived(vocoder.status);
  // ---- The echo test's codec: saved at once, used by the next recording (the node restarts the echo test on a save).
  let codecBusy = $state(false);
  const codec = $derived(echoCodec(info));
  const codecOptions = $derived(echoCodecOptions(app.node?.radio.preset, app.node?.radio.hatMode));
  const ambeNote = $derived(sel === 'echotest' && codec !== 'plain' && needsVocoder(info, voc, app.node?.radio.preset));
  async function setCodec(ev: Event) {
    const el = ev.currentTarget as HTMLSelectElement, v = el.value;
    if (codecBusy || v === codec) return;
    codecBusy = true;
    try {
      await api.saveMode('echotest', { values: echoCodecValues(info, v) });
      await refreshModes();
      toast(`Parrot codec: ${codecOptions.find((o) => o.value === v)?.label ?? v}. The next recording uses it.`);
    } catch (e) { el.value = codec; toastError(e); } finally { codecBusy = false; }
  }
  const preset = $derived(app.node?.radio.preset);
  // On a sound-chip radio a key-up goes to the active mode's tuned target; an MMDVM hat's radio picks it itself.
  const analog = $derived(isAnalogRadio(app.node?.radio));
  const tx = $derived(txLine(info, st, isActive, analog));
  const staticsWarn = $derived(staticsAnalogWarning(info, bmSt, analog));

  // The software AMBE vocoder: an install is a helper job; the shared store polls until it ends.
  $effect(() => trackVocoder());

  // A mode that holds a talkgroup per slot: one row per linked slot (TS1, TS2), each with its own Disconnect, detail and talker.
  // While the mode is active, both slots always have a row: linked, or not connected with the slot's remembered talkgroup.
  // Split timeslots: the mode runs on one slot only, so no per-slot rows.
  const views = $derived(isActive && !hatSplit && sel !== 'echotest' && perSlotActive(info, st) ? slotViews(info, st) : []);

  // ---- Slot lines: what a slot listens to. A mode with statics reads "TS1 · Static TG 91" (Listening) or "TS2 · TG 92 Dynamic · Static TG 93" (TGIF: "TG 92 Linked"), never "Not connected" while logged in.
  const lineOn = $derived(isActive && sel !== 'echotest' && known);
  const staticTgs = (slot: number): number[] => [...new Set(statics.filter((x) => !slot || x.slot === slot).map((x) => x.tg))].sort((a, b) => a - b);
  const lineFor = (slot: number, tuned: Target | undefined, last: Target | undefined, state: ModeState | undefined) => slotLine({ slot, statics: staticTgs(slot), tuned, last, state, tgif: sel === 'tgif' });
  const sline = $derived(lineOn && !views.length ? lineFor(0, linked ? st?.target : undefined, info?.last, st?.state) : undefined);
  // Reconnect is never offered for a talkgroup known to be static, active or not (unknown statics: it is).
  const lastOk = $derived(canReconnect(info?.last, statics, rowsSlot ? (info?.last?.slot ?? 0) : 0));
  const levels = $derived(st?.levels ?? (sel === 'echotest' ? app.node?.echoTest : undefined));

  // ---- The directory of the mode (talkgroup names, reflectors): shown only as search results while something is typed, never as a list. AllStar and EchoLink search the server in the field's own dropdown.
  const RESULTS = 10;
  const pool = $derived(kind === 'talkgroups' ? tgs : kind === 'hosts' ? hosts : []);
  const found = $derived.by(() => {
    if (!text.trim() || !pool.length) return { shown: [] as HostItem[], total: 0 };
    if (kind === 'talkgroups') { const all = tgSearch(tgs, text, Infinity); return { shown: all.slice(0, RESULTS), total: all.length }; }
    return filterItems(hosts, text, RESULTS);
  });
  /** A list item as a row target: an M17 reflector gets the module of the field. */
  const itemTarget = (o: HostItem) => (sel === 'm17' ? (m17Pick(o.value, module) ? `${m17Pick(o.value, module)!.reflector} ${m17Pick(o.value, module)!.module}` : o.value) : o.value);
  const listsShown = $derived(!!info?.configured && sel !== 'echotest' && hasTarget(info));
  // The linked targets, one line each (per slot on a mode that holds one per slot).
  const statusOn = $derived(isActive ? (st?.state === 'connected' ? 'ok' : st?.state === 'error' ? 'err' : 'warn') : 'off');
  const detailsShown = $derived(!!(detailLine(sel, st, isActive) || radioLine(info) || (isActive && st?.link) || st?.inbound));
  const warnLines = $derived([noteLine(st, isActive), radioWarning(info), ...(info?.warnings ?? []), isActive && st?.registration && !st.registration.registered ? `Not registered yet${st.registration.lastError ? `: ${st.registration.lastError}` : ''}` : ''].filter(Boolean));
</script>

{#snippet sectionHead(label: string, extra?: import('svelte').Snippet)}
  <div class="mb-1.5 flex min-h-8 items-center gap-2">
    <h3 class="text-[11px] font-semibold uppercase tracking-[0.12em] text-muted">{label}</h3>
    {#if extra}<span class="ml-auto flex items-center gap-1">{@render extra()}</span>{/if}
  </div>
{/snippet}

{#snippet row(r: ListRow, tid: string)}
  {@const lk = rowLinked(r)}
  {@const nm = rowName(r)}
  {@const badge = rowBadgeText(r)}
  <li class="flex items-stretch" data-testid="tg-row" data-target={r.target} data-slot={r.slot || undefined} data-linked={!!lk} data-kind={r.kind} data-group={tid}>
    <button type="button" class="flex min-h-12 min-w-0 flex-1 items-center gap-3 rounded-l px-3 text-left hover:bg-surface-2 disabled:opacity-50" disabled={busy}
      data-testid={r.kind === 'static' || lk ? 'row-open' : 'row-connect'} aria-label="{r.kind === 'static' || lk ? 'Actions for' : `Connect ${title} to`} {rowTag(r)}{nm && nm !== r.target ? ` ${nm}` : ''}{rowsSlot ? ` on TS${r.slot}` : ''}" onclick={() => go(r)}>
      <span class="{isTG ? 'w-[4.5rem]' : 'max-w-[55%]'} shrink-0 truncate font-mono text-[15px] font-semibold {lk ? 'text-ok' : ''}">{r.target}</span>
      <span class="min-w-0 flex-1 truncate text-sm {nm && nm !== r.target ? '' : 'text-muted'}" data-testid="row-name">{nm && nm !== r.target ? nm : isTG ? 'Talkgroup' : ''}</span>
      {#if r.fav}<Star size={13} class="shrink-0 fill-accent text-accent" aria-label="Favorite" />{/if}
      {#if badge}<span class="shrink-0 text-[11px] font-semibold uppercase tracking-wide {r.kind === 'static' ? 'text-accent' : lk ? 'text-ok' : 'text-muted'}" data-testid="row-badge">{badge}</span>{/if}
    </button>
    <button type="button" class="grid w-12 shrink-0 place-items-center rounded-r text-muted hover:bg-surface-2 hover:text-fg" data-testid="row-more" aria-haspopup="dialog" aria-label="More for {rowTag(r)}{rowsSlot ? ` on TS${r.slot}` : ''}" onclick={() => openActions(r)}><Ellipsis size={18} aria-hidden="true" /></button>
  </li>
{/snippet}

<div class="space-y-5">
  {#if outcome === 'unconfirmed' && pending}
    <p class="flex flex-wrap items-center gap-2 text-sm text-warn" role="status" data-testid="not-confirmed">Not confirmed: the node still reports {active ? modeTitle(active, app.modes) : 'no mode'}, not {pending.mode ? modeTitle(pending.mode, app.modes) : 'idle'}.
      <button type="button" class="text-xs underline hover:no-underline" onclick={() => { pending = null; }}>Dismiss</button></p>
  {/if}
  {#if info}
  <section class="grid min-w-0 gap-5 {listsShown ? 'lg:grid-cols-2 lg:gap-x-8' : ''}" aria-label="{title} controls" data-testid="mode-panel" data-mode={sel}>
  <div class="min-w-0 space-y-5">
    <!-- Status: one quiet block; what this mode is doing and its one or two actions. -->
    <div class="space-y-2" data-testid="mode-status">
      <div class="flex min-h-11 items-center gap-2">
        <span class="size-2.5 shrink-0 rounded-full {statusOn === 'ok' ? 'bg-ok' : statusOn === 'err' ? 'bg-danger' : statusOn === 'warn' ? 'bg-warn' : 'bg-muted/50'}" aria-hidden="true"></span>
        <p class="min-w-0 flex-1 text-sm">
          {#if !info.configured}<span class="text-muted">Not set up</span>
          {:else if isActive}<b class="font-semibold">{sel === 'echotest' ? (st?.state === 'connected' ? 'Running' : stateText(st?.state)) : stateText(st?.state)}</b>{#if hatSplit && selSlot}<span class="text-muted" data-testid="panel-slot-badge">{` · on ${tsName(selSlot)}`}</span>{/if}
          {:else}<span class="text-muted">Not running</span>{#if !hatSplit && active}<span class="text-muted">{` · ${modeTitle(active, app.modes)} is on`}</span>{/if}{/if}
        </p>
        {#if info.configured}
          {#if sel === 'echotest'}
            <button class="btn min-h-11 px-4 {isActive ? 'btn-bad-outline' : 'btn-primary'}" disabled={busy || (isActive && !canStop)} onclick={startStop}><Power size={15} aria-hidden="true" />{isActive ? 'Stop' : 'Start parrot'}</button>
          {:else if isActive}
            <button class="btn min-h-11 border-transparent px-3 text-muted hover:text-fg" disabled={busy || !canStop} onclick={stop} data-testid="mode-stop" title="Make no mode active: the radio goes idle"><Power size={15} aria-hidden="true" />Stop</button>
          {:else}
            <button class="btn btn-accent-outline min-h-11 px-4" disabled={busy} onclick={activate} title="Make {title} the {hatSplit ? `mode of ${tsName(hatSlot || 2)}` : "node's active mode"} without connecting" data-testid="make-active"><Power size={15} aria-hidden="true" />Start</button>
          {/if}
        {/if}
      </div>

      {#if info.configured && sel !== 'echotest' && isActive}
        <ul class="space-y-1.5">
          {#each views.length ? views.map((v) => v.slot) : [0] as n (n)}
            {@const v = views.find((x) => x.slot === n)}
            {@const r = v?.linked}
            {@const ln = v ? (lineOn ? lineFor(n, r?.target, v.last, st?.state) : undefined) : sline}
            {@const isLinked = v ? !!r : linked}
            {@const lastT = v ? v.last : info.last}
            {@const reOk = v ? (ln ? ln.reconnect : lastT && canReconnect(lastT, statics, n)) : (sline ? sline.reconnect : lastOk)}
            <li class="flex min-h-12 items-center gap-3 rounded bg-surface-2/70 px-3 py-1.5" data-testid={v ? 'slot-row' : 'linked-row'} data-slot={n || undefined} data-linked={isLinked}>
              {#if n}<span class="w-8 shrink-0 text-[11px] font-semibold uppercase tracking-wide text-muted">TS{n}</span>{/if}
              <span class="min-w-0 flex-1">
                {#if ln && ln.kind !== 'idle' && st?.state !== 'error'}
                  {#if ln.head}
                    <span class="flex flex-wrap items-baseline gap-x-2" data-testid={v ? 'slot-target' : 'linked-target'}>
                      <span class="whitespace-nowrap font-mono text-lg font-semibold">{ln.head}</span>
                      <span class="whitespace-nowrap text-[11px] font-semibold uppercase tracking-wider {ln.tunedStatic ? 'text-accent' : 'text-ok'}">{ln.badge}</span>
                    </span>
                  {:else}
                    <span class="block text-sm font-semibold" data-testid={v ? 'slot-target' : 'linked-target'}>Always on</span>
                    <span class="block text-xs text-muted" data-testid="slot-listening">Listening to its static talkgroups</span>
                  {/if}
                  {#if ln.others.length}
                    <span class="mt-1.5 flex flex-wrap gap-1.5" data-testid="slot-statics" role="list" aria-label="Static talkgroups">
                      {#each ln.others as t (t)}<span role="listitem" class="inline-flex items-center gap-1 rounded bg-surface px-2 py-0.5 font-mono text-xs text-muted ring-1 ring-line"><Lock size={10} aria-hidden="true" /><span class="sr-only">Static </span>TG {t}</span>{/each}
                    </span>
                  {/if}
                {:else if isLinked}
                  <span class="block truncate font-mono text-lg font-semibold" data-testid={v ? 'slot-target' : 'linked-target'}>{v && r ? `${targetTag(info) === 'TG' ? 'TG ' : ''}${targetText(r.target)}` : targetLine(st?.target, info)}</span>
                {:else if !v && st?.error}
                  <span class="block text-sm text-danger" role="alert">{st.error}</span>
                {:else}
                  <span class="block text-sm text-muted" data-testid="slot-unlinked">Not connected</span>
                  {#if lastT}<span class="block truncate text-xs text-muted" data-testid="last-tune">Last: <span class="font-mono">{targetLine(lastT, info)}</span></span>{/if}
                {/if}
                {#if r && r.state !== 'connected' && r.detail?.trim()}<span class="block break-words text-xs {r.state === 'error' ? 'text-danger' : 'text-muted'}" data-testid="slot-detail">{r.detail}</span>{/if}
              </span>
              {#if isLinked && (!ln || ln.disconnect)}
                <button class="btn btn-bad-outline min-h-10 shrink-0" disabled={busy} data-testid={v ? 'slot-disconnect' : 'disconnect'} aria-label="{ln?.disconnect ?? 'Disconnect'}{n ? ` on TS${n}` : ''}" onclick={() => (n ? disconnectSlot(n) : disconnect())}><Unplug size={14} aria-hidden="true" />Disconnect</button>
              {:else if !isLinked && lastT && reOk && hasTarget(info)}
                {@const lt = (ln?.reconnect ?? lastT) as Target}
                <button type="button" class="btn min-h-10 max-w-[45%] shrink-0 truncate" disabled={busy} data-testid={v ? 'slot-reconnect' : 'reconnect'} aria-label="{reconnectLabel(info, lt)}{n ? ` on TS${n}` : ''}" title="Connect {title} to {lt.id}{n ? ` on TS${n}` : ''} again" onclick={() => connect(lt.id, lt.name && lt.name !== lt.id ? lt.name : '', n || lt.slot)}>{reconnectLabel(info, lt)}</button>
              {/if}
            </li>
          {/each}
        </ul>
      {/if}
      {#if bmTrack && bmSt && isActive}
        <button type="button" class="btn min-h-10 w-full" disabled={lockBusy || !bmSt.keySet} data-testid="bm-drop" title={bmSt.keySet ? 'Drop the dynamic talkgroups' : BM_NO_KEY} onclick={dropDynamics}><Unplug size={14} aria-hidden="true" />Drop all dynamic talkgroups</button>
      {/if}
      {#each warnLines as w}<p class="break-words text-xs text-warn" role="status" data-testid="mode-warning">{w}</p>{/each}
      {#if tx}<p class="break-words text-xs {tx.warn ? 'text-warn' : 'text-muted'}" data-testid="tx-target" data-warn={tx.warn}>{tx.text}</p>{/if}
      {#if detailsShown}
        <details class="group text-xs text-muted">
          <summary class="flex min-h-8 cursor-pointer list-none items-center gap-1 hover:text-fg"><ChevronRight size={14} class="transition-transform group-open:rotate-90" aria-hidden="true" />Connection details</summary>
          <div class="space-y-1 pb-1 pl-5">
            {#if detailLine(sel, st, isActive)}<p class="break-words" data-testid="mode-detail">{detailLine(sel, st, isActive)}</p>{/if}
            {#if radioLine(info)}<p class="break-words" data-testid="mode-radio">{radioLine(info)}</p>{/if}
            {#if isActive && st?.link}<p class="break-words font-mono text-[11px]" data-testid="link-stats" title={linkStatsTitle(st.link)}>{linkStatsText(st.link, app.node?.radio.netDropped)}</p>{/if}
            {#if st?.inbound}
              <p class={st.inbound.listening || !isActive ? '' : 'text-warn'} data-testid="inbound-status">{inboundText(st.inbound)}</p>
              {#if st.inbound.lastRefused}<p data-testid="inbound-refused">{refusedText(st.inbound.lastRefused)}</p>{/if}
            {/if}
          </div>
        </details>
      {/if}
    </div>

    {#if !info.configured}
      <p class="text-sm text-muted" data-testid="not-ready-line">This connection is not set up yet. <a class="text-accent underline hover:no-underline" href="#/connections?mode={encodeURIComponent(sel)}">Set it up</a>.</p>
    {:else if sel === 'echotest'}
      <div class="space-y-3" data-testid="echo-codec">
        <p class="text-[15px] leading-snug">{isActive ? 'Key the radio and talk, then unkey: the node plays your recording back.' : 'Start it, key the radio, talk and unkey: the node plays your recording back.'}</p>
        <div class="flex flex-wrap items-center gap-2">
          <label class="text-sm text-muted" for="echo-codec">Codec</label>
          <select id="echo-codec" class="input !min-h-11 !w-auto min-w-0 max-w-full" value={codec} disabled={codecBusy} onchange={setCodec}>
            {#each codecOptions as o (o.value)}<option value={o.value}>{o.label}</option>{/each}
          </select>
        </div>
        {#if ambeNote}<p class="text-xs text-warn" role="status" data-testid="echo-ambe-note">This codec needs the software AMBE vocoder. Until it is installed the playback is not coded. Install it in the <a class="underline hover:no-underline" href="#/connections?mode=dmr">DMR+ settings</a>.</p>{/if}
        {#if levels}
          <div class="grid grid-cols-2 gap-2" data-testid="echo-report">
            <div class="rounded bg-surface-2/70 px-3 py-2"><span class="block text-[11px] uppercase tracking-wide text-muted">Last peak</span><span class="font-mono text-lg font-semibold">{levels.peakDb.toFixed(1)} dB</span></div>
            <div class="rounded bg-surface-2/70 px-3 py-2"><span class="block text-[11px] uppercase tracking-wide text-muted">Last level</span><span class="font-mono text-lg font-semibold">{levels.rmsDb.toFixed(1)} dB</span></div>
            {#if levels.warnings?.length}<p class="col-span-2 text-xs text-warn">{levels.warnings.join(', ')}</p>{/if}
          </div>
        {/if}
      </div>
    {:else if hasTarget(info)}
      <!-- Find: the field (with the dial pad for numbers), the timeslot, the module, and Connect for what is typed. -->
      <form class="space-y-2" onsubmit={(e) => { e.preventDefault(); void connect(); }} data-testid="connect-form">
        {#if slotted}
          <div class="grid grid-cols-2 gap-1 rounded bg-surface-2/70 p-1" role="group" aria-label="Timeslot" title="The DMR timeslot to tune" data-testid="slot-toggle">
            {#each [1, 2] as n (n)}
              <button type="button" class="min-h-10 rounded-md text-sm font-semibold {slot === n ? 'bg-surface text-fg shadow ring-1 ring-line' : 'text-muted hover:text-fg'}" aria-pressed={slot === n} data-slot={n} disabled={busy} onclick={() => (tsel = n as 1 | 2)}>TS{n}</button>
            {/each}
          </div>
        {/if}
        <label class="sr-only" for="mtarget">{targetLabel(info)}</label>
        <div class="flex items-stretch gap-2">
          <div class="relative min-w-0 flex-1">
            <Search size={18} class="pointer-events-none absolute left-3 top-1/2 z-10 -translate-y-1/2 text-muted" aria-hidden="true" />
            {#if kind === 'nodes'}
              <NodePicker id="mtarget" bind:value={text} source={sel === 'echolink' ? 'echolink' : 'allstar'} testid="target-search" placeholder={targetPlaceholder(info)} onenter={() => connect()} onpick={pickNode} onpickecho={pickEcho} inputmode="text" inputClass="!min-h-12 !rounded !pl-10 !pr-12 !text-base" />
            {:else}
              <input id="mtarget" class="input !min-h-12 !rounded !pl-10 {canDial ? '!pr-12' : ''} !text-base" bind:value={text} autocomplete="off" inputmode="text" enterkeyhint="go" placeholder={kind === 'talkgroups' ? 'Talkgroup number or name' : targetPlaceholder(info)} data-testid="target-search" oninput={() => (pickedName = kind === 'talkgroups' ? tgName(tgs, text) : '')} />
            {/if}
            {#if canDial}
              <button type="button" class="absolute right-1 top-1/2 z-10 grid size-10 -translate-y-1/2 place-items-center rounded-md {dial ? 'bg-accent/15 text-accent' : 'text-muted hover:text-fg'}" aria-pressed={dial} aria-controls="dialpad" aria-label="Dial pad" title="Dial pad" data-testid="dial-toggle" onclick={() => (dial = !dial)}><Grid size={18} aria-hidden="true" /></button>
            {/if}
          </div>
          {#if sel === 'm17'}
            <select class="input !min-h-12 !w-auto !rounded" bind:value={module} disabled={busy} aria-label="Module" title="The module (room) of the reflector" data-testid="m17-module">
              {#each M17_MODULES as x (x)}<option value={x}>{x}</option>{/each}
            </select>
          {/if}
        </div>
        {#if dial && canDial}
          <div id="dialpad" class="grid grid-cols-3 gap-2 pt-1" role="group" aria-label="Dial pad" data-testid="dialpad">
            {#each ['1', '2', '3', '4', '5', '6', '7', '8', '9'] as k (k)}
              <button type="button" class="min-h-14 rounded-md bg-surface-2 font-mono text-2xl font-semibold active:bg-accent/20" onclick={() => press(k)}>{k}</button>
            {/each}
            <button type="button" class="min-h-14 rounded-md text-sm font-medium text-muted hover:text-fg" onclick={() => press('clear')}>Clear</button>
            <button type="button" class="min-h-14 rounded-md bg-surface-2 font-mono text-2xl font-semibold active:bg-accent/20" onclick={() => press('0')}>0</button>
            <button type="button" class="grid min-h-14 place-items-center rounded-md text-muted hover:text-fg" aria-label="Delete a digit" onclick={() => press('back')}><Delete size={22} aria-hidden="true" /></button>
          </div>
        {/if}
        {#if value}
          <button class="btn btn-primary min-h-12 w-full rounded text-base" disabled={busy} data-testid="connect-typed"><Plug size={16} aria-hidden="true" /><span class="truncate">Connect {isTG ? 'TG ' : ''}{value}{pickedName ? ` · ${pickedName}` : ''}{slotted ? ` · TS${slot}` : ''}</span></button>
        {/if}
        {#if kind === 'hosts' && hostLists[sel] && !hostLists[sel].items.length}
          <p class="text-xs text-warn" role="status" data-testid="hosts-empty">{emptyListNote(sel, sel.toUpperCase())}{' '}<a class="underline" href="#/settings/station/hostlists">Open it</a></p>
        {/if}
        <!-- The placeholder says what to type; only a note that connecting also switches the mode. -->
        {#if !value && !isActive}<p class="text-xs text-muted">Connecting makes {title} the active mode{hatSplit ? ` on ${tsName(hatSlot || 2)}` : ''}.</p>{/if}
      </form>

      {#if bmTrack && bmSt && !bmSt.keySet}
        <p class="text-xs text-muted" data-testid="bm-key-prompt">{BM_NO_KEY} <button type="button" class="text-accent underline hover:no-underline" onclick={() => { revealBmKey(); navigate('/connections?mode=bm'); }}>Set API key</button></p>
      {/if}
      {#if bmTrack && (bmShared.err || bmSt?.error)}<p class="text-xs {bmShared.err ? 'text-danger' : 'text-warn'}" role="status" data-testid="bm-error">{bmShared.err || bmSt?.error}</p>{/if}
      {#if tgifTrack && tgifSt && !tgifSt.tokenSet}<p class="text-xs text-muted" data-testid="tgif-token-prompt">{TGIF_NO_TOKEN}</p>{/if}
      {#if tgifTrack && (tgifShared.err || tgifSt?.error)}<p class="text-xs {tgifShared.err ? 'text-danger' : 'text-warn'}" role="status" data-testid="tgif-error">{tgifShared.err || tgifSt?.error}</p>{/if}
      {#if lockErr}<p class="break-words text-xs text-danger" role="alert" data-testid="lock-error">{lockErr}</p>{/if}

      {#if text.trim() && pool.length}
        <section aria-label="Search results" data-testid="search-results">
          {@render sectionHead('Search results')}
          {#if found.shown.length}
            <ul class="divide-y divide-line/60 rounded-md bg-surface-2/40">
              {#each found.shown as o (o.value)}{@render row(rowOf(itemTarget(o), o.name), 'results')}{/each}
            </ul>
            {#if found.total > found.shown.length}<p class="mt-1.5 text-center text-xs text-muted" data-testid="results-more">{found.total - found.shown.length} more — refine search</p>{/if}
          {:else}
            <p class="text-sm text-muted">Nothing matches “{text}”.{isTG && /^\d+$/.test(text.trim()) ? ' Connect still works with the number.' : ''}</p>
          {/if}
        </section>
      {/if}
    {/if}
  </div>
  {#if info.configured && sel !== 'echotest' && hasTarget(info)}
  <div class="min-w-0 space-y-5" data-testid="mode-lists">
    <!-- Always on: the statics (BrandMeister, TGIF with a token, DMR+). -->
    {#if withStatics && (groups.always.length || lockShown)}
      <section aria-label="Always on" data-testid="always-on">
        {#snippet tgifExtra()}
          {#if tgifTrack && tgifSt?.tokenSet}<button type="button" class="btn btn-sm border-transparent text-muted hover:text-fg" disabled={!tgifSt.loggedIn} data-testid="tgif-refresh" title={!tgifSt.loggedIn ? 'TGIF statics are read after login' : tgifSt.limit ? `Up to ${tgifSt.limit} statics` : ''} onclick={() => loadTGIF(true)}>Refresh</button>{/if}
        {/snippet}
        {@render sectionHead(`Always on${rowsSlot ? ` · TS${slot}` : ''}`, tgifExtra)}
        {#if groups.always.length}
          <ul class="divide-y divide-line/60 rounded-md bg-surface-2/40" aria-label="Static talkgroups">
            {#each groups.always as r (r.key)}{@render row(r, 'always')}{/each}
          </ul>
        {:else}
          <p class="text-sm text-muted" data-testid="always-empty">{known || !tgifTrack ? 'No static talkgroups. Make one always on from its ⋯ menu.' : 'TGIF statics not read yet.'}</p>
        {/if}
        {#if staticsWarn}<p class="mt-1 text-xs text-warn" role="status" data-testid="statics-analog-warning">{staticsWarn}</p>{/if}
        {#if isDMRPlus(sel) && lockShown}<p class="mt-1 text-xs text-muted">Changing a static logs in to the master again; the link drops for a few seconds.</p>{/if}
      </section>
    {/if}

    <!-- Favorites: large tiles; the tile connects, its ⋯ has the rest. -->
    <section aria-label="Favorites" data-testid="target-list">
      {#snippet favExtra()}
        <button class="btn btn-sm min-h-9 border-transparent text-muted hover:text-fg" data-testid="fav-add" onclick={() => { editing = null; dlg = true; }}><Plus size={14} aria-hidden="true" />Add</button>
      {/snippet}
      {@render sectionHead(`Favorites${rowsSlot ? ` · TS${slot}` : ''}`, favExtra)}
      {#if groups.favorites.length}
        <ul class="grid grid-cols-2 gap-2 sm:grid-cols-3" data-testid="favorites" aria-label="Favorite {pluralLabel(targetLabel(info)).toLowerCase()} for {title}">
          {#each groups.favorites as r (r.key)}
            {@const lk = rowLinked(r)}
            {@const nm = rowName(r)}
            <li class="relative" data-testid="tg-row" data-target={r.target} data-slot={r.slot || undefined} data-linked={!!lk} data-kind={r.kind} data-group="favorites">
              <button type="button" class="flex min-h-[4.5rem] w-full flex-col justify-center rounded-md px-3 py-2 pr-10 text-left transition-colors disabled:opacity-50 {lk ? 'bg-accent/15 ring-1 ring-accent' : 'bg-surface-2 hover:bg-surface-2/60'}" disabled={busy}
                data-testid={lk ? 'row-open' : 'row-connect'} aria-label="{lk ? 'Actions for' : `Connect ${title} to`} {rowTag(r)}{nm && nm !== r.target ? ` ${nm}` : ''}{rowsSlot ? ` on TS${r.slot}` : ''}" aria-current={lk ? 'true' : undefined} onclick={() => go(r)}>
                <span class="block truncate text-[15px] font-semibold {lk ? 'text-accent' : ''}">{nm && nm !== r.target ? nm : rowTag(r)}</span>
                <span class="mt-0.5 flex items-center gap-1.5 font-mono text-xs text-muted">{#if lk}<span class="size-1.5 rounded-full bg-accent" aria-hidden="true"></span>{/if}<span class="truncate">{nm && nm !== r.target ? rowTag(r) : ''}{lk ? `${nm && nm !== r.target ? ' · ' : ''}linked` : ''}</span>{#if r.fav?.pinned}<Pin size={11} class="shrink-0" aria-label="Pinned" />{/if}</span>
              </button>
              <button type="button" class="absolute right-0 top-0 grid h-full w-10 place-items-center rounded-r-md text-muted hover:text-fg" data-testid="row-more" aria-haspopup="dialog" aria-label="More for {rowTag(r)}{rowsSlot ? ` on TS${r.slot}` : ''}" onclick={() => openActions(r)}><Ellipsis size={18} aria-hidden="true" /></button>
            </li>
          {/each}
        </ul>
      {:else}
        <p class="text-sm text-muted" data-testid="list-empty">No favorites{rowsSlot ? ` on TS${slot}` : ''} yet. Tap ⋯ on a {targetLabel(info).toLowerCase()} below and pick Favorite.</p>
      {/if}
    </section>

    {#if recentRows.length}
      <section aria-label="Recent" data-testid="recent">
        {@render sectionHead('Recent')}
        <ul class="divide-y divide-line/60 rounded-md bg-surface-2/40">
          {#each recentRows as r (r.key)}{@render row(r, 'recent')}{/each}
        </ul>
      </section>
    {/if}

  </div>
  {/if}
  </section>
  {/if}
</div>

<!-- The action sheet of a row. -->
<Dialog bind:open={actOpen} title={act ? `${rowTag(act)}${rowName(act) && rowName(act) !== act.target ? ` · ${rowName(act)}` : ''}` : ''} sheet testid="row-actions">
  {#if act}
    {@const r = act}
    {@const lk = rowLinked(r)}
    {@const f = r.fav}
    {@const fi = f ? favs.findIndex((x) => x.id === f.id) : -1}
    {@const item = 'flex min-h-12 w-full items-center gap-3 rounded px-3 text-left text-[15px] hover:bg-surface-2 disabled:opacity-45 disabled:hover:bg-transparent'}
    <div class="-mx-2 -my-2 space-y-0.5" role="group" aria-label="Actions">
      {#if r.kind !== 'static'}
        {#if lk}
          <button type="button" class="{item} text-danger" disabled={busy} data-testid="act-disconnect" onclick={() => later(() => (views.length ? disconnectSlot(r.slot) : disconnect()))}><Unplug size={18} aria-hidden="true" />Disconnect</button>
        {:else if slotted && !hatSplit}
          {#each [1, 2] as n (n)}
            <button type="button" class={item} disabled={busy} data-testid="act-connect" data-slot={n} onclick={() => later(() => connect(r.target, rowName(r) !== r.target ? rowName(r) : '', n))}><Plug size={18} aria-hidden="true" />Connect on TS{n}</button>
          {/each}
        {:else}
          <button type="button" class={item} disabled={busy} data-testid="act-connect" onclick={() => later(() => connect(r.target, rowName(r) !== r.target ? rowName(r) : '', r.slot || undefined))}><Plug size={18} aria-hidden="true" />Connect{hatSplit && hatSlot ? ` on ${tsName(hatSlot)}` : ''}</button>
        {/if}
      {/if}
      <button type="button" class={item} disabled={busy} data-testid="act-favorite" onclick={() => later(() => toggleStar(r))}>{#if f}<StarOff size={18} aria-hidden="true" />Remove from favorites{:else}<Star size={18} aria-hidden="true" />Favorite{/if}</button>
      {#if f}
        <button type="button" class={item} data-testid="act-pin" onclick={() => later(() => pin(f))}><Pin size={18} aria-hidden="true" />{f.pinned ? 'Unpin' : 'Pin: show it on the dashboard for every mode'}</button>
        <button type="button" class={item} onclick={() => { actOpen = false; editing = f; dlg = true; }}><Pencil size={18} aria-hidden="true" />Edit name or group</button>
        <div class="grid grid-cols-2 gap-0.5">
          <button type="button" class={item} disabled={fi <= 0} onclick={() => later(() => move(f, -1))}><ArrowUp size={18} aria-hidden="true" />Earlier</button>
          <button type="button" class={item} disabled={fi === favs.length - 1} onclick={() => later(() => move(f, 1))}><ArrowDown size={18} aria-hidden="true" />Later</button>
        </div>
      {/if}
      {#if lockShown && r.tg}
        {@const off = lockOff(r)}
        <button type="button" class="{item} {r.kind === 'static' ? 'text-danger' : ''}" disabled={!!off} data-testid="row-lock" aria-describedby={off ? 'lock-why' : undefined} title={lockTip(r)} onclick={() => later(() => toggleLock(r))}>{#if r.kind === 'static'}<LockOpen size={18} aria-hidden="true" />Remove from always on{:else}<Lock size={18} aria-hidden="true" />Make always on (static){/if}{rowsSlot ? ` · TS${r.slot}` : ''}</button>
        {#if off}<p id="lock-why" class="px-3 pb-1 text-xs text-muted">{off}</p>{:else if isDMRPlus(sel)}<p class="px-3 pb-1 text-xs text-muted">{DMR_LOCK_TIP}.</p>{/if}
      {/if}
      {#if f}
        <button type="button" class="{item} text-danger" onclick={() => { actOpen = false; delFav = f; delOpen = true; }}><Trash size={18} aria-hidden="true" />Delete favorite</button>
      {/if}
    </div>
  {/if}
</Dialog>
<FavoriteDialog bind:open={dlg} fav={editing} initialMode={sel} initialTarget={value} />
<Confirm bind:open={delOpen} title="Remove favorite" message="Remove {delFav?.label || delFav?.target || ''} from the favorites?" confirmLabel="Remove" onconfirm={remove} />
<SlotPickDialog bind:open={pickOpen} mode={sel} options={pickOptions} onpick={(n) => pickThen?.(n)} />
