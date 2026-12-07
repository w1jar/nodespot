<script lang="ts">
  // Modes: one row of buttons for every mode (AllStar, EchoLink, BM, DMR+, TGIF, YSF, P25, NXDN, M17, echo test). A button
  // shows that mode below; making it the node's active mode is a separate, explicit action. Below: its status, the connect
  // row (with lists or a node search), one list of its targets (favorites, plus the statics on BrandMeister and DMR+) and the mode's settings, inline.
  import { tick } from 'svelte';
  import { api } from '../lib/api';
  import { router } from '../lib/router.svelte';
  import { app, refreshFavorites, refreshModes } from '../lib/store.svelte';
  import { toast, toastError } from '../lib/toast.svelte';
  import {
    CONFIRM_MS, isDMRPlus, defaultFavName, defaultSlot, effectiveSlot, hasSlots, perSlotActive, slotViews, slotFor, slotLocal, slotName, targetLine, favoritesInOrder, hasTarget, linkStatsText, linkStatsTitle, linkedTargets, m17Pick, modeChip, modeTitle, movedIds,
    needsVocoder, rfNotPassedText, notReadyShort, pendingOutcome, pickerKind, recentTargets, M17_MODULES, sortModes, targetBody, targetPlaceholder, targetText, targetValue,
    vocoderBusy, reconnectLabel, isAnalogRadio, txLine, targetLabel, targetTag, ECHO_CODECS, echoCodecOptions, echoCodec, echoCodecValues, visibleModes, hiddenModes, toggleHidden, detailLine, selfcareLine, stateBadge, radioLine, radioWarning, noteLine, inboundText, refusedText,
  } from '../lib/modes';
  import { settings } from '../lib/settings.svelte';
  import { hostSlot, isSplit, slotChoice, stopSlot, tsName, type SlotNumber, type SlotOption } from '../lib/hatsplit';
  import SlotPickDialog from './SlotPickDialog.svelte';
  import SlotCards from './SlotCards.svelte';
  import { bmKey, revealBmKey } from '../lib/bmkey.svelte';
  import { bmShared, loadBM, setBM, trackBM } from '../lib/bmstate.svelte';
  import { tgifShared, loadTGIF, setTGIF } from '../lib/tgifstate.svelte';
  import { dmrStaticAvailable } from '../lib/dmr';
  import { bmDetailKey, parseGroup, slotsOf } from '../lib/bm';
  import { BM_NO_KEY, DMR_LOCK_TIP, TGIF_NO_TOKEN, tgifLockOff, emptyListText, canReconnect, hasStatics, linkedRows, lockLabel, mergeRows, modeStatics, pluralLabel, rowAction, rowBadge, rowsSlotted, slotLine, splitBySlot, staticsAnalogWarning, staticsKnown } from '../lib/tglist';
  import { loadSplitPrefs, saveSplitPrefs } from '../lib/splitpref';
  import type { ListRow } from '../lib/tglist';
  import { followTalker } from '../lib/callsheet.svelte';
  import CallerButton from './CallerButton.svelte';
  import Toggle from './Toggle.svelte';
  import VocoderBanner from './VocoderBanner.svelte';
  import { setVocoder, trackVocoder, vocoder } from '../lib/vocoder.svelte';
  import EyeOff from '@lucide/svelte/icons/eye-off';
  import type { Pending } from '../lib/modes';
  import type { BMState, EchoStation, Favorite, HostItem, HostList, ModeState, NodeInfo, Talker, Target } from '../lib/types';
  import FavoriteDialog from './FavoriteDialog.svelte';
  import Confirm from './Confirm.svelte';
  import AddConnection from './AddConnection.svelte';
  import Footer from './Footer.svelte';
  import Menu from './Menu.svelte';
  import ModeSettings from './ModeSettings.svelte';
  import NodePicker from './NodePicker.svelte';
  import { emptyListNote, tgLabel, tgName, tgSearch } from '../lib/hostlists';
  import { loadTGList, tgItems } from '../lib/tglists.svelte';
  import Plug from '@lucide/svelte/icons/plug';
  import Unplug from '@lucide/svelte/icons/unplug';
  import Pin from '@lucide/svelte/icons/pin';
  import Lock from '@lucide/svelte/icons/lock';
  import LockOpen from '@lucide/svelte/icons/lock-open';
  import Star from '@lucide/svelte/icons/star';
  import Check from '@lucide/svelte/icons/check';
  import Ellipsis from '@lucide/svelte/icons/ellipsis';
  import Search from '@lucide/svelte/icons/search';
  import Plus from '@lucide/svelte/icons/plus';
  import Mic from '@lucide/svelte/icons/mic';
  import ChevronDown from '@lucide/svelte/icons/chevron-down';
  import ChevronRight from '@lucide/svelte/icons/chevron-right';
  import Power from '@lucide/svelte/icons/power';

  // Row click: forward to the row's own Connect button (absent on static and linked rows; disabled while busy). Clicks on any inner button or menu are left alone.
  function rowClick(e: MouseEvent & { currentTarget: HTMLElement }) {
    if ((e.target as Element).closest('button, a, [role="menu"]')) return;
    e.currentTarget.querySelector<HTMLButtonElement>('[data-testid="row-connect"]')?.click();
  }

  const list = $derived(sortModes(app.modes));
  const active = $derived(app.node?.active ?? '');
  // Split timeslots: a mode on either slot is active (`active` mirrors TS2 only), and "on TS1" / "on TS2" says where.
  const hatSplit = $derived(isSplit(app.node));
  const onHat = (name: string) => (hatSplit ? hostSlot(app.node, name) > 0 : !!name && name === active);
  const activeAll = $derived(hatSplit ? (app.node?.slots ?? []).map((x) => x.active ?? '').filter(Boolean) : active);
  // Hidden modes (Settings.hiddenModes) leave the row unless active; "Edit" shows them all with a show/hide checkbox.
  const hidden = $derived(settings.hiddenModes ?? []);
  const shown = $derived(visibleModes(list, hidden, activeAll));
  const hiddenList = $derived(hiddenModes(list, hidden, activeAll));
  let editRow = $state(false), hideBusy = $state(false);
  async function setHidden(name: string, hide: boolean) {
    if (hideBusy) return;
    hideBusy = true;
    try {
      const s = await api.setHiddenModes(toggleHidden(hidden, name, hide));
      settings.hiddenModes = s.hiddenModes ?? [];
      toast(`${modeTitle(name, app.modes)} ${hide ? 'hidden' : 'shown'}`);
    } catch (e) { toastError(e); } finally { hideBusy = false; }
  }
  const rowModes = $derived(editRow ? list : shown);
  // The mode being looked at: #/modes?mode=ysf, else the active one, else the first ready one, until a button is pressed.
  let picked = $state('');
  $effect(() => { const m = new URLSearchParams(router.query).get('mode'); if (m && router.path === '/modes') picked = m; });
  const sel = $derived(picked && list.some((m) => m.name === picked) ? picked : active || shown.find((m) => m.configured)?.name || shown[0]?.name || list[0]?.name || '');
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
  // The clock of the Selfcare password countdown.
  let nowMs = $state(Date.now());
  $effect(() => { const t = setInterval(() => { nowMs = Date.now(); }, 1000); return () => clearInterval(t); });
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
  async function run(fn: () => Promise<unknown>, ok: string, expected?: string) {
    if (busy) return;
    busy = true;
    if (expected !== undefined && expected !== active && !hatSplit) expect(expected);
    try { await fn(); toast(ok); } catch (e) { pending = null; toastError(e); } finally { busy = false; }
  }

  // ---- The input row.
  let text = $state(''), module = $state('C'), pickedName = $state('');
  $effect(() => { void sel; text = ''; pickedName = ''; tsel = null; lockErr = ''; });
  // The timeslot of a mode that runs on both slots: the choice on the TS1/TS2 toggle, else the slot last used on the mode (TS2 at first).
  let tsel = $state<1 | 2 | null>(null);
  const slotted = $derived(hasSlots(info));
  const slot = $derived(tsel ?? defaultSlot(info));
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
    const ch = slotChoice(app.node, sel, app.nowcalling?.calls ?? (app.nowcalling?.current ? [app.nowcalling.current] : []));
    if (ch.kind === 'slot') return then(ch.slot);
    pickOptions = ch.options; pickThen = then; pickOpen = true;
  }
  const connect = (t = value, name = pickedName, sl: number | undefined = slot) => {
    if (!t) { toast(sel === 'm17' ? 'Enter a reflector such as M17-XXX' : 'Enter a target', 'error'); return; }
    if (hatSplit) return inSlot((n) => run(async () => { await api.select(sel, targetBody(t, { ...(name ? { name } : {}), slot: n })); text = ''; noVoiceWarning(); }, `${title}: connecting to ${t} on ${tsName(n)}`, sel));
    const s = slotFor(info, sl); // a single-slot connection sends none
    return run(async () => { await api.select(sel, targetBody(t, { ...(name ? { name } : {}), ...(s ? { slot: s } : {}) })); text = ''; noVoiceWarning(); }, `${title}: connecting to ${t}${s ? ` on TS${s}` : ''}`, sel);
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
  async function tap(f: Favorite) { await connect(f.target, f.label !== f.target ? f.label : '', effectiveSlot(f.slot)); }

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
  const rowsSlot = $derived(rowsSlotted(info));
  const singleSlot = $derived(isDMRPlus(sel) ? 2 : sel === 'tgif' ? (info?.slots?.[0] ?? 2) : bmSt?.duplex ? (info?.slots?.[0] ?? 2) : (bmSt?.simplexSlot ?? 0));
  const lockShown = $derived(sel === 'bm' ? bmTrack : sel === 'tgif' ? !!tgifSt?.tokenSet : dmrStaticAvailable(info));
  const linkedNow = $derived(isActive && (st?.state === 'connected' || st?.state === 'connecting') ? linkedTargets(st).filter((t) => !t.incoming && !t.app && !t.private) : []);
  const draftOk = $derived(!!value && (isTG ? /^\d+$/.test(value) : !!pickedName || kind !== 'nodes'));
  const rows = $derived(mergeRows(favs, statics, { slotted: rowsSlot, singleSlot, m17: sel === 'm17' }, [
    ...linkedNow.map((t) => ({ target: t.id, slot: t.slot, ...(t.name && t.name !== t.id ? { name: t.name } : {}) })),
    ...(draftOk ? [{ target: value, slot, name: pickedName, draft: true }] : []),
  ]));
    /** The linked target each row is: one row per link, so a link never has two Disconnect buttons. */
  // The "Split by timeslot" view option (per mode, kept in this browser, on by default); only where the rows have a slot.
  let splitPrefs = $state(loadSplitPrefs());
  const splitPref = $derived(splitPrefs[sel] ?? true);
  const splitOn = $derived(rowsSlot && splitPref);
  const split = $derived(splitBySlot(rows));
  function setSplit(on: boolean) { splitPrefs = { ...splitPrefs, [sel]: on }; saveSplitPrefs(splitPrefs); }
  const linkMap = $derived(linkedRows(rows, linkedNow, { slotted: rowsSlot, m17: sel === 'm17' }));
  const rowLinked = (r: ListRow): Target | undefined => linkMap.get(r);
  const rowTag = (r: ListRow) => (isTG ? `TG ${r.target}` : r.target);
  const rowName = (r: ListRow) => (r.fav?.label && r.fav.label !== r.fav.target ? r.fav.label : r.name || (kind === 'talkgroups' ? tgName(tgs, r.target) : ''));
  const rowDetail = (r: ListRow) => (rowsSlot ? views.find((v) => v.slot === r.slot)?.linked?.detail : st?.detail);
  const rowBadgeText = (r: ListRow) => rowBadge(r.kind, { statics: withStatics && known, linked: !!rowLinked(r), bm: sel === 'bm', tgif: sel === 'tgif', detail: rowDetail(r), state: st?.state });
  const BADGE = { static: 'border-accent text-accent' } as const;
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

  // ---- Favorites: the star saves the row (no name asked: the list's name, if any), pin shows it on the dashboard.
  let dlg = $state(false), editing = $state<Favorite | null>(null), delFav = $state<Favorite | null>(null), delOpen = $state(false);
  async function toggleStar(r: ListRow) {
    if (busy) return;
    const f = r.fav;
    if (f) {
      if (f.pinned || (f.label && f.label !== f.target)) { delFav = f; delOpen = true; return; }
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
  // ---- The settings card: its own card below the mode card, collapsible; a mode that is not ready opens it.
  let openFor = $state<Record<string, boolean>>({});
  const preset = $derived(app.node?.radio.preset);
  // On a sound-chip radio a key-up goes to the active mode's tuned target; an MMDVM hat's radio picks it itself.
  const analog = $derived(isAnalogRadio(app.node?.radio));
  const tx = $derived(txLine(info, st, isActive, analog));
  const staticsWarn = $derived(staticsAnalogWarning(info, bmSt, analog));
  const hat = $derived(app.node?.radio.hatMode);
  const vocNeeded = $derived(needsVocoder(info, voc, preset));
  // The Talkgroups list's "Set API key" link opens the BrandMeister settings; the key block then opens Advanced and scrolls to itself.
  $effect(() => {
    bmKey.reveal;
    if (!bmKey.pending) return;
    openFor.bm = true;
    if (sel === 'bm') tick().then(() => document.getElementById('mode-settings-card')?.scrollIntoView({ block: 'start', behavior: matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth' }));
  });
  const settingsOpen = $derived(openFor[sel] ?? (!!info && (!info.configured || vocNeeded)));

  // The software AMBE vocoder: an install is a helper job; the shared store polls until it ends.
  $effect(() => trackVocoder());

  const DOT = { ok: 'bg-ok', err: 'bg-danger', warn: 'bg-warn', off: 'bg-muted', unset: 'bg-muted/40' } as const;
  const TXT = { ok: 'text-ok', err: 'text-danger', warn: 'text-warn', off: 'text-muted', unset: 'text-muted' } as const;
  const talker = $derived(isActive ? st?.talker : undefined);
  // A talker opens the caller details sheet; it stays on the clicked talker and says "ended" when that one stops.
  const talkersNow = () => (isActive ? [st?.talker, ...(st?.talkers ?? []), ...(st?.slots?.map((x) => x.talker) ?? [])] : []);
  /** A local station is transmitting into the receiver and the node sends its audio to this (active) mode. */
  const localTx = $derived(isActive && !!app.node?.radio.rxActive);
  // A mode that holds a talkgroup per slot: one row per linked slot (TS1, TS2), each with its own Disconnect, detail and talker.
  // While the mode is active, both slots always have a row: linked, or not connected with the slot's remembered talkgroup.
  const views = $derived(isActive && sel !== 'echotest' && perSlotActive(info, st) ? slotViews(info, st) : []);

  // ---- Slot lines: what a slot listens to. A mode with statics reads "TS1 · Static TG 91" (Listening) or "TS2 · TG 92 Dynamic · Static TG 93" (TGIF: "TG 92 Linked"), never "Not connected" while logged in.
  const lineOn = $derived(isActive && sel !== 'echotest' && known);
  const staticTgs = (slot: number): number[] => [...new Set(statics.filter((x) => !slot || x.slot === slot).map((x) => x.tg))].sort((a, b) => a - b);
  const lineFor = (slot: number, tuned: Target | undefined, last: Target | undefined, state: ModeState | undefined) => slotLine({ slot, statics: staticTgs(slot), tuned, last, state, tgif: sel === 'tgif' });
  const sline = $derived(lineOn && !views.length ? lineFor(0, linked ? st?.target : undefined, info?.last, st?.state) : undefined);
  // Reconnect is never offered for a talkgroup known to be static, active or not (unknown statics: it is).
  const lastOk = $derived(canReconnect(info?.last, statics, rowsSlot ? (info?.last?.slot ?? 0) : 0));
  const levels = $derived(st?.levels ?? (sel === 'echotest' ? app.node?.echoTest : undefined));
</script>

<div class="space-y-3">
  {#if !app.node}
    <p class="py-10 text-center text-sm text-muted" role="status">Loading…</p>
  {:else}
    {#if hatSplit}<SlotCards />{/if}
    <section class="card space-y-3 p-3" aria-label="Modes" data-testid="modes">
      <div class="flex flex-wrap items-baseline gap-x-3 gap-y-0.5">
        <h2 class="text-base font-semibold">Modes</h2>
        <span class="min-w-0 text-xs text-muted" data-testid="active-line">{hatSplit ? ((app.node?.slots ?? []).filter((x) => x.active).map((x) => `${tsName(x.slot)}: ${modeTitle(x.active ?? '', app.modes)}`).join(' · ') || 'No mode is active. The radio is idle.') : active ? `Active: ${modeTitle(active, app.modes)}` : 'No mode is active. The radio is idle.'}</span>
        
          <button type="button" class="btn btn-sm ml-auto {editRow ? 'btn-accent-outline' : ''}" aria-pressed={editRow} data-testid="modes-edit" title="Show or hide modes in this row" onclick={() => (editRow = !editRow)}>{editRow ? 'Done' : 'Edit'}</button>
        
      </div>
      {#if editRow}<p class="text-xs text-muted" data-testid="modes-edit-help">Untick a mode to hide it from this row and the favorite and schedule pickers. Its settings, favorites and schedules stay.</p>{/if}
      <div class="flex flex-wrap gap-1.5" role="group" aria-label="Choose a mode" data-testid="mode-buttons">
        {#each rowModes as m (m.name)}
          {@const c = hatSplit ? modeChip(m, m.active ? m.name : '', m.status?.state) : modeChip(m, active, app.node.mode?.state)}
          {@const on = m.name === sel}
          {#if editRow}
            {@const vis = !hidden.includes(m.name)}
            <label class="btn !min-h-10 min-w-0 grow cursor-pointer gap-1.5 !px-2.5 sm:grow-0 {vis ? '' : 'opacity-60'}" data-mode={m.name} data-testid="mode-edit-item">
              <input type="checkbox" class="size-4 accent-[var(--accent)]" checked={vis} disabled={hideBusy} aria-label="Show {m.title || modeTitle(m.name)}" onchange={(e) => setHidden(m.name, !e.currentTarget.checked)} />
              <span class="font-medium">{m.title || modeTitle(m.name)}</span>
              {#if !vis}<span class="text-xs text-muted">Hidden</span>{/if}
            </label>
          {:else}
          <button type="button" class="btn !min-h-10 min-w-0 grow gap-1.5 !px-2.5 sm:grow-0 {on ? 'border-accent bg-accent/10 ring-1 ring-accent' : ''}" aria-pressed={on} data-mode={m.name} data-active={onHat(m.name)}
            title={m.configured ? '' : notReadyShort(m)} onclick={() => (picked = m.name)}>
            {#if onHat(m.name)}<Check size={14} strokeWidth={3} class="shrink-0 text-ok" aria-hidden="true" />{/if}{#if hatSplit && hostSlot(app.node, m.name)}<span class="badge !px-1.5 !py-0 text-[11px]" data-testid="mode-slot-badge">on {tsName(hostSlot(app.node, m.name))}</span>{/if}
            <span class="size-2 shrink-0 rounded-full {DOT[c.tone]}" aria-hidden="true"></span>
            <span class="font-medium">{m.title || modeTitle(m.name)}</span>
            <span class="text-xs {TXT[c.tone]}">{c.text}</span>
            {#if rfNotPassedText(m, preset, hat)}<span class="badge !px-1.5 !py-0 text-[11px] text-muted" data-testid="mode-rf-badge">{rfNotPassedText(m, preset, hat)}</span>{:else if needsVocoder(m, voc, preset)}<span class="badge border-warn !px-1.5 !py-0 text-[11px] text-warn" data-testid="mode-vocoder-badge">{vocoderBusy(voc) ? 'Installing vocoder…' : 'Needs vocoder'}</span>{/if}
          </button>
          {/if}
        {/each}
        {#if !editRow}<AddConnection onadded={(id) => (picked = id)} />{/if}
        {#if !editRow && hiddenList.length}
          <Menu label="{hiddenList.length} hidden {hiddenList.length === 1 ? 'mode' : 'modes'}" align="auto" btnClass="btn !min-h-10 gap-1 !px-2.5 text-xs text-muted" items={hiddenMenu}>
            {#snippet trigger()}<EyeOff size={13} aria-hidden="true" /><span data-testid="hidden-chip">+{hiddenList.length} hidden</span>{/snippet}
          </Menu>
          {#snippet hiddenMenu(close: () => void)}
            <div class="px-2 py-1 text-[11px] font-semibold uppercase tracking-wide text-muted">Hidden modes</div>
            {#each hiddenList as h (h.name)}
              <div class="flex items-center gap-2 rounded px-2 py-1 text-sm" data-testid="hidden-item" data-mode={h.name}>
                <span class="min-w-0 flex-1 truncate">{h.title || modeTitle(h.name)}</span>
                <button type="button" role="menuitem" class="btn btn-sm btn-accent-outline" disabled={hideBusy} onclick={() => { if (hiddenList.length === 1) close(); void setHidden(h.name, false); }}>Show</button>
              </div>
            {/each}
          {/snippet}
        {/if}
      </div>
      {#if outcome === 'unconfirmed' && pending}
        <p class="flex flex-wrap items-center gap-2 text-sm text-warn" role="status" data-testid="not-confirmed">Not confirmed: the node still reports {active ? modeTitle(active, app.modes) : 'no mode'}, not {pending.mode ? modeTitle(pending.mode, app.modes) : 'idle'}.
          <button type="button" class="text-xs underline hover:no-underline" onclick={() => { pending = null; }}>Dismiss</button></p>
      {/if}
    </section>

    {#if info}
      <VocoderBanner />
      <section class="card space-y-3 p-3" aria-label="{title} controls" data-testid="mode-panel" data-mode={sel}>
        <div class="flex flex-wrap items-center gap-2">
          <h2 class="text-base font-semibold">{title}</h2>
          {#if isActive}<span class="badge border-accent text-accent">Active</span>{#if hatSplit && selSlot}<span class="badge" data-testid="panel-slot-badge">on {tsName(selSlot)}</span>{/if}{/if}
          {#if isActive && st}{@const badge = stateBadge(st, nowMs)}<span class="badge {badge.cls}" data-testid="mode-state">{badge.text}</span>{/if}
          {#if info.configured}
            <span class="ml-auto flex flex-wrap gap-2">
              {#if sel === 'echotest'}
                <button class="btn btn-sm {isActive ? 'btn-bad-outline' : 'btn-primary'}" disabled={busy || (isActive && !canStop)} onclick={startStop}><Power size={13} aria-hidden="true" />{isActive ? 'Stop parrot' : 'Start parrot'}</button>
              {:else if isActive}
                <button class="btn btn-sm" disabled={busy || !canStop} onclick={stop} title="Make no mode active: the radio goes idle"><Unplug size={13} aria-hidden="true" />Stop {title}</button>
              {:else}
                <button class="btn btn-sm btn-accent-outline" disabled={busy} onclick={activate} title="Make {title} the node's active mode without connecting" data-testid="make-active">Make active</button>
              {/if}
            </span>
          {/if}
        </div>

        {#if sel === 'echotest'}
          <div class="space-y-1.5" data-testid="echo-codec">
            <div class="flex flex-wrap items-center gap-2">
              <label class="label !mb-0" for="echo-codec">Codec</label>
              <select id="echo-codec" class="input !min-h-9 !w-auto min-w-0 max-w-full py-1" value={codec} disabled={codecBusy} onchange={setCodec}>
                {#each codecOptions as o (o.value)}<option value={o.value}>{o.label}</option>{/each}
              </select>
            </div>
            {@render hideSwitch()}
            {#if ambeNote}
              <p class="text-xs text-warn" role="status" data-testid="echo-ambe-note">This codec needs the software AMBE vocoder. Until it is installed the playback is not coded. Install it in the <a class="underline hover:no-underline" href="#/modes?mode=dmr">DMR+ settings</a>.</p>
            {/if}
          </div>
        {/if}

        {#if !info.configured}
          <p class="text-sm text-muted" data-testid="not-ready-line">This mode is not ready. Open its settings below.</p>
        {:else}
          {#snippet talkerName(t: Talker)}<CallerButton get={followTalker(t, sel, perSlotActive(info, st), talkersNow)}><b class="font-mono">{t.callsign || (t.id ? `ID ${t.id}` : 'Someone')}</b></CallerButton>{#if t.name}{' · '}{t.name}{/if}{#if t.place}{' · '}<span class="text-muted">{t.place}</span>{/if}{/snippet}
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
                      {#if r && ln.disconnect}<button class="btn btn-sm btn-bad-outline shrink-0" disabled={busy} data-testid="slot-disconnect" aria-label="{ln.disconnect} on TS{v.slot}" onclick={() => disconnectSlot(v.slot)}><Unplug size={12} aria-hidden="true" />{ln.disconnect}</button>{/if}
                      {#if ln.reconnect && hasTarget(info)}{@const lt = ln.reconnect}<button type="button" class="btn btn-sm max-w-[50%] shrink-0 truncate" disabled={busy} data-testid="slot-reconnect" aria-label="{reconnectLabel(info, lt)} on TS{v.slot}" title="Connect {title} to {lt.id} on TS{v.slot} again" onclick={() => connect(lt.id, lt.name && lt.name !== lt.id ? lt.name : '', v.slot)}>{reconnectLabel(info, lt)}</button>{/if}
                    {:else if r}
                      <span class="text-[11px] uppercase tracking-wide text-muted">{targetTag(info)}</span>
                      <span class="min-w-0 truncate font-mono font-medium text-ok" data-testid="slot-target">{targetText(r.target)} · TS{r.slot}</span>
                      <button class="btn btn-sm btn-bad-outline shrink-0" disabled={busy} data-testid="slot-disconnect" aria-label="Disconnect {targetTag(info) === 'TG' ? 'TG ' : ''}{targetText(r.target)} on TS{r.slot}" onclick={() => disconnectSlot(r.slot)}><Unplug size={12} aria-hidden="true" />Disconnect</button>
                    {/if}
                  </div>
                  <div class="ml-auto flex min-w-0 max-w-full items-center gap-1.5 rounded border border-line bg-surface-2 px-3 py-1.5 text-sm {sr?.talker ? (slotLocal(sr) ? 'talk-live talk-local' : 'talk-live') : ''}" aria-live="polite" data-testid="slot-now-calling" data-live={sr?.talker ? (slotLocal(sr) ? 'local' : 'remote') : undefined}>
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
                  {#if hasTarget(info) && (ln ? ln.reconnect : canReconnect(v.last, statics, v.slot))}<button type="button" class="btn btn-sm max-w-[50%] shrink-0 truncate" disabled={busy} data-testid="slot-reconnect" aria-label="{reconnectLabel(info, v.last)} on TS{v.slot}" title="Connect {title} to {v.last.id} on TS{v.slot} again" onclick={() => v.last && connect(v.last.id, v.last.name && v.last.name !== v.last.id ? v.last.name : '', v.slot)}>{reconnectLabel(info, v.last)}</button>{/if}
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
                    {#if sline.disconnect}<button class="btn btn-sm btn-bad-outline shrink-0" disabled={busy} data-testid="disconnect" aria-label={sline.disconnect} onclick={disconnect}><Unplug size={12} aria-hidden="true" />{sline.disconnect}</button>{/if}
                  {:else if linked}
                    {#if !st?.target?.incoming}<span class="text-[11px] uppercase tracking-wide text-muted">{targetTag(info)}</span>{/if}
                    <span class="min-w-0 truncate font-mono font-medium text-ok" data-testid="linked-target">{targetLine(st?.target, info)}</span>
                    <button class="btn btn-sm btn-bad-outline shrink-0" disabled={busy} data-testid="disconnect" onclick={disconnect}><Unplug size={12} aria-hidden="true" />Disconnect</button>
                  {:else if isActive && st?.error}
                    <span class="text-danger" role="alert">{st.error}</span>
                  {:else}
                    <span class="text-muted">{isActive ? 'Not connected' : 'Not the active mode'}</span>
                  {/if}
                  {#if info.last && !linked && (sline ? sline.kind === 'idle' || sline.reconnect : lastOk)}
                    <span class="text-muted" aria-hidden="true">·</span>
                    <span class="text-xs text-muted" data-testid="last-tune">Last: <span class="font-mono">{targetLine(info.last, info)}</span></span>
                    {#if hasTarget(info) && (sline ? sline.reconnect : lastOk)}<button type="button" class="btn btn-sm max-w-[50%] shrink-0 truncate" disabled={busy} data-testid="reconnect" title="Connect {title} to {info.last.id} again" onclick={() => connect(info.last?.id ?? '', info.last?.name && info.last.name !== info.last.id ? info.last.name : '', info.last?.slot)}>{reconnectLabel(info, info.last)}</button>{/if}
                  {/if}
                </div>
              {/if}
              <div class="flex min-w-0 max-w-full items-center gap-1.5 rounded border border-line bg-surface-2 px-3 py-1.5 text-sm {localTx ? 'talk-live talk-local' : talker ? 'talk-live' : ''} {sel === 'echotest' ? '' : 'ml-auto'}" aria-live="polite" data-testid="mode-now-calling" data-live={localTx ? 'local' : talker ? 'remote' : undefined}>
                <span class="sr-only">Now calling</span>
                <Mic size={14} class="shrink-0 {localTx ? 'talk-mic text-accent' : talker ? 'talk-mic text-danger' : 'text-muted'}" aria-hidden="true" />
                {#if localTx}<span class="min-w-0 truncate" data-testid="mode-local-tx"><b>Local station</b> · sending to {modeTitle(active, app.modes)}</span>
                {:else if talker}<span class="min-w-0 truncate" data-testid="mode-talker">{@render talkerName(talker)}{#if slotted && slotName(talker.slot)}{' · '}<span class="text-muted" data-testid="talker-slot">{slotName(talker.slot)}</span>{/if}</span>
                {:else}<span class="text-muted">{isActive ? 'Nobody is talking' : '—'}</span>{/if}
              </div>
            </div>
            {/each}
            {#if !views.length && detailLine(sel, st, isActive)}<p class="break-words text-xs text-muted" data-testid="mode-detail">{detailLine(sel, st, isActive)}</p>{/if}
            {#if st?.selfcare?.phase !== 'updating' && selfcareLine(st, isActive, nowMs)}<p class="break-words text-xs {st?.selfcare?.phase === 'failed' ? 'text-danger' : 'text-muted'}" role="status" data-testid="mode-selfcare">{selfcareLine(st, isActive, nowMs)}</p>{/if}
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

          <!-- The picker card: where a target is chosen. -->
          {#if hasTarget(info)}
            <div data-testid="connect-card">
              <form class="space-y-1" onsubmit={(e) => { e.preventDefault(); void connect(); }} data-testid="connect-form">
                <label class="sr-only" for="mtarget">{targetLabel(info)}</label>
                <div class="flex flex-wrap items-stretch gap-1.5 md:flex-nowrap">
                  <div class="relative min-w-0 flex-1 basis-full md:basis-0">
                    <Search size={16} class="pointer-events-none absolute left-2.5 top-1/2 z-10 -translate-y-1/2 text-muted" aria-hidden="true" />
                    {#if kind === 'nodes'}
                      <NodePicker id="mtarget" bind:value={text} source={sel === 'echolink' ? 'echolink' : 'allstar'} testid="target-search" placeholder={targetPlaceholder(info)} onenter={() => connect()} onpick={pickNode} onpickecho={pickEcho} inputmode="text" inputClass="!min-h-10 !pl-9" />
                    {:else if kind === 'hosts'}
                      <NodePicker id="mtarget" bind:value={text} options={hosts} placeholder={targetPlaceholder(info)} label={(o) => `${o.value} ${o.name}`.trim()} onpickoption={pickHost} onenter={() => connect()} inputmode="text" inputClass="!min-h-10 !pl-9" />
                    {:else if kind === 'talkgroups'}
                      <NodePicker id="mtarget" bind:value={text} options={tgs} search={(q) => tgSearch(tgs, q)} placeholder={targetPlaceholder(info)} label={tgLabel} onpickoption={pickTG} onenter={() => connect()} testid="tg-search" inputmode="text" inputClass="!min-h-10 !pl-9" />
                    {:else}
                      <input id="mtarget" class="input font-mono !min-h-10 !pl-9" bind:value={text} autocomplete="off" inputmode="text" placeholder={targetPlaceholder(info)} />
                    {/if}
                  </div>
                  {#if sel === 'm17'}
                    <select class="input !min-h-10 !w-auto" bind:value={module} disabled={busy} aria-label="Module" title="The module (room) of the reflector" data-testid="m17-module">
                      {#each M17_MODULES as x (x)}<option value={x}>Module {x}</option>{/each}
                    </select>
                  {/if}
                  {#if slotted}
                    <div class="inline-flex shrink-0 overflow-hidden rounded border border-line" role="group" aria-label="Timeslot" title="The DMR timeslot to connect on" data-testid="slot-toggle">
                      {#each [1, 2] as n (n)}
                        <button type="button" class="min-h-10 px-3 text-sm font-medium {slot === n ? 'bg-accent/10 text-accent' : 'text-muted hover:bg-surface-2'}" aria-pressed={slot === n} data-slot={n} disabled={busy} onclick={() => (tsel = n as 1 | 2)}>TS{n}</button>
                      {/each}
                    </div>
                  {/if}
                  <button class="btn btn-primary !min-h-10 grow sm:grow-0" disabled={busy || !value}><Plug size={14} aria-hidden="true" />Connect</button>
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
                              {@const fi = r.fav ? favs.findIndex((x) => x.id === r.fav?.id) : -1}
                              {@const act = rowAction({ kind: r.kind, linked: !!lk })}
                              <!-- The row click is a mouse/touch convenience only: it forwards to the Connect button, which stays the keyboard and screen-reader path. -->
                              <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
                              <li class="flex flex-nowrap items-center gap-x-2 px-3 py-2 [&>button]:shrink-0 [&>span.btn]:shrink-0 [&>span.badge]:shrink-0 {act === 'connect' && !busy ? 'cursor-pointer hover:bg-surface-2' : ''}" onclick={rowClick} data-testid="tg-row" data-target={r.target} data-slot={r.slot || undefined} data-linked={!!lk} data-kind={r.kind}>
                                <span class="shrink-0 font-mono text-sm">{rowTag(r)}</span>
                                {#if rowsSlot && !splitOn}<span class="shrink-0 font-mono text-xs text-muted" data-testid="row-slot">TS{r.slot}</span>{/if}
                                <span class="min-w-0 flex-1 truncate text-xs text-muted" data-testid="row-name">{nm !== r.target ? nm : ''}</span>
                                {#if badge}<span class="badge {r.kind === 'static' ? BADGE.static : lk ? 'text-ok' : ''}" data-testid="row-badge">{badge}</span>{/if}
                                {#if lockShown && r.tg}
                                  <button type="button" class="btn btn-sm btn-icon {r.kind === 'static' ? 'border-accent text-accent' : ''}" disabled={!!lockOff(r)} aria-pressed={r.kind === 'static'} aria-describedby={lockOff(r) ? `lock-why-${r.slot}-${r.tg}` : undefined} data-testid="row-lock" aria-label="Static {rowTag(r)}{rowsSlot ? ` on TS${r.slot}` : ''}" title={lockTip(r)} onclick={() => toggleLock(r)}>{#if r.kind !== 'dynamic'}<Lock size={14} aria-hidden="true" />{:else}<LockOpen size={14} aria-hidden="true" />{/if}</button>{#if lockOff(r)}<span id="lock-why-{r.slot}-{r.tg}" class="sr-only">{lockOff(r)}</span>{/if}
                                {/if}
                                
                                  <button type="button" class="btn btn-sm btn-icon" disabled={busy} aria-pressed={!!r.fav} data-testid="row-star" aria-label="Favorite {rowTag(r)}{rowsSlot ? ` on TS${r.slot}` : ''}" title={r.fav ? 'Remove from the favorites' : 'Save as a favorite'} onclick={() => toggleStar(r)}>
                                    <Star size={14} class={r.fav ? 'fill-accent text-accent' : 'text-muted'} aria-hidden="true" /></button>
                                  {#if r.fav}
                                    {@const f = r.fav}
                                    <Menu label="Favorite {f.label || f.target}" btnClass="btn btn-sm btn-icon text-muted" items={menu}>
                                      {#snippet trigger()}<Ellipsis size={14} aria-hidden="true" />{/snippet}
                                    </Menu>
                                    {#snippet menu(close: () => void)}
                                      <button type="button" role="menuitem" class="block w-full rounded px-2 py-1 text-left text-sm hover:bg-surface-2" onclick={() => { close(); editing = f; dlg = true; }}>Edit</button>
                                      <button type="button" role="menuitem" class="block w-full rounded px-2 py-1 text-left text-sm hover:bg-surface-2" onclick={() => { close(); void pin(f); }}>{f.pinned ? 'Unpin from the dashboard' : 'Pin to the dashboard'}</button>
                                      <button type="button" role="menuitem" class="block w-full rounded px-2 py-1 text-left text-sm hover:bg-surface-2 disabled:opacity-50" disabled={fi === 0} onclick={() => { close(); void move(f, -1); }}>Move earlier</button>
                                      <button type="button" role="menuitem" class="block w-full rounded px-2 py-1 text-left text-sm hover:bg-surface-2 disabled:opacity-50" disabled={fi === favs.length - 1} onclick={() => { close(); void move(f, 1); }}>Move later</button>
                                      <button type="button" role="menuitem" class="block w-full rounded px-2 py-1 text-left text-sm text-danger hover:bg-danger/10" onclick={() => { close(); delFav = f; delOpen = true; }}>Remove</button>
                                    {/snippet}
                                  {/if}
                                  {#if act === 'none'}<span class="btn btn-sm invisible" aria-hidden="true">Connect</span>
                                  {:else if act === 'disconnect'}<button type="button" class="btn btn-sm btn-bad-outline" disabled={busy} data-testid="row-disconnect" aria-label="Disconnect {rowTag(r)}{rowsSlot ? ` on TS${r.slot}` : ''}" onclick={() => (views.length ? disconnectSlot(r.slot) : disconnect())}><Unplug size={12} aria-hidden="true" />Disconnect</button>
                                  {:else}<button type="button" class="btn btn-sm btn-accent-outline" disabled={busy} data-testid="row-connect" aria-label="Connect {title} to {rowTag(r)}{rowsSlot ? ` on TS${r.slot}` : ''}" onclick={() => connect(r.target, nm && nm !== r.target ? nm : '', r.slot || undefined)}>Connect</button>{/if}
                                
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
                  {#if rowsSlot}<label class="flex items-center gap-1.5 text-xs text-muted"><input type="checkbox" checked={splitPref} onchange={(e) => setSplit(e.currentTarget.checked)} data-testid="split-ts" />Split by timeslot</label>{/if}
                  {#if bmTrack && bmSt}<button type="button" class="btn btn-sm" disabled={lockBusy || !bmSt.keySet} data-testid="bm-drop" title={bmSt.keySet ? 'Drop the dynamic talkgroups' : BM_NO_KEY} onclick={dropDynamics}>Drop dynamics</button>{/if}
                  <button class="btn btn-sm" data-testid="fav-add" onclick={() => { editing = null; dlg = true; }}><Plus size={13} aria-hidden="true" />Add</button>
                </span>
              </div>
              {#if bmTrack && bmSt && !bmSt.keySet}
                <p class="mb-1 text-xs text-muted" data-testid="bm-key-prompt">{BM_NO_KEY} <button type="button" class="underline hover:no-underline" onclick={revealBmKey}>Set API key</button></p>
              {/if}
              {#if bmTrack && (bmShared.err || bmSt?.error)}<p class="mb-1 text-xs {bmShared.err ? 'text-danger' : 'text-warn'}" role="status" data-testid="bm-error">{bmShared.err || bmSt?.error}</p>{/if}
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
              {#if splitOn}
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
                  {#each recent as t (t)}<button type="button" class="btn btn-sm font-mono" onclick={() => (text = t)}>{t}</button>{/each}
                </div>
              </div>
            {/if}
          {/if}
        {/if}
      </section>
      {#if sel !== 'echotest'}
        <!-- The mode's settings: their own collapsible card below the mode card. A mode that is not ready opens it. -->
        <section id="mode-settings-card" class="card p-0" aria-label="{title} settings" data-testid="settings-section" data-mode={sel}>
          <button type="button" class="flex min-h-10 w-full items-center gap-2 px-3 text-left text-sm font-medium" aria-expanded={settingsOpen} aria-controls={settingsOpen ? 'mode-settings' : undefined} data-testid="settings-toggle" onclick={() => (openFor[sel] = !settingsOpen)}>
            {#if settingsOpen}<ChevronDown size={16} aria-hidden="true" />{:else}<ChevronRight size={16} aria-hidden="true" />{/if}
            <span>{title} settings</span>
            {#if hidden.includes(sel)}<span class="badge text-muted" data-testid="hidden-badge">Hidden</span>{/if}
            {#if !info.configured}<span class="badge text-muted">Set up</span>{:else if rfNotPassedText(info, preset, hat)}<span class="badge text-muted" data-testid="rf-badge">{rfNotPassedText(info, preset, hat)}</span>{:else if vocNeeded}<span class="badge border-warn text-warn">{vocoderBusy(voc) ? 'Installing vocoder…' : 'Needs vocoder'}</span>{/if}
          </button>
          {#if settingsOpen}
            <div id="mode-settings" class="border-t border-line p-3">
              {@render hideSwitch()}
              {#key sel}<ModeSettings {info} vocoder={voc} {preset} onvocoder={setVocoder} />{/key}
            </div>
          {/if}
        </section>
      {/if}
    {/if}
  {/if}
  <Footer />
</div>

{#snippet hideSwitch()}
  <div class="mb-3 flex items-center gap-2 text-sm" data-testid="hide-switch">
    <Toggle checked={hidden.includes(sel)} disabled={hideBusy} label="Hide {title}" onchange={(v) => setHidden(sel, v)} />
    <span>Hide this mode<span class="block text-xs text-muted">{hidden.includes(sel) ? `${title} is hidden from the Modes row and the pickers${isActive ? ' (it shows while active)' : ''}.` : 'Remove it from the Modes row and the pickers. Settings, favorites and schedules stay.'}</span></span>
  </div>
{/snippet}

<FavoriteDialog bind:open={dlg} fav={editing} initialMode={sel} initialTarget={value} />
<Confirm bind:open={delOpen} title="Remove favorite" message="Remove {delFav?.label || delFav?.target || ''} from the favorites?" confirmLabel="Remove" onconfirm={remove} />
<SlotPickDialog bind:open={pickOpen} mode={sel} options={pickOptions} onpick={(n) => pickThen?.(n)} />
