<script lang="ts">
  // The body of the Dashboard's tuner for one mode: the mode card of the old Modes page. A header (title, Active and state badges, Make active / Stop), a slim status
  // (what it is linked to, Reconnect, who is talking), the connect row (search with lists, timeslot, Connect), then one list of the mode's targets
  // (favorites, plus the statics on BrandMeister, TGIF and DMR+) and Recent. A connect that went through calls `onconnected` (the tuner closes).
  // `slot`: Split timeslots, the hat slot the tile is for (connect and Make active go there without asking); Duplex, the TS toggle starts there.
  import { api } from '../lib/api';
  import { app, refreshFavorites, refreshModes } from '../lib/store.svelte';
  import { toast, toastError } from '../lib/toast.svelte';
  import {
    CONFIRM_MS, isDMRPlus, defaultFavName, defaultSlot, hasSlots, perSlotActive, slotViews, slotFor, slotLocal, slotName, targetLine, favoritesInOrder, hasTarget, linkStatsText, linkStatsTitle, linkedTargets, m17Pick, modeTitle, favoriteTargetText,
    needsVocoder, pendingOutcome, pickerKind, recentTargets, M17_MODULES, sortModes, stateText, targetBody, targetPlaceholder, targetText, targetValue,
    reconnectLabel, isAnalogRadio, txLine, targetLabel, targetTag, echoCodecOptions, echoCodec, echoCodecValues, detailLine, radioLine, radioWarning, noteLine, inboundText, refusedText,
  } from '../lib/modes';
  import { hostSlot, isSplit, slotChoice, stopSlot, tsName, type SlotNumber, type SlotOption } from '../lib/hatsplit';
  import SlotPickDialog from './SlotPickDialog.svelte';
  import { bmKey, revealBmKey } from '../lib/bmkey.svelte';
  import { openModeSettings } from '../lib/modesettings.svelte';
  import { bmShared, loadBM, setBM, trackBM } from '../lib/bmstate.svelte';
  import { tgifShared, loadTGIF, setTGIF } from '../lib/tgifstate.svelte';
  import { dmrStaticAvailable } from '../lib/dmr';
  import { bmDetailKey, parseGroup, slotsOf, wrongSlotText } from '../lib/bm';
  import { BM_NO_KEY, DMR_LOCK_TIP, TGIF_NO_TOKEN, tgifLockOff, emptyListText, canReconnect, hasStatics, linkedRows, lockLabel, mergeRows, modeStatics, pluralLabel, rowAction, rowBadge, rowSlotName, rowsSlotted, slotLine, splitBySlot, staticsAnalogWarning, staticsKnown } from '../lib/tglist';
  import type { ListRow } from '../lib/tglist';
  import { loadSplitPrefs, saveSplitPrefs } from '../lib/splitpref';
  import { followTalker } from '../lib/callsheet.svelte';
  import CallerButton from './CallerButton.svelte';
  import VocoderBanner from './VocoderBanner.svelte';
  import { trackVocoder, vocoder } from '../lib/vocoder.svelte';
  import type { Pending } from '../lib/modes';
  import { sameOrder } from '../lib/reorder';
  import Reorder from './Reorder.svelte';
  import type { BMState, EchoStation, Favorite, HostItem, HostList, ModeState, NodeInfo, Talker, Target } from '../lib/types';
  import FavoriteDialog from './FavoriteDialog.svelte';
  import Confirm from './Confirm.svelte';
  import NodePicker from './NodePicker.svelte';
  import { emptyListNote, tgLabel, tgName, tgSearch } from '../lib/hostlists';
  import { loadTGList, tgItems } from '../lib/tglists.svelte';
  import ArrowUpDown from '@lucide/svelte/icons/arrow-up-down';
  import Plug from '@lucide/svelte/icons/plug';
  import Unplug from '@lucide/svelte/icons/unplug';
  import Lock from '@lucide/svelte/icons/lock';
  import LockOpen from '@lucide/svelte/icons/lock-open';
  import Star from '@lucide/svelte/icons/star';
  import Pencil from '@lucide/svelte/icons/pencil';
  import Pin from '@lucide/svelte/icons/pin';
  import Trash2 from '@lucide/svelte/icons/trash-2';
  import Search from '@lucide/svelte/icons/search';
  import Mic from '@lucide/svelte/icons/mic';
  import Plus from '@lucide/svelte/icons/plus';
  import Power from '@lucide/svelte/icons/power';


  let { mode, slot: hatSlot = 0, onconnected, tuneOnly = false }: { mode: string; slot?: 0 | 1 | 2; /** The tuner: only the tuning controls (connect row, lists, codec), flat: no card, no header, no status strip (the Dashboard tile shows those). */ tuneOnly?: boolean; /** A connect went through (the tuner closes). */ onconnected?: () => void } = $props();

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
  $effect(() => { void sel; text = ''; pickedName = ''; tsel = null; lockErr = ''; });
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
  const statics = $derived(modeStatics(info, bmSt, tgifSt));
  const known = $derived(staticsKnown(info, bmSt, tgifSt));
  // In Split a mode logs in as a simplex hotspot on its tile's timeslot: its statics all come down there, so the rows carry no slot.
  const rowsSlot = $derived(!hatSplit && rowsSlotted(info));
  const singleSlot = $derived(isDMRPlus(sel) ? 2 : sel === 'tgif' ? (info?.slots?.[0] ?? 2) : bmSt?.duplex ? (info?.slots?.[0] ?? 2) : (bmSt?.simplexSlot ?? 0));
  const lockShown = $derived(sel === 'bm' ? bmTrack : sel === 'tgif' ? !!tgifSt?.tokenSet : dmrStaticAvailable(info));
  const linkedNow = $derived(isActive && (st?.state === 'connected' || st?.state === 'connecting') ? linkedTargets(st).filter((t) => !t.incoming && !t.app && !t.private) : []);
  const draftOk = $derived(!!value && (isTG || sel === 'beacon' ? /^\d+$/.test(value) : !!pickedName || kind !== 'nodes'));
  const rows = $derived(mergeRows(favs, statics, { slotted: rowsSlot, singleSlot, m17: sel === 'm17' }, [
    ...linkedNow.map((t) => ({ target: t.id, slot: t.slot, ...(t.name && t.name !== t.id ? { name: t.name } : {}) })),
    ...(draftOk ? [{ target: value, slot, name: pickedName, draft: true }] : []),
  ]));
  // The "Split by timeslot" view option (per mode, kept in this browser, on by default); only where the rows have a slot.
  let splitPrefs = $state(loadSplitPrefs());
  const splitPref = $derived(splitPrefs[sel] ?? true);
  const splitOn = $derived(rowsSlot && splitPref);
  const split = $derived(splitBySlot(rows));
  function setSplit(on: boolean) { splitPrefs = { ...splitPrefs, [sel]: on }; saveSplitPrefs(splitPrefs); }
  // Row click: forward to the row's own Connect button (absent on static and linked rows; disabled while busy). Clicks on any inner button or menu are left alone.
  function rowClick(e: MouseEvent & { currentTarget: HTMLElement }) {
    if ((e.target as Element).closest('button, a, [role="menu"]')) return;
    e.currentTarget.querySelector<HTMLButtonElement>('[data-testid="row-connect"]')?.click();
  }
  /** The linked target each row is: one row per link, so a link never has two Disconnect buttons. */
  const linkMap = $derived(linkedRows(rows, linkedNow, { slotted: rowsSlot, m17: sel === 'm17' }));
  const linkKeys = $derived(new Map([...linkMap].map(([r, t]) => [r.key, t] as const)));
  const rowLinked = (r: ListRow): Target | undefined => linkMap.get(r) ?? linkKeys.get(r.key);
  const rowTag = (r: ListRow) => (isTG ? `TG ${r.target}` : r.target);
  const rowName = (r: ListRow) => (r.fav?.label && r.fav.label !== r.fav.target ? r.fav.label : r.name || (kind === 'talkgroups' ? tgName(tgs, r.target) : ''));
  const rowDetail = (r: ListRow) => (rowsSlot ? views.find((v) => v.slot === r.slot)?.linked?.detail : st?.detail);
  /** Why BrandMeister does not send the static of a row (it is on a slot the login type does not use), or ''. */
  const rowWrong = (r: ListRow) => (sel === 'bm' && r.kind === 'static' ? wrongSlotText(bmSt, bmSt?.subscriptions.find((s) => s.kind === 'static' && s.talkgroup === r.tg && s.slot === r.apiSlot)) : '');
  const rowBadgeText = (r: ListRow) => rowBadge(r.kind, { statics: withStatics && known, linked: !!rowLinked(r), bm: sel === 'bm', tgif: sel === 'tgif', detail: rowDetail(r), state: st?.state });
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
  // Re-order: the favorites of this mode in a draft list the Reorder component changes; Done saves it with one request, Cancel drops it.
  let reordering = $state(false);
  let draft = $state<Favorite[]>([]);
  let reorderSaving = $state(false);
  function startReorder() { draft = [...favs]; reordering = true; }
  async function doneReorder() {
    const ids = draft.map((f) => f.id);
    if (sameOrder(ids, favs.map((f) => f.id))) { reordering = false; return; }
    reorderSaving = true;
    try { await api.reorder(sel, ids); await refreshFavorites(); reordering = false; } catch (e) { toastError(e); } finally { reorderSaving = false; }
  }
  $effect(() => { void sel; reordering = false; }); // another mode: leave the reorder view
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

  const BADGE = { static: 'border-accent text-accent' } as const;
  const talker = $derived(isActive ? st?.talker : undefined);
  // A talker opens the caller details sheet; it stays on the clicked talker and says "ended" when that one stops.
  const talkersNow = () => (isActive ? [st?.talker, ...(st?.talkers ?? []), ...(st?.slots?.map((x) => x.talker) ?? [])] : []);
  /** A local station is transmitting into the receiver and the node sends its audio to this (active) mode. */
  const localTx = $derived(isActive && !!app.node?.radio.rxActive);
</script>

<div class="space-y-3">
  {#if outcome === 'unconfirmed' && pending}
    <p class="flex flex-wrap items-center gap-2 text-sm text-warn" role="status" data-testid="not-confirmed">Not confirmed: the node still reports {active ? modeTitle(active, app.modes) : 'no mode'}, not {pending.mode ? modeTitle(pending.mode, app.modes) : 'idle'}.
      <button type="button" class="text-xs underline hover:no-underline" onclick={() => { pending = null; }}>Dismiss</button></p>
  {/if}
  {#if info}
    <VocoderBanner />
    <section class="space-y-3 {tuneOnly ? '' : 'rounded-md border border-line bg-surface-2 p-3 sm:p-4'}" aria-label="{title} controls" data-testid="mode-panel" data-mode={sel}>
        {#if !tuneOnly}
        <div class="flex flex-wrap items-center gap-2">
          <h3 class="text-base font-semibold">{title}</h3>
          {#if isActive}<span class="badge border-accent text-accent">Active</span>{#if hatSplit && selSlot}<span class="badge" data-testid="panel-slot-badge">on {tsName(selSlot)}</span>{/if}{/if}
          {#if isActive && st}<span class="badge {st.state === 'connected' ? 'text-ok' : st.state === 'error' ? 'text-danger' : 'text-warn'}">{stateText(st.state)}</span>{/if}
          {#if info.configured}
            <span class="ml-auto flex flex-wrap gap-2">
              {#if sel === 'echotest'}
                <button class="btn min-h-11 px-4 {isActive ? 'btn-bad-outline' : 'btn-primary'}" disabled={busy || (isActive && !canStop)} onclick={startStop}><Power size={13} aria-hidden="true" />{isActive ? 'Stop parrot' : 'Start parrot'}</button>
              {:else if isActive}
                <button class="btn min-h-11 px-4" disabled={busy || !canStop} onclick={stop} title="Make no mode active: the radio goes idle"><Unplug size={13} aria-hidden="true" />Stop {title}</button>
              {:else}
                <button class="btn min-h-11 px-4 btn-accent-outline" disabled={busy} onclick={activate} title="Make {title} the node's active mode without connecting" data-testid="make-active">Make active</button>
              {/if}
            </span>
          {/if}
        </div>
        {/if}

        {#if sel === 'echotest'}
          <div class="space-y-1.5" data-testid="echo-codec">
            <div class="flex flex-wrap items-center gap-2">
              <label class="label !mb-0" for="echo-codec">Codec</label>
              <select id="echo-codec" class="input !min-h-9 !w-auto min-w-0 max-w-full py-1" value={codec} disabled={codecBusy} onchange={setCodec}>
                {#each codecOptions as o (o.value)}<option value={o.value}>{o.label}</option>{/each}
              </select>
            </div>
            {#if ambeNote}
              <p class="text-xs text-warn" role="status" data-testid="echo-ambe-note">This codec needs the software AMBE vocoder. Until it is installed the playback is not coded. Install it in the <button type="button" class="underline hover:no-underline" onclick={() => openModeSettings('dmr')}>DMR+ settings</button>.</p>
            {/if}
          </div>
        {/if}

        {#if !info.configured}
          <p class="text-sm text-muted" data-testid="not-ready-line">This mode is not ready. <button type="button" class="text-accent underline hover:no-underline" onclick={() => openModeSettings(sel)}>Open its settings</button>.</p>
        {:else}
          {#snippet talkerName(t: Talker)}<CallerButton get={followTalker(t, sel, perSlotActive(info, st), talkersNow)}><b class="font-mono">{t.callsign || (t.id ? `ID ${t.id}` : 'Someone')}</b></CallerButton>{#if t.name}{' · '}{t.name}{/if}{#if t.place}{' · '}<span class="text-muted">{t.place}</span>{/if}{/snippet}
          {#if !tuneOnly}
          <!-- Status: a slim strip (not a control): what it is linked to, who is talking, the counters, the echo test report. -->
          <div class="space-y-0.5 px-0.5" data-testid="mode-status">
            {#each views as v (v.slot)}
              {@const r = v.linked}
              {@const ln = lineOn ? lineFor(v.slot, r?.target, v.last, st?.state) : undefined}
              {@const sr = r ?? st?.slots?.find((x) => x.slot === v.slot)}
              {#if r || ln?.kind === 'statics'}
              <div class="space-y-0.5" data-testid="slot-row" data-slot={v.slot}>
                <div class="flex flex-wrap items-center justify-between gap-x-4 gap-y-1">
                  <div class="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-sm">
                    {#if ln}
                      <span class="min-w-0 truncate font-mono font-medium text-ok" data-testid="slot-target">{ln.text}</span>
                      {#if ln.listening}<span class="text-xs text-muted" data-testid="slot-listening">Listening</span>{/if}
                      {#if r && ln.disconnect}<button class="btn min-h-10 px-3 btn-bad-outline shrink-0" disabled={busy} data-testid="slot-disconnect" aria-label="{ln.disconnect} on TS{v.slot}" onclick={() => disconnectSlot(v.slot)}><Unplug size={12} aria-hidden="true" />{ln.disconnect}</button>{/if}
                      {#if ln.reconnect && hasTarget(info)}{@const lt = ln.reconnect}<button type="button" class="btn min-h-10 px-3 max-w-[50%] shrink-0 truncate" disabled={busy} data-testid="slot-reconnect" aria-label="{reconnectLabel(info, lt)} on TS{v.slot}" title="Connect {title} to {lt.id} on TS{v.slot} again" onclick={() => connect(lt.id, lt.name && lt.name !== lt.id ? lt.name : '', v.slot)}>{reconnectLabel(info, lt)}</button>{/if}
                    {:else if r}
                      <span class="text-[11px] uppercase tracking-wide text-muted">{targetTag(info)}</span>
                      <span class="min-w-0 truncate font-mono font-medium text-ok" data-testid="slot-target">{targetText(r.target)} · TS{r.slot}</span>
                      <button class="btn min-h-10 px-3 btn-bad-outline shrink-0" disabled={busy} data-testid="slot-disconnect" aria-label="Disconnect {targetTag(info) === 'TG' ? 'TG ' : ''}{targetText(r.target)} on TS{r.slot}" onclick={() => disconnectSlot(r.slot)}><Unplug size={12} aria-hidden="true" />Disconnect</button>
                    {/if}
                  </div>
                  <div class="ml-auto flex min-w-0 max-w-full items-center gap-1.5 rounded border border-line bg-surface px-3 py-1.5 text-sm {sr?.talker ? (slotLocal(sr) ? 'talk-live talk-local' : 'talk-live') : ''}" aria-live="polite" data-testid="slot-now-calling" data-live={sr?.talker ? (slotLocal(sr) ? 'local' : 'remote') : undefined}>
                    <span class="sr-only">Now calling on TS{v.slot}</span>
                    <Mic size={14} class="shrink-0 {sr?.talker ? (slotLocal(sr) ? 'talk-mic text-accent' : 'talk-mic text-danger') : 'text-muted'}" aria-hidden="true" />
                    {#if sr?.talker}<span class="min-w-0 truncate" data-testid="slot-talker">{@render talkerName(sr.talker)}</span>{:else}<span class="text-muted">Nobody is talking</span>{/if}
                  </div>
                </div>
                {#if r && r.state !== 'connected' && r.detail?.trim()}<p class="break-words text-xs {r.state === 'error' ? 'text-danger' : 'text-muted'}" data-testid="slot-detail">{r.detail}</p>{/if}
              </div>
              {:else}
              <div class="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm" data-testid="slot-row" data-slot={v.slot} data-linked="false">
                <span class="text-muted" data-testid="slot-unlinked">Not connected · TS{v.slot}</span>
                {#if v.last}
                  <span class="text-muted" aria-hidden="true">·</span>
                  <span class="text-xs text-muted" data-testid="last-tune">Last: <span class="font-mono">{targetTag(info) === 'TG' ? 'TG ' : ''}{targetText(v.last)}</span></span>
                  {#if hasTarget(info) && (ln ? ln.reconnect : canReconnect(v.last, statics, v.slot))}<button type="button" class="btn min-h-10 px-3 max-w-[50%] shrink-0 truncate" disabled={busy} data-testid="slot-reconnect" aria-label="{reconnectLabel(info, v.last)} on TS{v.slot}" title="Connect {title} to {v.last.id} on TS{v.slot} again" onclick={() => v.last && connect(v.last.id, v.last.name && v.last.name !== v.last.id ? v.last.name : '', v.slot)}>{reconnectLabel(info, v.last)}</button>{/if}
                {/if}
              </div>
              {/if}
            {:else}
            <div class="flex flex-wrap items-center justify-between gap-x-4 gap-y-1">
              {#if sel !== 'echotest'}
                <div class="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-sm">
                  {#if sline && sline.kind !== 'idle' && st?.state !== 'error'}
                    <span class="min-w-0 truncate font-mono font-medium text-ok" data-testid="linked-target">{sline.text}</span>
                    {#if sline.listening}<span class="text-xs text-muted" data-testid="slot-listening">Listening</span>{/if}
                    {#if sline.disconnect}<button class="btn min-h-10 px-3 btn-bad-outline shrink-0" disabled={busy} data-testid="disconnect" aria-label={sline.disconnect} onclick={disconnect}><Unplug size={12} aria-hidden="true" />{sline.disconnect}</button>{/if}
                  {:else if linked}
                    {#if !st?.target?.incoming}<span class="text-[11px] uppercase tracking-wide text-muted">{targetTag(info)}</span>{/if}
                    <span class="min-w-0 truncate font-mono font-medium text-ok" data-testid="linked-target">{targetLine(st?.target, info)}</span>
                    <button class="btn min-h-10 px-3 btn-bad-outline shrink-0" disabled={busy} data-testid="disconnect" onclick={disconnect}><Unplug size={12} aria-hidden="true" />Disconnect</button>
                  {:else if isActive && st?.error}
                    <span class="text-danger" role="alert">{st.error}</span>
                  {:else}
                    <span class="text-muted">{isActive ? 'Not connected' : 'Not the active mode'}</span>
                  {/if}
                  {#if info.last && !linked && (sline ? sline.kind === 'idle' || sline.reconnect : lastOk)}
                    <span class="text-muted" aria-hidden="true">·</span>
                    <span class="text-xs text-muted" data-testid="last-tune">Last: <span class="font-mono">{targetLine(info.last, info)}</span></span>
                    {#if hasTarget(info) && (sline ? sline.reconnect : lastOk)}<button type="button" class="btn min-h-10 px-3 max-w-[50%] shrink-0 truncate" disabled={busy} data-testid="reconnect" title="Connect {title} to {info.last.id} again" onclick={() => connect(info.last?.id ?? '', info.last?.name && info.last.name !== info.last.id ? info.last.name : '', info.last?.slot)}>{reconnectLabel(info, info.last)}</button>{/if}
                  {/if}
                </div>
              {/if}
              <div class="flex min-w-0 max-w-full items-center gap-1.5 rounded border border-line bg-surface px-3 py-1.5 text-sm {localTx ? 'talk-live talk-local' : talker ? 'talk-live' : ''} {sel === 'echotest' ? '' : 'ml-auto'}" aria-live="polite" data-testid="mode-now-calling" data-live={localTx ? 'local' : talker ? 'remote' : undefined}>
                <span class="sr-only">Now calling</span>
                <Mic size={14} class="shrink-0 {localTx ? 'talk-mic text-accent' : talker ? 'talk-mic text-danger' : 'text-muted'}" aria-hidden="true" />
                {#if localTx}<span class="min-w-0 truncate" data-testid="mode-local-tx"><b>Local station</b> · sending to {modeTitle(active, app.modes)}</span>
                {:else if talker}<span class="min-w-0 truncate" data-testid="mode-talker">{@render talkerName(talker)}{#if slotted && slotName(talker.slot)}{' · '}<span class="text-muted" data-testid="talker-slot">{slotName(talker.slot)}</span>{/if}</span>
                {:else}<span class="text-muted">{isActive ? 'Nobody is talking' : '—'}</span>{/if}
              </div>
            </div>
            {/each}
            {#if !views.length && detailLine(sel, st, isActive)}<p class="break-words text-xs text-muted" data-testid="mode-detail">{detailLine(sel, st, isActive)}</p>{/if}
            {#if noteLine(st, isActive)}<p class="break-words text-xs text-warn" role="status" data-testid="mode-note">{noteLine(st, isActive)}</p>{/if}
            {#if radioLine(info)}<p class="break-words text-xs text-muted" data-testid="mode-radio">{radioLine(info)}</p>{/if}
            {#if radioWarning(info)}<p class="text-xs text-warn" data-testid="mode-radio-warning">{radioWarning(info)}</p>{/if}
            {#if tx}<p class="break-words text-xs {tx.warn ? 'text-warn' : 'text-muted'}" data-testid="tx-target" data-warn={tx.warn}>{tx.text}</p>{/if}
            {#each info.warnings ?? [] as w}<p class="text-xs text-warn" data-testid="mode-warning">{w}</p>{/each}
            {#if isActive && st?.link}<p class="break-words font-mono text-[11px] text-muted" data-testid="link-stats" title={linkStatsTitle(st.link)}>{linkStatsText(st.link, app.node?.radio.netDropped)}</p>{/if}
          </div>
          {#if isActive && st?.registration && !st.registration.registered}<p class="text-xs text-warn">Not registered yet{st.registration.lastError ? `: ${st.registration.lastError}` : ''}</p>{/if}
          {#if st?.inbound}
            <p class="text-xs {st.inbound.listening || !isActive ? 'text-muted' : 'text-warn'}" data-testid="inbound-status">{inboundText(st.inbound)}</p>
            {#if st.inbound.lastRefused}<p class="text-xs text-muted" data-testid="inbound-refused">{refusedText(st.inbound.lastRefused)}</p>{/if}
          {/if}
          {#if sel === 'echotest'}
            <p class="text-sm text-muted">{isActive ? 'Key the radio and talk, then unkey: the node plays your recording back.' : 'Start it, key the radio, talk and unkey: the node plays your recording back.'}</p>
            {#if levels}
              <p class="text-xs {levels.warnings?.length ? 'text-warn' : 'text-muted'}" data-testid="echo-report">Last test: peak {levels.peakDb.toFixed(1)} dB, level {levels.rmsDb.toFixed(1)} dB{levels.warnings?.length ? `. ${levels.warnings.join(', ')}` : ''}</p>
            {/if}
          {/if}
          {/if}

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
                      <NodePicker id="mtarget" bind:value={text} options={hosts} placeholder={targetPlaceholder(info)} label={(o) => `${o.value} ${o.name}`.trim()} onpickoption={pickHost} onenter={() => connect()} inputmode="text" inputClass="!min-h-11 !pl-9" />
                    {:else if kind === 'talkgroups'}
                      <NodePicker id="mtarget" bind:value={text} options={tgs} search={(q) => tgSearch(tgs, q)} placeholder={targetPlaceholder(info)} label={tgLabel} onpickoption={pickTG} onenter={() => connect()} testid="tg-search" inputmode="text" inputClass="!min-h-11 !pl-9" />
                    {:else}
                      <input id="mtarget" class="input font-mono !min-h-11 !pl-9" bind:value={text} autocomplete="off" inputmode="text" placeholder={targetPlaceholder(info)} />
                    {/if}
                  </div>
                  {#if sel === 'm17'}
                    <select class="input !min-h-11 !w-auto" bind:value={module} disabled={busy} aria-label="Module" title="The module (room) of the reflector" data-testid="m17-module">
                      {#each M17_MODULES as x (x)}<option value={x}>Module {x}</option>{/each}
                    </select>
                  {/if}
                  {#if slotted}
                    <div class="inline-flex shrink-0 overflow-hidden rounded border border-line" role="group" aria-label="Timeslot" title="The DMR timeslot to connect on" data-testid="slot-toggle">
                      {#each [1, 2] as n (n)}
                        <button type="button" class="min-h-11 px-3.5 text-sm font-medium {slot === n ? 'bg-accent/10 text-accent' : 'text-muted hover:bg-surface'}" aria-pressed={slot === n} data-slot={n} disabled={busy} onclick={() => (tsel = n as 1 | 2)}>TS{n}</button>
                      {/each}
                    </div>
                  {/if}
                  <button class="btn btn-primary !min-h-11 grow sm:grow-0" disabled={busy || !value}><Plug size={14} aria-hidden="true" />Connect</button>
                </div>
                {#if kind === 'hosts' && hostLists[sel] && !hostLists[sel].items.length}
                  <p class="text-xs text-warn" role="status" data-testid="hosts-empty">{emptyListNote(sel, sel.toUpperCase())}{' '}<a class="underline" href="#/settings/station/hostlists">Open it</a></p>
                {/if}
                {#if info.targetHelp}<p class="text-xs text-muted">{info.targetHelp}{#if !isActive}{' '}Connecting makes {title} the active mode.{/if}</p>{/if}
              </form>
            </div>
          {/if}

          {#snippet rowTable(list: ListRow[], tid: string, lbl: string)}
                          <ul class="divide-y divide-line rounded-md border border-line" data-testid={tid} aria-label={lbl}>
                            {#each list as r (r.key)}
                              {@const lk = rowLinked(r)}
                              {@const badge = rowBadgeText(r)}
                              {@const nm = rowName(r)}
                              {@const act = rowAction({ kind: r.kind, linked: !!lk })}
                              <!-- The row click is a mouse/touch convenience only: it forwards to the Connect button, which stays the keyboard and screen-reader path. -->
                              <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
                              <li class="flex flex-wrap items-center gap-x-2 gap-y-1 px-3 py-2 [&>span.badge]:shrink-0 {act === 'connect' && !busy ? 'cursor-pointer hover:bg-surface' : ''}" onclick={rowClick} data-testid="tg-row" data-target={r.target} data-slot={r.slot || undefined} data-linked={!!lk} data-kind={r.kind}>
                                <span class="shrink-0 font-mono text-sm">{rowTag(r)}</span>
                                {#if rowsSlot && !splitOn}<span class="shrink-0 font-mono text-xs text-muted" data-testid="row-slot">{rowSlotName(r.slot)}</span>{/if}
                                <span class="min-w-0 flex-1 truncate text-xs text-muted" data-testid="row-name">{nm !== r.target ? nm : ''}</span>
                                {#if badge}<span class="badge {r.kind === 'static' ? BADGE.static : lk ? 'text-ok' : ''}" data-testid="row-badge">{badge}</span>{/if}
                                {#if rowWrong(r)}<span class="badge border-warn text-warn" data-testid="row-wrong-slot" title={rowWrong(r)}>Not delivered</span><span class="w-full text-xs text-warn" data-testid="row-wrong-slot-note">{rowWrong(r)}</span>{/if}
                                <!-- The buttons stay together and wrap below the name on a narrow card, so nothing sticks out. -->
                                <div class="ml-auto flex max-w-full flex-wrap items-center justify-end gap-1 [&>*]:shrink-0">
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
                                  {#if act === 'none'}<span class="btn min-h-10 px-3 invisible" aria-hidden="true">Connect</span>
                                  {:else if act === 'disconnect'}<button type="button" class="btn min-h-10 px-3 btn-bad-outline" disabled={busy} data-testid="row-disconnect" aria-label="Disconnect {rowTag(r)}{rowsSlot ? ` on TS${r.slot}` : ''}" onclick={() => (views.length ? disconnectSlot(r.slot) : disconnect())}><Unplug size={12} aria-hidden="true" />Disconnect</button>
                                  {:else}<button type="button" class="btn min-h-10 px-3 btn-accent-outline" disabled={busy} data-testid="row-connect" aria-label="Connect {title} to {rowTag(r)}{rowsSlot ? ` on TS${r.slot}` : ''}" onclick={() => connect(r.target, nm && nm !== r.target ? nm : '', r.slot || undefined)}>Connect</button>{/if}
                                </div>
                              </li>
                            {/each}
                          </ul>
          {/snippet}
          <!-- The one list of this mode: its favorites and, on BrandMeister (Homebrew) and DMR+, its static talkgroups. -->
          {#if hasTarget(info)}
            <section data-testid="target-list" aria-label={listTitle}>
              <div class="mb-1 flex flex-wrap items-center gap-2">
                <h3 class="text-[11px] font-semibold uppercase tracking-wide text-muted">{listTitle}</h3>
                <span class="ml-auto flex flex-wrap items-center gap-2">
                  {#if reordering}
                    <button type="button" class="btn min-h-10 px-3" disabled={reorderSaving} data-testid="reorder-cancel" onclick={() => (reordering = false)}>Cancel</button>
                    <button type="button" class="btn btn-primary min-h-10 px-3" disabled={reorderSaving} data-testid="reorder-done" onclick={doneReorder}>Done</button>
                  {:else}
                  {#if favs.length >= 2}<button type="button" class="btn min-h-10 px-3" data-testid="reorder-start" onclick={startReorder}><ArrowUpDown size={13} aria-hidden="true" />Re-order</button>{/if}
                  {#if rowsSlot}<label class="flex items-center gap-1.5 text-xs text-muted"><input type="checkbox" checked={splitPref} onchange={(e) => setSplit(e.currentTarget.checked)} data-testid="split-ts" />Split by timeslot</label>{/if}
                  {#if bmTrack && bmSt}<button type="button" class="btn min-h-10 px-3" disabled={lockBusy || !bmSt.keySet} data-testid="bm-drop" title={bmSt.keySet ? 'Drop the dynamic talkgroups' : BM_NO_KEY} onclick={dropDynamics}>Drop dynamics</button>{/if}
                  <button class="btn min-h-10 px-3" data-testid="fav-add" onclick={() => { editing = null; dlg = true; }}><Plus size={13} aria-hidden="true" />Add</button>
                  {/if}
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
              {#if reordering}
                <Reorder bind:items={draft} itemKey={(f) => f.id} name={(f) => f.label || f.target} label="{listTitle} of {title}, in order" containerClass="divide-y divide-line rounded-md border border-line" cellClass="px-1 py-1">
                  {#snippet children(f)}
                    <span class="shrink-0 font-mono text-sm" data-testid="reorder-target">{favoriteTargetText(f)}</span>
                    <span class="ml-2 min-w-0 flex-1 truncate text-xs text-muted">{f.label && f.label !== f.target ? f.label : ''}</span>
                  {/snippet}
                </Reorder>
                <p class="mt-1 text-xs text-muted">Drag the handle, or focus it and press the arrow keys. Press Done to save.</p>
              {:else if splitOn}
                <div class="@container">
                <div class="grid grid-cols-1 gap-2 @min-[720px]:grid-cols-2 @min-[720px]:gap-3">
                {#each [1, 2] as n (n)}
                  {@const part = n === 1 ? split.ts1 : split.ts2}
                  <div class="min-w-0" data-testid="ts-table" data-slot={n}>
                    <h4 class="mb-1 text-xs font-semibold text-muted" data-testid="ts-title">TS{n}</h4>
                    {#if part.length === 0}
                      <p class="text-sm text-muted" data-testid="ts-empty">No {pluralLabel(targetLabel(info)).toLowerCase()} on TS{n}.</p>
                    {:else}
                      {@render rowTable(part, `favorites-ts${n}`, `${listTitle} on TS${n} for ${title}`)}
                    {/if}
                  </div>
                {/each}
                </div>
                </div>
              {:else if rows.length === 0}
                <p class="text-sm text-muted" data-testid="list-empty">{emptyListText(targetLabel(info), lockShown)}</p>
              {:else}
                {@render rowTable(rows, 'favorites', `${listTitle} for ${title}`)}
                {#if staticsWarn}<p class="mt-1 text-xs text-warn" role="status" data-testid="statics-analog-warning">{staticsWarn}</p>{/if}
                {#if isDMRPlus(sel) && lockShown}<p class="mt-1 text-xs text-muted">Locking or unlocking logs in to the master again; the link drops for a few seconds.</p>{/if}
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
