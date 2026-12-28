<script lang="ts">
  // The body of the Dashboard's tuner for one mode: only the tuning controls, flat (the tile shows the status): the connect row (search with lists, timeslot,
  // Connect), then one list of the mode's targets (favorites, plus the statics on BrandMeister, TGIF and DMR+) and Recent. A connect that went through calls
  // `onconnected` (the tuner closes).
  // `slot`: Split timeslots, the hat slot the tile is for (connect goes there without asking); Duplex, the TS toggle starts there.
  import { api } from '../lib/api';
  import { tick } from 'svelte';
  import { app, refreshFavorites, refreshModes } from '../lib/store.svelte';
  import { settings } from '../lib/settings.svelte';
  import { toast, toastError } from '../lib/toast.svelte';
  import {
    CONFIRM_MS, isDMRPlus, defaultFavName, defaultSlot, hasSlots, perSlotActive, slotViews, slotFor, favoritesInOrder, hasTarget, linkedTargets, reflectorPick, hasModule, modeTitle,
    needsVocoder, pendingOutcome, pickerKind, recentTargets, M17_MODULES, DSTAR_MODULES, sortModes, targetBody, targetPlaceholder, targetValue,
    isAnalogRadio, targetLabel, targetTag,
  } from '../lib/modes';
  import { hostSlot, isSplit, slotChoice, stopSlot, tsName, type SlotNumber, type SlotOption } from '../lib/hatsplit';
  import SlotPickDialog from './SlotPickDialog.svelte';
  import { bmKey, revealBmKey } from '../lib/bmkey.svelte';
  import { openModeSettings } from '../lib/modesettings.svelte';
  import EchoCodec from './EchoCodec.svelte';
  import { bmShared, loadBM, setBM, trackBM } from '../lib/bmstate.svelte';
  import { tgifShared, loadTGIF, setTGIF } from '../lib/tgifstate.svelte';
  import { favStatusDot } from '../lib/dashboard';
  import { dmrDuplex, dmrStaticAvailable } from '../lib/dmr';
  import { bmDetailKey, parseGroup, slotsOf, wrongSlotText } from '../lib/bm';
  import { BM_NO_KEY, DMR_LOCK_TIP, TGIF_NO_TOKEN, tgifLockOff, emptyListText, hasStatics, rowIsTarget, linkedRows, lockLabel, mergeRows, modeStatics, pluralLabel, rowAction, rowBadge, rowsSlotted, splitBySlot, staticsAnalogWarning, staticsKnown } from '../lib/tglist';
  import type { ListRow } from '../lib/tglist';
  import { tuneBar } from '../lib/tunebar.svelte';
  import CallerButton from './CallerButton.svelte';
  import VocoderBanner from './VocoderBanner.svelte';
  import { trackVocoder, vocoder } from '../lib/vocoder.svelte';
  import type { Pending } from '../lib/modes';
  import { keyTarget, moveAnnouncement, moveItem, replaceInPlace, shifts, sameOrder, targetIndex, type Box } from '../lib/reorder';
  import type { BMState, EchoStation, Favorite, HostItem, HostList, NodeInfo, Target } from '../lib/types';
  import FavoriteDialog from './FavoriteDialog.svelte';
  import Confirm from './Confirm.svelte';
  import NodePicker from './NodePicker.svelte';
  import { dstarName, emptyListNote, hostLabel, hostListModes, tgLabel, tgName, tgSearch } from '../lib/hostlists';
  import { loadTGList, tgItems } from '../lib/tglists.svelte';
  import { ipsc3Lists, loadIPSC3 } from '../lib/ipsc3.svelte';
  import { ipsc3Items, ipsc3Label, ipsc3Note, ipsc3Server, ipsc3Statics, ipsc3TagOf } from '../lib/ipsc3';
  import GripVertical from '@lucide/svelte/icons/grip-vertical';
  import Plug from '@lucide/svelte/icons/plug';
  import Unplug from '@lucide/svelte/icons/unplug';
  import Lock from '@lucide/svelte/icons/lock';
  import LockOpen from '@lucide/svelte/icons/lock-open';
  import Ellipsis from '@lucide/svelte/icons/ellipsis';
  import Menu from './Menu.svelte';
  import Star from '@lucide/svelte/icons/star';
  import Pencil from '@lucide/svelte/icons/pencil';
  import Pin from '@lucide/svelte/icons/pin';
  import Trash2 from '@lucide/svelte/icons/trash-2';
  import Search from '@lucide/svelte/icons/search';
  import Plus from '@lucide/svelte/icons/plus';


  let { mode, slot: hatSlot = 0, tsel = $bindable(null), onconnected }: { mode: string; slot?: 0 | 1 | 2; /** The timeslot picked on the TS1/TS2 switch in the tuner's heading (null: the default); it picks the rows listed and the slot Connect uses. */ tsel?: 1 | 2 | null; /** A connect went through (the tuner closes). */ onconnected?: () => void } = $props();

  const list = $derived(sortModes(app.modes));
  const active = $derived(app.node?.active ?? '');
  // Split timeslots: a mode on either slot is active (`active` mirrors TS2 only), and "on TS1" / "on TS2" says where.
  const hatSplit = $derived(isSplit(app.node));
  const onHat = (name: string) => (hatSplit ? hostSlot(app.node, name) > 0 : !!name && name === active);
  const sel = $derived(mode);
  const info = $derived(list.find((m) => m.name === sel));
  const isActive = $derived(!!sel && onHat(sel));
  const st = $derived(isActive && !hatSplit ? app.node?.mode : info?.status);
  const selSlot = $derived(hostSlot(app.node, sel));
  // Split: stopping needs the slot the mode is on; on neither there is nothing to stop.
  const stopOn = $derived(hatSplit ? stopSlot(app.node, sel, info?.onSlot) : 0);
  const canStop = $derived(!hatSplit || stopOn !== 0);
  const linked = $derived(isActive && (st?.state === 'connected' || st?.state === 'connecting') && !!st?.target);
  // A DMR+ connection whose master is an IPSC3 server: its talkgroups name the picker and its call channel is the static (see lib/ipsc3.ts).
  $effect(() => { if (isDMRPlus(sel)) loadIPSC3(); });
  const ipsc3 = $derived(isDMRPlus(sel) ? ipsc3Server(ipsc3Lists.servers, info?.settings?.values?.address, info?.settings?.values?.server) : undefined);
  const kind = $derived(ipsc3?.talkgroups?.length ? 'talkgroups' : pickerKind(info));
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
  let text = $state(''), module = $state('C'), dgid = $state<number | null>(null), pickedName = $state('');
  $effect(() => { void sel; text = ''; dgid = null; pickedName = ''; tsel = null; lockErr = ''; });
  // The timeslot of a mode that runs on both slots: the choice on the TS1/TS2 switch, else the slot last used on the mode (TS2 at first).
  // The TS1/TS2 switch (in the tuner's heading) shows where the rows have a slot (rowsSlot), not in Split: there the tile fixes the timeslot (the title says "Connect TS2").
  const slot = $derived(tsel ?? (!hatSplit && hatSlot ? hatSlot : defaultSlot(info)));
  const value = $derived(targetValue(sel, text, module, dgid));
  let hostLists = $state<Record<string, HostList>>({});
  const tried = new Set<string>();
  $effect(() => {
    const m = sel;
    if (kind !== 'hosts' || tried.has(m)) return;
    tried.add(m);
    // D-Star's reflectors come from three lists (DPlus, DExtra and DCS); a list that fails counts as empty, so the others still fill the picker.
    Promise.all(hostListModes(m).map((l) => api.hostLists(l).then((h) => h.items ?? []).catch(() => [] as HostItem[])))
      .then((parts) => { hostLists[m] = { mode: m, items: parts.flat(), etag: '' }; });
  });
  const hosts = $derived(hostLists[sel]?.items ?? []);
  // BrandMeister and TGIF: the talkgroup list names the numbers; a bare number is accepted without it.
  const tgs = $derived(ipsc3?.talkgroups?.length ? ipsc3Items(ipsc3) : kind === 'talkgroups' ? tgItems(sel) : []);
  $effect(() => { if (kind === 'talkgroups') loadTGList(sel); });
  $effect(() => { if (kind === 'talkgroups') pickedName = tgName(tgs, text); });
  $effect(() => { if (sel === 'dstar') pickedName = dstarName(hosts, text); }); // typed or picked: the name always belongs to the reflector in the box
  function pickHost(o: HostItem) {
    pickedName = o.name;
    const s = reflectorPick(sel, o.value, module);
    if (s) { text = s.reflector; module = s.module; }
  }
  function pickTG(o: HostItem) { pickedName = o.name; }
  function pickNode(i: NodeInfo) { pickedName = i.callsign || ''; }
  function pickEcho(e: EchoStation) { pickedName = e.location || ''; }
  /** A warning toast when an AMBE mode was just selected and the vocoder is missing or installing. */
  function noVoiceWarning() { if (needsVocoder(info, voc, preset, app.node?.vocoder)) toast('Connected, but no voice without a vocoder: see Settings, Vocoders.', 'info', 7000); }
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
    if (!t) { toast(sel === 'm17' ? 'Enter a reflector such as M17-XXX' : sel === 'dstar' ? 'Enter a reflector such as REF001' : 'Enter a target', 'error'); return; }
    if (dgid !== null && t === value && !(Number.isInteger(dgid) && dgid >= 1 && dgid <= 99)) { toast('The DG-ID is a number from 1 to 99', 'error'); return; }
    if (hatSplit) return inSlot((n) => run(async () => { await api.select(sel, targetBody(t, { ...(name ? { name } : {}), slot: n })); text = ''; dgid = null; noVoiceWarning(); }, `${title}: connecting to ${t} on ${tsName(n)}`, sel).then(done));
    const s = slotFor(info, sl); // a single-slot connection sends none
    return run(async () => { await api.select(sel, targetBody(t, { ...(name ? { name } : {}), ...(s ? { slot: s } : {}) })); text = ''; dgid = null; noVoiceWarning(); }, `${title}: connecting to ${t}${s ? ` on TS${s}` : ''}`, sel).then(done);
  };
  const stop = () => (canStop ? run(() => api.select('', hatSplit ? { slot: stopOn } : undefined), hatSplit ? `${tsName(stopOn)} stopped` : `${title} stopped`, '') : undefined);
  // A disconnect can come back with a notice (BrandMeister would not remove a static talkgroup); the disconnect itself went through.
  async function disconnectCall(slot?: number) {
    const r = await api.disconnect(slot);
    if (r.notice) toast(r.notice, 'error', 9000);
    if (bmTrack) void loadBM();
  }
  const disconnect = () => run(() => disconnectCall(hatSplit ? selSlot : undefined), 'Disconnected');
  const disconnectSlot = (n: number) => run(() => disconnectCall(n), `Disconnected TS${n}`);

  const recent = $derived(recentTargets(app.heard, app.nowcalling?.recent ?? [], sel).filter((t) => !app.favorites.some((f) => f.mode === sel && f.target === t)));
  // While a drop is being saved, `order` holds the new id order so the rows do not snap back; it is cleared when the favorites are reloaded.
  let order = $state<number[] | null>(null);
  const favs = $derived.by(() => {
    const l = favoritesInOrder(app.favorites, sel);
    if (!order) return l;
    const o = order;
    return [...l].sort((a, b) => o.indexOf(a.id) - o.indexOf(b.id));
  });

  // ---- The one list of the mode: its favorites and, on BrandMeister (Homebrew) and DMR+, its static talkgroups. The star saves a favorite, the lock makes a
  // talkgroup static (BrandMeister's API with a key; DMR+ saves it in the settings and logs in again). The statics come from BrandMeister's profile (the
  // state is shared, read once and on returning to the tab) or from the mode list (DMR+).
  const listTitle = $derived(pluralLabel(targetLabel(info)));
  const isTG = $derived(targetTag(info) === 'TG');
  const bmTrack = $derived(sel === 'bm' && info?.connection === 'homebrew');
  let seenKey = -1;
  $effect(() => {
    if (!bmTrack) return;
    const v = bmKey.version; // the key was saved or removed in the settings: read the state again
    const fresh = seenKey >= 0 && v !== seenKey;
    seenKey = v;
    return trackBM(fresh);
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
  const statics = $derived(ipsc3 ? ipsc3Statics(ipsc3, dmrDuplex(info)) : modeStatics(info, bmSt, tgifSt));
  const known = $derived(staticsKnown(info, bmSt, tgifSt));
  // In Split a mode logs in as a simplex hotspot on its tile's timeslot: its statics all come down there, so the rows carry no slot.
  const rowsSlot = $derived(!hatSplit && rowsSlotted(info));
  const singleSlot = $derived(isDMRPlus(sel) ? 2 : sel === 'tgif' ? (info?.slots?.[0] ?? 2) : bmSt?.duplex ? (info?.slots?.[0] ?? 2) : (bmSt?.simplexSlot ?? 0));
  const lockShown = $derived(sel === 'bm' ? bmTrack : sel === 'tgif' ? !!tgifSt?.tokenSet : dmrStaticAvailable(info) && !ipsc3);
  const linkedNow = $derived(isActive && (st?.state === 'connected' || st?.state === 'connecting') ? linkedTargets(st).filter((t) => !t.incoming && !t.app && !t.private) : []);
  const draftOk = $derived(!!value && (isTG || sel === 'beacon' ? /^\d+$/.test(value) : !!pickedName || kind !== 'nodes'));
  const rows = $derived(mergeRows(favs, statics, { slotted: rowsSlot, singleSlot, m17: hasModule(sel), staticOrder: settings.staticOrder?.[sel], tgOrder: withStatics }, [
    ...linkedNow.map((t) => ({ target: t.id, slot: t.slot, ...(t.name && t.name !== t.id ? { name: t.name } : {}) })),
    ...(draftOk ? [{ target: value, slot, name: pickedName, draft: true }] : []),
  ]));
  // Where the rows have a slot, the list shows one timeslot at a time: the one on the TS1/TS2 switch in the tuner's heading (the draft row is not counted there).
  const split = $derived(splitBySlot(rows));
  const shown = $derived(rowsSlot ? (slot === 1 ? split.ts1 : split.ts2) : rows);
  /** The linked target each row is: one row per link, so a link never has two Disconnect buttons. */
  const linkMap = $derived(linkedRows(rows, linkedNow, { slotted: rowsSlot, m17: hasModule(sel) }));
  const linkKeys = $derived(new Map([...linkMap].map(([r, t]) => [r.key, t] as const)));
  const rowLinked = (r: ListRow): Target | undefined => linkMap.get(r) ?? linkKeys.get(r.key);
  $effect(() => {
    tuneBar.shown = rowsSlot; tuneBar.slot = slot === 1 ? 1 : 2; tuneBar.busy = busy;
  });
  $effect(() => () => { tuneBar.shown = false; });
  /** The mode runs on our node (active, on a Split slot or in the background): only then are its statics connected. */
  const bgSt = $derived(isActive ? undefined : app.node?.background?.find((b) => b.mode === sel));
  const modeRuns = $derived(isActive || !!bgSt);
  /** A background mode's tuned target(s), for the dots only (its rows keep their Connect buttons: a tap switches to the mode). */
  const bgLinked = $derived(bgSt ? (bgSt.slots?.length ? bgSt.slots.flatMap((x) => (x.target ? [{ id: x.target.id, slot: x.slot }] : [])) : bgSt.target ? [{ id: bgSt.target.id, slot: 0 }] : []) : []);
  const bgLinks = (r: ListRow): boolean => bgLinked.some((t) => rowIsTarget(r.target, t.id, hasModule(sel)) && (!rowsSlot || !t.slot || t.slot === r.slot));
  /** The dot of a favorite row, by our own node: green when linked or a static of the running mode, red while a network call comes through our node on it (the tuned target's, or the static's own talkgroup). */
  const rowDot = (r: ListRow, lk: Target | undefined) => {
    const ds = bgSt ?? st;
    const on = !!lk || bgLinks(r);
    const t = rowsSlot ? (ds?.slots?.find((x) => x.slot === r.slot)?.talker ?? (ds?.talker && (!ds.talker.slot || ds.talker.slot === r.slot) ? ds.talker : undefined)) : (ds?.talker ?? ds?.slots?.find((x) => x.talker)?.talker);
    const call = !!t && !t.via && (t.target ? rowIsTarget(r.target, t.target, hasModule(sel)) : on);
    return favStatusDot(on || (modeRuns && r.kind === 'static'), call);
  };
  const rowTag = (r: ListRow) => (isTG ? `TG ${r.target}` : r.target);
  const rowName = (r: ListRow) => (r.fav?.label && r.fav.label !== r.fav.target ? r.fav.label : r.name || (kind === 'talkgroups' ? tgName(tgs, r.target) : ''));
  /** The name of a row as shown: an IPSC3 talkgroup also says "call channel" or "listen only". */
  const rowShown = (r: ListRow) => { const n = rowName(r), tag = ipsc3 ? ipsc3TagOf(ipsc3, r.target) : ''; return tag ? (n ? `${n} (${tag})` : tag) : n; };
  const rowDetail = (r: ListRow) => (rowsSlot ? views.find((v) => v.slot === r.slot)?.linked?.detail : st?.detail);
  /** Why BrandMeister does not send the static of a row (it is on a slot the login type does not use), or ''. */
  const rowWrong = (r: ListRow) => (sel === 'bm' && r.kind === 'static' ? wrongSlotText(bmSt, bmSt?.subscriptions.find((s) => s.kind === 'static' && s.talkgroup === r.tg && s.slot === r.apiSlot)) : '');
  const rowBadgeText = (r: ListRow) => rowBadge(r.kind, { statics: withStatics && known, linked: !!rowLinked(r), bm: sel === 'bm', tgif: sel === 'tgif', detail: rowDetail(r), state: st?.state, receiveOnly: !!st?.receiveOnly });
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
    const on = r.kind === 'static', at = rowsSlot ? ` on ${r.slot === 1 || r.slot === 2 ? `TS${r.slot}` : 'the simplex slot'}` : '';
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
  // Drag to re-order: each movable row has a handle (Pointer Events, or the arrow keys on the focused handle): on a mode with statics a talkgroup row (static or
  // favorite talkgroup, one shared order), else a favorite row of its own. The drop place comes from the measured boxes of the movable rows of that table
  // (lib/reorder.ts). A drop or key move saves at once.
  interface Drag { tid: string; kind: DragKind; ids: number[]; ul: HTMLElement; from: number; to: number; dx: number; dy: number; boxes: Box[]; sx: number; sy: number; scroll: number }
  /** What a handle moves: a favorite (ids are favorite ids) or a talkgroup row, static or favorite (ids are TG numbers), of one timeslot's table. */
  type DragKind = 'fav' | 'tg';
  let drag = $state<Drag | null>(null);
  let dragAnnounce = $state('');
  let orderSaving = false;
  const favName = (f: Favorite) => f.label || f.target;
  const dragName = (kind: DragKind, id: number) => {
    if (kind === 'fav') return favName(favs.find((f) => f.id === id)!);
    const f = favs.find((x) => x.target.trim() === String(id));
    return f?.label && f.label !== f.target ? f.label : `TG ${id}`;
  };
  function measureRows(ul: HTMLElement, kind: DragKind): Box[] {
    return [...ul.querySelectorAll<HTMLElement>(`:scope > li[data-movable="${kind}"]`)].map((c) => ({ x: c.offsetLeft, y: c.offsetTop, w: c.offsetWidth, h: c.offsetHeight }));
  }
  async function saveOrder(oldIds: number[], newIds: number[]) {
    if (orderSaving || busy || sameOrder(oldIds, newIds)) return;
    orderSaving = true;
    order = replaceInPlace(favs.map((f) => f.id), oldIds, newIds);
    try { await api.reorder(sel, order); } catch (e) { toastError(e); }
    try { await refreshFavorites(); } catch { /* the next refresh shows the truth */ }
    order = null; orderSaving = false;
  }
  // A talkgroup drop saves the mode's whole order: the moved slot's talkgroups in their new order, then the rest of the previous order (the other slot's talkgroups, ...).
  // The settings store takes it at once and rolls back when the save fails.
  async function saveTgOrder(oldIds: number[], newIds: number[]) {
    if (orderSaving || busy || sameOrder(oldIds, newIds)) return;
    orderSaving = true;
    const mode = sel, prevAll = settings.staticOrder;
    const prevEff = [...new Set(rows.filter((r) => r.tgOrderable).map((r) => r.tg))];
    const next = [...newIds, ...prevEff.filter((t) => !newIds.includes(t))];
    settings.staticOrder = { ...prevAll, [mode]: next };
    try {
      const s = await api.setStaticOrder(mode, next);
      settings.staticOrder = s.staticOrder ?? {};
    } catch (e) { settings.staticOrder = prevAll; toastError(e); }
    orderSaving = false;
  }
  const saveMove = (kind: DragKind, oldIds: number[], newIds: number[]) => (kind === 'tg' ? saveTgOrder(oldIds, newIds) : saveOrder(oldIds, newIds));
  function dragDown(e: PointerEvent, tid: string, kind: DragKind, ids: number[], i: number) {
    if (drag || busy || orderSaving || (e.pointerType === 'mouse' && e.button !== 0)) return;
    const el = e.currentTarget as HTMLElement, ul = el.closest('ul');
    if (!ul) return;
    const boxes = measureRows(ul, kind);
    if (boxes.length !== ids.length) return;
    e.preventDefault();
    el.setPointerCapture(e.pointerId);
    drag = { tid, kind, ids, ul, from: i, to: i, dx: 0, dy: 0, boxes, sx: e.clientX, sy: e.clientY, scroll: window.scrollY };
    dragAnnounce = `Picked up ${dragName(kind, ids[i])}`;
  }
  function dragMove(e: PointerEvent) {
    const d = drag;
    if (!d) return;
    const r = d.ul.getBoundingClientRect();
    const to = targetIndex({ x: e.clientX - r.left - d.ul.clientLeft, y: e.clientY - r.top - d.ul.clientTop }, d.boxes);
    drag = { ...d, to: to < 0 ? d.from : to, dx: e.clientX - d.sx, dy: e.clientY - d.sy + (window.scrollY - d.scroll) };
    if (e.clientY < 60) window.scrollBy(0, -14);
    else if (e.clientY > window.innerHeight - 60) window.scrollBy(0, 14);
  }
  function dragUp(e: PointerEvent) {
    const d = drag;
    if (!d) return;
    drag = null;
    const el = e.currentTarget as HTMLElement;
    if (el.hasPointerCapture(e.pointerId)) el.releasePointerCapture(e.pointerId);
    const nm = dragName(d.kind, d.ids[d.from]);
    dragAnnounce = d.to !== d.from ? `${moveAnnouncement(nm, d.to, d.ids.length)}, saved` : `${nm} dropped, position ${d.from + 1} of ${d.ids.length}`;
    void saveMove(d.kind, d.ids, moveItem(d.ids, d.from, d.to));
  }
  function dragCancel() { if (drag) { dragAnnounce = 'Move cancelled'; drag = null; } }
  async function dragKey(e: KeyboardEvent, kind: DragKind, ids: number[], i: number) {
    if (e.key === 'Escape' && drag) { e.preventDefault(); dragCancel(); return; }
    if (!e.key.startsWith('Arrow')) return;
    e.preventDefault();
    const j = keyTarget(e.key, i, ids.length);
    if (j === null || drag) return;
    const id = ids[i], nm = dragName(kind, id);
    dragAnnounce = moveAnnouncement(nm, j, ids.length);
    const ul = (e.currentTarget as HTMLElement).closest('ul');
    await saveMove(kind, ids, moveItem(ids, i, j));
    await tick();
    ul?.querySelector<HTMLElement>(`[data-${kind === 'tg' ? 'tg' : 'fav-id'}="${id}"] [data-testid="row-handle"]`)?.focus();
  }
  const dragShifts = $derived(drag ? shifts(drag.boxes, drag.from, drag.to) : []);
  function dragStyle(d: Drag | null, tid: string, i: number): string {
    if (!d || d.tid !== tid) return '';
    if (i === d.from) return `transform: translate(${d.dx}px, ${d.dy}px) scale(1.03); transition: none;`;
    const s = dragShifts[i];
    return s && (s.dx || s.dy) ? `transform: translate(${s.dx}px, ${s.dy}px); transition: transform 150ms ease;` : 'transition: transform 150ms ease;';
  }
  $effect(() => { void sel; drag = null; order = null; });
  async function remove() {
    const f = delFav; if (!f) return;
    try { await api.deleteFavorite(f.id); await refreshFavorites(); toast('Favorite removed'); } catch (e) { toastError(e); }
  }
  $effect(() => { if (!app.modes.length) refreshModes().catch(() => {}); });

  const voc = $derived(vocoder.status);
  const preset = $derived(app.node?.radio.preset);
  const analog = $derived(isAnalogRadio(app.node?.radio));
  const staticsWarn = $derived(staticsAnalogWarning(info, bmSt, analog));

  // The software AMBE vocoder: an install is a helper job; the shared store polls until it ends.
  $effect(() => trackVocoder());

  // A mode that holds a talkgroup per slot: one row per linked slot (TS1, TS2), each with its own Disconnect, detail and talker.
  // While the mode is active, both slots always have a row: linked, or not connected with the slot's remembered talkgroup.
  // Split timeslots: the mode runs on one slot only, so no per-slot rows.
  const views = $derived(isActive && !hatSplit && sel !== 'echotest' && perSlotActive(info, st) ? slotViews(info, st) : []);

  const BADGE = { static: 'border-accent text-accent' } as const;
</script>

<div class="space-y-3">
  {#if outcome === 'unconfirmed' && pending}
    <p class="flex flex-wrap items-center gap-2 text-sm text-warn" role="status" data-testid="not-confirmed">Not confirmed: the node still reports {active ? modeTitle(active, app.modes) : 'no mode'}, not {pending.mode ? modeTitle(pending.mode, app.modes) : 'idle'}.
      <button type="button" class="text-xs underline hover:no-underline" onclick={() => { pending = null; }}>Dismiss</button></p>
  {/if}
  {#if info}
    <VocoderBanner />
    <section class="space-y-3" aria-label="{title} controls" data-testid="mode-panel" data-mode={sel}>
        {#if sel === 'echotest'}<EchoCodec />{/if}

        {#if !info.configured}
          <p class="text-sm text-muted" data-testid="not-ready-line">This mode is not ready. <button type="button" class="text-accent underline hover:no-underline" onclick={() => openModeSettings(sel)}>Open its settings</button>.</p>
        {:else}

          <!-- The picker card: where a target is chosen. -->
          {#if hasTarget(info)}
            <div data-testid="connect-card">
              <form class="space-y-1" onsubmit={(e) => { e.preventDefault(); void connect(); }} data-testid="connect-form">
                <label class="sr-only" for="mtarget">{targetLabel(info)}</label>
                <div class="flex flex-wrap items-stretch gap-1.5 md:flex-nowrap">
                  <div class="relative min-w-0 flex-1 basis-full md:basis-0">
                    <Search size={16} class="pointer-events-none absolute left-2.5 top-1/2 z-10 -translate-y-1/2 text-muted" aria-hidden="true" />
                    {#if kind === 'nodes'}
                      <NodePicker id="mtarget" bind:value={text} source={sel === 'echolink' ? 'echolink' : 'allstar'} testid="target-search" placeholder={targetPlaceholder(info)} onenter={() => connect()} onpick={pickNode} onpickecho={pickEcho} inputmode="text" inputClass="!min-h-11 !pl-9" />
                    {:else if kind === 'hosts'}
                      <NodePicker id="mtarget" bind:value={text} options={hosts} placeholder={targetPlaceholder(info)} label={(o) => hostLabel(sel, o)} onpickoption={pickHost} onenter={() => connect()} inputmode="text" inputClass="!min-h-11 !pl-9" />
                    {:else if kind === 'talkgroups'}
                      <NodePicker id="mtarget" bind:value={text} options={tgs} search={(q) => tgSearch(tgs, q)} placeholder={targetPlaceholder(info)} label={ipsc3 ? ipsc3Label : tgLabel} onpickoption={pickTG} onenter={() => connect()} testid="tg-search" inputmode="text" inputClass="!min-h-11 !pl-9" />
                    {:else}
                      <input id="mtarget" class="input font-mono !min-h-11 !pl-9" bind:value={text} autocomplete="off" inputmode="text" placeholder={targetPlaceholder(info)} />
                    {/if}
                  </div>
                  {#if hasModule(sel)}
                    <select class="input !min-h-11 !w-auto" bind:value={module} disabled={busy} aria-label="Module" title="The module (room) of the reflector" data-testid="{sel}-module">
                      {#each (sel === 'dstar' ? DSTAR_MODULES : M17_MODULES) as x (x)}<option value={x}>Module {x}</option>{/each}
                    </select>
                  {:else if sel === 'ysf'}
                    <input type="number" min="1" max="99" step="1" class="input !min-h-11 !w-24" bind:value={dgid} disabled={busy} aria-label="DG-ID" placeholder="DG-ID" title="The room on a reflector that has several (1 to 99). Leave it empty for any other reflector." data-testid="ysf-dgid" />
                  {/if}
                  <button class="btn btn-primary !min-h-11 grow sm:grow-0" disabled={busy || !value}><Plug size={14} aria-hidden="true" />Connect</button>
                </div>
                {#if kind === 'hosts' && hostLists[sel] && !hostLists[sel].items.length}
                  <p class="text-xs text-warn" role="status" data-testid="hosts-empty">{emptyListNote(sel, title)}{' '}<a class="underline" href="#/settings/station/hostlists">Open it</a></p>
                {/if}
                {#if info.targetHelp}<p class="text-xs text-muted">{info.targetHelp}{#if !isActive}{' '}Connecting makes {title} the active mode.{/if}</p>{/if}
              </form>
            </div>
          {/if}

          {#snippet rowTable(list: ListRow[], tid: string, lbl: string)}
                          {@const mids = list.filter((x) => x.movable && x.fav).map((x) => x.fav!.id)}
                          {@const sids = list.filter((x) => x.tgMovable).map((x) => x.tg)}
                          <ul class="relative divide-y divide-line rounded-md border border-line" data-testid={tid} aria-label={lbl}>
                            {#each list as r (r.key)}
                              {@const dk = r.tgMovable ? 'tg' : r.movable && r.fav ? 'fav' : ''}
                              {@const dids = dk === 'tg' ? sids : mids}
                              {@const mi = dk === 'tg' ? sids.indexOf(r.tg) : dk ? mids.indexOf(r.fav!.id) : -1}
                              {@const lk = rowLinked(r)}
                              {@const badge = rowBadgeText(r)}
                              {@const nm = rowName(r)}
                              {@const shownName = rowShown(r)}
                              {@const f = r.fav}
                              {@const lockWhy = lockShown && r.tg ? lockOff(r) : ''}
                              {@const menuOff = f ? false : !(lockShown && r.tg && !lockWhy) && busy}
                              {@const act = rowAction({ kind: r.kind, linked: !!lk })}
                              <li class="flex flex-wrap items-center gap-x-2 gap-y-1 px-3 py-2 [&>span.badge]:shrink-0 {mi >= 0 && drag?.tid === tid && drag.from === mi ? 'relative z-20 select-none bg-surface shadow-lg ring-2 ring-accent' : ''}" style={mi >= 0 ? dragStyle(drag, tid, mi) : ''} data-movable={mi >= 0 ? dk : undefined} data-fav-id={mi >= 0 && dk === 'fav' ? r.fav?.id : undefined} data-tg={mi >= 0 && dk === 'tg' ? r.tg : undefined} data-testid="tg-row" data-target={r.target} data-slot={r.slot || undefined} data-linked={!!lk} data-kind={r.kind}>
                                {#if mids.length >= 2 || sids.length >= 2}
                                  {#if mi >= 0}
                                    <button type="button" data-testid="row-handle" class="-ml-2 flex min-h-10 w-9 shrink-0 cursor-grab touch-none items-center justify-center rounded text-muted hover:text-fg {drag?.tid === tid && drag.from === mi ? '!cursor-grabbing' : ''}"
                                      aria-label="Move {dragName(dk as DragKind, dk === 'tg' ? r.tg : r.fav!.id)}, position {mi + 1} of {dids.length}. Drag, or use the arrow keys." title="Drag to move"
                                      onclick={(e) => e.stopPropagation()} onpointerdown={(e) => dragDown(e, tid, dk as DragKind, dids, mi)} onpointermove={dragMove} onpointerup={dragUp} onpointercancel={dragCancel} onlostpointercapture={dragCancel} onkeydown={(e) => dragKey(e, dk as DragKind, dids, mi)}>
                                      <GripVertical size={16} aria-hidden="true" /></button>
                                  {:else}<span class="-ml-2 w-9 shrink-0" aria-hidden="true"></span>{/if}
                                {/if}
                                {#if r.fav}{@const sd = rowDot(r, lk)}<span class="size-2 shrink-0 rounded-full {sd.cls}" title={sd.label} role="img" aria-label={sd.label} data-testid="fav-dot"></span>{:else}<span class="size-2 shrink-0" aria-hidden="true"></span>{/if}
                                <span class="shrink-0 font-mono text-sm">{r.target}</span>
                                <span class="min-w-0 flex-1 basis-0 truncate text-xs text-muted" title={shownName !== r.target ? shownName : undefined} data-testid="row-name">{shownName !== r.target ? shownName : ''}</span>
                                {#if f?.pinned}<Pin size={12} class="shrink-0 sm:hidden fill-accent text-accent" role="img" aria-label="Pinned to the dashboard" data-testid="row-pinned" />{/if}
                                {#if badge}<span class="badge {r.kind === 'static' ? BADGE.static : badge === 'Listen only' ? 'border-warn text-warn' : lk ? 'text-ok' : ''}" data-testid="row-badge" title={badge === 'Listen only' ? 'The reflector lets this node listen only: push-to-talk is refused' : undefined}>{badge}</span>{/if}
                                {#if rowWrong(r)}<span class="badge border-warn text-warn" data-testid="row-wrong-slot" title={rowWrong(r)}>Not delivered</span><span class="w-full text-xs text-warn" data-testid="row-wrong-slot-note">{rowWrong(r)}</span>{/if}
                                <!-- On a phone the row actions live in one menu, so the name keeps the room; from sm up they are icons. Connect / Disconnect stays visible. -->
                                <div class="ml-auto flex max-w-full flex-wrap items-center justify-end gap-1 [&>*]:shrink-0">
                                <span class="sm:hidden">
                                <Menu label="More for {rowTag(r)}{rowsSlot ? ` on TS${r.slot}` : ''}" btnClass="btn btn-icon min-h-10 min-w-10" align="right" disabled={menuOff} testid="row-more">
                                  {#snippet trigger()}<Ellipsis size={14} aria-hidden="true" />{/snippet}
                                  {#snippet items(close)}
                                    <div class="grid">
                                    {#if lockShown && r.tg}
                                      <!-- svelte-ignore a11y_role_supports_aria_props -->
                                      <button type="button" role="menuitem" class="btn h-auto whitespace-nowrap flex-col items-start justify-start border-transparent py-1.5 text-left disabled:opacity-60" disabled={!!lockWhy} aria-pressed={r.kind === 'static'} data-testid="row-lock" onclick={() => { close(); toggleLock(r); }}>
                                        <span class="flex items-center gap-2">{#if r.kind !== 'dynamic'}<LockOpen size={14} aria-hidden="true" />{:else}<Lock size={14} aria-hidden="true" />{/if}{r.kind !== 'dynamic' ? 'Make dynamic' : `Make static${rowsSlot ? ` on TS${r.slot}` : ''}`}</span>
                                        {#if lockWhy}<span class="whitespace-normal text-xs font-normal text-muted" data-testid="row-lock-why">{lockWhy}</span>{/if}
                                      </button>
                                    {/if}
                                    {#if !f}
                                      <!-- svelte-ignore a11y_role_supports_aria_props -->
                                      <button type="button" role="menuitem" class="btn justify-start whitespace-nowrap border-transparent" disabled={busy} aria-pressed="false" data-testid="row-star" onclick={() => { close(); toggleStar(r); }}><Star size={14} class="text-muted" aria-hidden="true" />Save as a favorite</button>
                                    {:else}
                                      <button type="button" role="menuitem" class="btn justify-start whitespace-nowrap border-transparent" data-testid="fav-edit" onclick={() => { close(); editing = f; dlg = true; }}><Pencil size={14} class="text-muted" aria-hidden="true" />Edit name or group</button>
                                      <!-- svelte-ignore a11y_role_supports_aria_props -->
                                      <button type="button" role="menuitem" class="btn justify-start whitespace-nowrap border-transparent" data-testid="fav-pin" aria-pressed={f.pinned} onclick={() => { close(); pin(f); }}><Pin size={14} class={f.pinned ? 'fill-accent text-accent' : 'text-muted'} aria-hidden="true" />{f.pinned ? 'Unpin from the dashboard' : 'Pin to the dashboard'}</button>
                                      <button type="button" role="menuitem" class="btn justify-start whitespace-nowrap border-transparent text-danger" data-testid="fav-remove" onclick={() => { close(); delFav = f; delOpen = true; }}><Trash2 size={14} aria-hidden="true" />Remove from the favorites</button>
                                    {/if}
                                    </div>
                                  {/snippet}
                                </Menu>
                                </span>
                                <div class="hidden items-center gap-1 sm:flex">
                                {#if lockShown && r.tg}
                                  <button type="button" class="btn btn-icon min-h-10 min-w-10 {r.kind === 'static' ? 'border-accent text-accent' : ''}" disabled={!!lockOff(r)} aria-pressed={r.kind === 'static'} aria-describedby={lockOff(r) ? `lock-why-${r.slot}-${r.tg}` : undefined} data-testid="row-lock" aria-label="Static {rowTag(r)}{rowsSlot ? ` on TS${r.slot}` : ''}" title={lockTip(r)} onclick={() => toggleLock(r)}>{#if r.kind !== 'dynamic'}<Lock size={14} aria-hidden="true" />{:else}<LockOpen size={14} aria-hidden="true" />{/if}</button>{#if lockOff(r)}<span id="lock-why-{r.slot}-{r.tg}" class="sr-only">{lockOff(r)}</span>{/if}
                                {/if}
                                
                                  <button type="button" class="btn btn-icon min-h-10 min-w-10" disabled={busy} aria-pressed={!!r.fav} data-testid="row-star" aria-label="Favorite {rowTag(r)}{rowsSlot ? ` on TS${r.slot}` : ''}" title={r.fav ? 'Remove from the favorites' : 'Save as a favorite'} onclick={() => toggleStar(r)}>
                                    <Star size={14} class={r.fav ? 'fill-accent text-accent' : 'text-muted'} aria-hidden="true" /></button>
                                  {#if r.fav}
                                    {@const f = r.fav}
                                    <button type="button" class="btn btn-icon min-h-10 min-w-10 text-muted" data-testid="fav-edit" aria-label="Edit {f.label || f.target}" title="Edit name or group" onclick={() => { editing = f; dlg = true; }}><Pencil size={14} aria-hidden="true" /></button>
                                    <button type="button" class="btn btn-icon min-h-10 min-w-10" data-testid="fav-pin" aria-pressed={f.pinned} aria-label="{f.pinned ? 'Unpin' : 'Pin'} {f.label || f.target}" title={f.pinned ? 'Unpin from the dashboard' : 'Pin to the dashboard'} onclick={() => pin(f)}><Pin size={14} class={f.pinned ? 'fill-accent text-accent' : 'text-muted'} aria-hidden="true" /></button>
                                    <button type="button" class="btn btn-icon min-h-10 min-w-10 text-danger" data-testid="fav-remove" aria-label="Remove {f.label || f.target}" title="Remove from the favorites" onclick={() => { delFav = f; delOpen = true; }}><Trash2 size={14} aria-hidden="true" /></button>
                                  {/if}
                                </div>
                                  {#if act === 'none'}<span class="btn btn-icon min-h-10 min-w-10 invisible" aria-hidden="true"><Plug size={18} /></span>
                                  {:else if act === 'disconnect'}<button type="button" class="btn btn-icon min-h-10 min-w-10 btn-bad-outline" disabled={busy} data-testid="row-disconnect" title="Disconnect" aria-label="Disconnect {rowTag(r)}{rowsSlot ? ` on TS${r.slot}` : ''}" onclick={() => (views.length ? disconnectSlot(r.slot) : disconnect())}><Unplug size={18} aria-hidden="true" /></button>
                                  {:else}<button type="button" class="btn btn-icon min-h-10 min-w-10 btn-accent-outline" disabled={busy} data-testid="row-connect" title="Connect" aria-label="Connect {title} to {rowTag(r)}{rowsSlot ? ` on TS${r.slot}` : ''}" onclick={() => connect(r.target, nm && nm !== r.target ? nm : '', r.slot || undefined)}><Plug size={18} aria-hidden="true" /></button>{/if}
                                </div>
                              </li>
                            {/each}
                            {#if drag && drag.tid === tid}
                              {@const b = drag.boxes[drag.to]}
                              <li class="pointer-events-none absolute rounded border-2 border-dashed border-accent/60 bg-accent/5" style="left: {b.x}px; top: {b.y}px; width: {b.w}px; height: {b.h}px;" data-testid="reorder-placeholder" aria-hidden="true"></li>
                            {/if}
                          </ul>
          {/snippet}
          <!-- The one list of this mode: its favorites and, on BrandMeister (Homebrew) and DMR+, its static talkgroups. -->
          {#if hasTarget(info)}
            <section data-testid="target-list" aria-label={listTitle}>
              <div class="mb-1 flex flex-wrap items-center gap-2">
                <h3 class="text-[11px] font-semibold uppercase tracking-wide text-muted">{listTitle}{rowsSlot ? ` · TS${slot}` : ''}</h3>
                <span class="ml-auto flex flex-wrap items-center gap-2">
                  {#if bmTrack && bmSt}<button type="button" class="btn min-h-10 px-3" disabled={lockBusy || !bmSt.keySet} data-testid="bm-drop" title={bmSt.keySet ? 'Drop the dynamic talkgroups' : BM_NO_KEY} onclick={dropDynamics}>Drop dynamics</button>{/if}
                  <button class="btn min-h-10 px-3" data-testid="fav-add" onclick={() => { editing = null; dlg = true; }}><Plus size={13} aria-hidden="true" />Add</button>
                </span>
              </div>
              {#if bmTrack && bmSt && !bmSt.keySet}
                <p class="mb-1 text-xs text-muted" data-testid="bm-key-prompt">{BM_NO_KEY} <button type="button" class="underline hover:no-underline" onclick={() => revealBmKey()}>Set API key</button></p>
              {/if}
              {#if bmTrack && (bmShared.err || bmSt?.error)}<p class="mb-1 text-xs {bmShared.err ? 'text-danger' : 'text-warn'}" role="status" data-testid="bm-error">{bmShared.err || bmSt?.error}</p>{/if}
              {#if bmTrack && bmSt?.staticsNote}<p class="mb-1 text-xs text-muted" role="status" data-testid="bm-statics-note">{bmSt.staticsNote}</p>{/if}
              {#if tgifTrack && tgifSt && !tgifSt.tokenSet}
                <p class="mb-1 text-xs text-muted" data-testid="tgif-token-prompt">{TGIF_NO_TOKEN}</p>
              {/if}
              {#if tgifTrack && tgifSt?.tokenSet}
                <p class="mb-1 flex flex-wrap items-center gap-2 text-xs text-muted" data-testid="tgif-status">
                  <span>{!tgifSt.loggedIn ? 'TGIF statics are read after login.' : tgifSt.known ? `TGIF statics${tgifSt.limit ? `: up to ${tgifSt.limit}` : ''}.` : 'TGIF statics not read yet.'}</span>
                  <button type="button" class="underline hover:no-underline disabled:opacity-50" disabled={!tgifSt.loggedIn} data-testid="tgif-refresh" onclick={() => loadTGIF(true)}>Refresh</button>
                </p>
              {/if}
              {#if tgifTrack && (tgifShared.err || tgifSt?.error)}<p class="mb-1 text-xs {tgifShared.err ? 'text-danger' : 'text-warn'}" role="status" data-testid="tgif-error">{tgifShared.err || tgifSt?.error}</p>{/if}
              {#if lockErr}<p class="mb-1 break-words text-xs text-danger" role="alert" data-testid="lock-error">{lockErr}</p>{/if}
              <div class="sr-only" role="status" aria-live="polite" aria-atomic="true">{dragAnnounce}</div>
              {#if shown.length === 0}
                <p class="text-sm text-muted" data-testid="list-empty">{rowsSlot && rows.length ? `No ${pluralLabel(targetLabel(info)).toLowerCase()} on TS${slot}.` : emptyListText(targetLabel(info), lockShown)}</p>
              {:else}
                {@render rowTable(shown, 'favorites', `${listTitle}${rowsSlot ? ` on TS${slot}` : ''} for ${title}`)}
                {#if staticsWarn}<p class="mt-1 text-xs text-warn" role="status" data-testid="statics-analog-warning">{staticsWarn}</p>{/if}
                {#if ipsc3}<p class="mt-1 text-xs text-muted" data-testid="ipsc3-note">{ipsc3Note(ipsc3)}</p>{:else if isDMRPlus(sel) && lockShown}<p class="mt-1 text-xs text-muted">Locking or unlocking logs in to the master again; the link drops for a few seconds.</p>{/if}
              {/if}
            </section>
            {#if recent.length}
              <div>
                <h3 class="mb-1 text-[11px] font-semibold uppercase tracking-wide text-muted">Recent</h3>
                <div class="flex flex-wrap gap-1.5" data-testid="recent">
                  {#each recent as t (t)}<button type="button" class="btn min-h-10 px-3 font-mono" onclick={() => (text = t)}>{t}</button>{/each}
                </div>
              </div>
            {/if}
          {/if}
        {/if}
    </section>
  {/if}
</div>

<FavoriteDialog bind:open={dlg} fav={editing} initialMode={sel} initialTarget={value} />
<Confirm bind:open={delOpen} title="Remove favorite" message="Remove {delFav?.label || delFav?.target || ''} from the favorites?" confirmLabel="Remove" onconfirm={remove} />
<SlotPickDialog bind:open={pickOpen} mode={sel} options={pickOptions} onpick={(n) => pickThen?.(n)} />
