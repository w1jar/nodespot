<script lang="ts">
  // Modes: one row of buttons for every mode (AllStar, EchoLink, BM, DMR+, TGIF, YSF, P25, NXDN, M17, echo test). A button
  // shows that mode below; making it the node's active mode is a separate, explicit action. Below: its status, the connect
  // box (with lists or a node search), favorites with pins for the dashboard, and the mode's settings, inline.
  import { api } from '../lib/api';
  import { router } from '../lib/router.svelte';
  import { app, canOperate, isAdmin, refreshFavorites, refreshModes } from '../lib/store.svelte';
  import { toast, toastError } from '../lib/toast.svelte';
  import {
    CONFIRM_MS, defaultFavName, defaultSlot, effectiveSlot, favoriteSub, favoriteTargetText, hasSlots, perSlotActive, slotViews, slotFor, slotLocal, slotName, slotSuffix, targetLine, favoriteActiveAny, favoriteBlock, favoritesInOrder, findFavorite, hasTarget, linkStatsText, linkStatsTitle, linkedTargets, m17Split, modeChip, modeTitle, movedIds,
    needsVocoder, rfNotPassedText, notReadyShort, pendingOutcome, pickerKind, recentTargets, M17_MODULES, sortModes, stateText, targetBody, targetPlaceholder, targetText, targetValue,
    validFavName, vocoderBusy, targetLabel, targetTag, ECHO_CODECS, echoCodec, echoCodecValues, visibleModes, hiddenModes, toggleHidden, detailLine, radioLine, radioWarning, noteLine, inboundText, refusedText,
  } from '../lib/modes';
  import { settings } from '../lib/settings.svelte';
  import { bmKey, revealBmKey } from '../lib/bmkey.svelte';
  import { bmShared, loadBM, setBM, trackBM } from '../lib/bmstate.svelte';
  import { dmrDuplex, dmrKeepLabel, dmrKeepText, dmrRowGroup, dmrSlot, dmrStaticAvailable, isDmrStatic } from '../lib/dmr';
  import { alsoStatic, alsoStaticText, isPinned, keepAvailable, keepLabel, keepText, rowGroup } from '../lib/bm';
  import Toggle from './Toggle.svelte';
  import VocoderBanner from './VocoderBanner.svelte';
  import { setVocoder, trackVocoder, vocoder } from '../lib/vocoder.svelte';
  import EyeOff from '@lucide/svelte/icons/eye-off';
  import type { Pending } from '../lib/modes';
  import type { EchoStation, Favorite, HostItem, HostList, NodeInfo, Talker, Target } from '../lib/types';
  import FavoriteDialog from './FavoriteDialog.svelte';
  import Confirm from './Confirm.svelte';
  import Dialog from './Dialog.svelte';
  import Footer from './Footer.svelte';
  import Menu from './Menu.svelte';
  import ModeSettings from './ModeSettings.svelte';
  import BrandMeisterCard from './BrandMeisterCard.svelte';
  import DmrStaticsCard from './DmrStaticsCard.svelte';
  import NodePicker from './NodePicker.svelte';
  import { emptyListNote, tgLabel, tgName, tgSearch } from '../lib/hostlists';
  import { loadTGList, tgItems } from '../lib/tglists.svelte';
  import PinFace from './PinFace.svelte';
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

  const op = $derived(canOperate());
  const admin = $derived(isAdmin());
  const list = $derived(sortModes(app.modes));
  const active = $derived(app.node?.active ?? '');
  // Hidden modes (Settings.hiddenModes) leave the row unless active; "Edit" shows them all with a show/hide checkbox.
  const hidden = $derived(settings.hiddenModes ?? []);
  const shown = $derived(visibleModes(list, hidden, active));
  const hiddenList = $derived(hiddenModes(list, hidden, active));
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
  const isActive = $derived(!!sel && sel === active);
  const st = $derived(isActive ? app.node?.mode : info?.status);
  const linked = $derived(isActive && (st?.state === 'connected' || st?.state === 'connecting') && !!st?.target);
  const kind = $derived(pickerKind(info));
  const title = $derived(info?.title || modeTitle(sel));
  /** The noun of the picker card's heading: node, reflector or talkgroup. */
  const pickNoun = $derived(/talkgroup/i.test(targetLabel(info)) ? 'talkgroup' : /reflector/i.test(targetLabel(info)) ? 'reflector' : 'node');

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
  async function run(fn: () => Promise<unknown>, ok: string, expected?: string) {
    if (busy) return;
    busy = true;
    if (expected !== undefined && expected !== active) expect(expected);
    try { await fn(); toast(ok); } catch (e) { pending = null; toastError(e); } finally { busy = false; }
  }

  // ---- The connect box.
  let text = $state(''), module = $state('C'), pickedName = $state('');
  $effect(() => { void sel; text = ''; pickedName = ''; tsel = null; });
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
    const s = sel === 'm17' ? m17Split(o.value) : null;
    if (s) { text = s.reflector; module = s.module; }
  }
  function pickTG(o: HostItem) { pickedName = o.name; }
  function pickNode(i: NodeInfo) { pickedName = i.callsign || ''; }
  function pickEcho(e: EchoStation) { pickedName = e.location || ''; }
  /** A warning toast when an AMBE mode was just selected and the vocoder is missing or installing. */
  function noVoiceWarning() { if (admin && needsVocoder(info, voc, preset)) toast('Connected, but no voice until the AMBE vocoder is installed.', 'info', 7000); }
  const connect = (t = value, name = pickedName, sl: number | undefined = slot) => {
    if (!t) { toast(sel === 'm17' ? 'Enter a reflector such as M17-XXX' : 'Enter a target', 'error'); return; }
    const s = slotFor(info, sl); // a single-slot connection sends none
    return run(async () => { await api.select(sel, targetBody(t, { ...(name ? { name } : {}), ...(s ? { slot: s } : {}) })); text = ''; noVoiceWarning(); }, `${title}: connecting to ${t}${s ? ` on TS${s}` : ''}`, sel);
  };
  const activate = () => run(async () => { await api.select(sel); noVoiceWarning(); }, `${title} is active`, sel);
  const startStop = () => (isActive ? run(() => api.select(''), 'Parrot stopped', '') : activate());
  const stop = () => run(() => api.select(''), 'No mode is active', '');
  // A disconnect can come back with a notice (BrandMeister would not remove a static talkgroup); the disconnect itself went through.
  async function disconnectCall(slot?: number) {
    const r = await api.disconnect(slot);
    if (r.notice) toast(r.notice, 'error', 9000);
    if (keep) void loadBM();
  }
  const disconnect = () => run(() => disconnectCall(), 'Disconnected');
  const disconnectSlot = (n: number) => run(() => disconnectCall(n), `Disconnected TS${n}`);
  async function tap(f: Favorite) { await connect(f.target, f.label !== f.target ? f.label : '', effectiveSlot(f.slot)); }

  const recent = $derived(recentTargets(app.heard, app.nowcalling?.recent ?? [], sel).filter((t) => !app.favorites.some((f) => f.mode === sel && f.target === t)));
  const favs = $derived(favoritesInOrder(app.favorites, sel));

  // ---- Favorites: the star saves the typed target (else the one linked now); pin shows it on the dashboard.
  const current = $derived(value || (linked ? st?.target?.id ?? '' : ''));
  const currentName = $derived(value ? pickedName : st?.target?.name || (kind === 'talkgroups' ? tgName(tgs, st?.target?.id ?? '') : ''));
  // With both slots the same target on TS1 and TS2 are two favorites: the star is for the slot being tuned (or the linked one).
  const curSlot = $derived(slotted ? (value ? slot : effectiveSlot(st?.target?.slot)) : undefined);
  const starred = $derived(current ? findFavorite(app.favorites, sel, current, curSlot) : undefined);
  const block = $derived(favoriteBlock(app.favorites, sel, current, curSlot));
  let starOpen = $state(false), starName = $state('');
  function openStar() { if (block) return; starName = currentName ? defaultFavName(current, currentName, kind === 'talkgroups' ? tgName(tgs, current) : '') : ''; starOpen = true; }
  const starOk = $derived(starName.trim() === '' || validFavName(starName) !== null);
  async function saveStar(e: Event) {
    e.preventDefault();
    if (!starOk) return;
    busy = true;
    try { await api.addFavorite({ mode: sel, target: current, label: starName.trim() || undefined, slot: curSlot }); await refreshFavorites(); toast('Favorite saved'); starOpen = false; } catch (x) { toastError(x); } finally { busy = false; }
  }
  let dlg = $state(false), editing = $state<Favorite | null>(null), delFav = $state<Favorite | null>(null), delOpen = $state(false);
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
  const ambeNote = $derived(admin && sel === 'echotest' && codec === 'ambe' && needsVocoder(info, voc));
  async function setCodec(ev: Event) {
    const el = ev.currentTarget as HTMLSelectElement, v = el.value;
    if (codecBusy || v === codec) return;
    codecBusy = true;
    try {
      await api.saveMode('echotest', { values: echoCodecValues(info, v) });
      await refreshModes();
      toast(`Parrot codec: ${ECHO_CODECS.find((o) => o.value === v)?.label ?? v}. The next recording uses it.`);
    } catch (e) { el.value = codec; toastError(e); } finally { codecBusy = false; }
  }
  // ---- The settings section: collapsible; a mode that is not ready opens it.
  let openFor = $state<Record<string, boolean>>({});
  const preset = $derived(app.node?.radio.preset);
  const hat = $derived(app.node?.radio.hatMode);
  const vocNeeded = $derived(admin && needsVocoder(info, voc, preset));
  // The BrandMeister card's "Set API key" link opens the BrandMeister settings; the key block then opens Advanced and scrolls to itself.
  $effect(() => { bmKey.reveal; if (bmKey.pending) openFor.bm = true; });
  const settingsOpen = $derived(openFor[sel] ?? (!!info && (!info.configured || vocNeeded)));

  // The software AMBE vocoder: an install is a helper job; the shared store polls until it ends.
  $effect(() => { if (admin) return trackVocoder(); });

  const DOT = { ok: 'bg-ok', err: 'bg-danger', warn: 'bg-warn', off: 'bg-muted', unset: 'bg-muted/40' } as const;
  const TXT = { ok: 'text-ok', err: 'text-danger', warn: 'text-warn', off: 'text-muted', unset: 'text-muted' } as const;
  const talker = $derived(isActive ? st?.talker : undefined);
  /** A local station is transmitting into the receiver and the node sends its audio to this (active) mode. */
  const localTx = $derived(isActive && !!app.node?.radio.rxActive);
  // A mode that holds a talkgroup per slot: one row per linked slot (TS1, TS2), each with its own Disconnect, detail and talker.
  // While the mode is active, both slots always have a row: linked, or not connected with the slot's remembered talkgroup.
  const views = $derived(isActive && sel !== 'echotest' && perSlotActive(info, st) ? slotViews(info, st) : []);

  // ---- Static toggles: on BrandMeister over Homebrew with a talkgroup per slot, a linked row can make its talkgroup a static of BrandMeister's profile
  // (the profile is the truth; connecting, favorites and schedules stay dynamic). The state is shared with the SelfCare card (bmstate).
  const keep = $derived(keepAvailable(info, admin) && views.length > 0);
  $effect(() => {
    if (!keep) return;
    bmKey.version; // the key was saved or removed in the settings
    return trackBM();
  });
  const bmSt = $derived(bmShared.st);
  const bmTgs = $derived(keep ? tgItems('bm') : []);
  $effect(() => { if (keep) loadTGList('bm'); });
  let keepBusy = $state<Record<number, boolean>>({}), keepErr = $state<Record<number, string>>({});
  async function toggleKeep(slot: number, tg: number, pinned: boolean) {
    if (keepBusy[slot]) return;
    keepBusy[slot] = true;
    keepErr[slot] = '';
    try {
      setBM(await (pinned ? api.bmRemoveStatic(slot, tg) : api.bmAddStatic(slot, tg)));
      toast(pinned ? `TG ${tg} is no longer static on TS${slot}` : `TG ${tg} is static on TS${slot}`);
    } catch (e) { keepErr[slot] = e instanceof Error ? e.message : 'Cannot reach the server'; } finally { keepBusy[slot] = false; }
  }
  // ---- DMR+ has no API: the Static button saves the talkgroup in the node's settings, and the node logs in again with it in the login OPTIONS (the link drops for a moment).
  const dmrKeep = $derived(dmrStaticAvailable(info, admin));
  let dmrBusy = $state(false), dmrErr = $state('');
  async function toggleDmr(slot: number, tg: number, on: boolean) {
    if (dmrBusy) return;
    dmrBusy = true;
    dmrErr = '';
    const duplex = dmrDuplex(info);
    try {
      await (on ? api.dmrRemoveStatic(slot, tg) : api.dmrAddStatic(slot, tg));
      await refreshModes();
      toast(on ? `TG ${tg} is no longer static${duplex ? ` on TS${slot}` : ''}` : `TG ${tg} is static${duplex ? ` on TS${slot}` : ''}`);
    } catch (e) { dmrErr = e instanceof Error ? e.message : 'Cannot reach the server'; } finally { dmrBusy = false; }
  }
  const levels = $derived(st?.levels ?? (sel === 'echotest' ? app.node?.echoTest : undefined));
</script>

<div class="space-y-3">
  {#if !app.node}
    <p class="py-10 text-center text-sm text-muted" role="status">Loading…</p>
  {:else}
    <section class="card space-y-3 p-3" aria-label="Modes" data-testid="modes">
      <div class="flex flex-wrap items-baseline gap-x-3 gap-y-0.5">
        <h2 class="text-base font-semibold">Modes</h2>
        <span class="min-w-0 text-xs text-muted" data-testid="active-line">{active ? `Active: ${modeTitle(active, app.modes)}` : 'No mode is active. The radio is idle.'}</span>
        {#if admin}
          <button type="button" class="btn btn-sm ml-auto {editRow ? 'btn-accent-outline' : ''}" aria-pressed={editRow} data-testid="modes-edit" title="Show or hide modes in this row" onclick={() => (editRow = !editRow)}>{editRow ? 'Done' : 'Edit'}</button>
        {/if}
      </div>
      {#if editRow}<p class="text-xs text-muted" data-testid="modes-edit-help">Untick a mode to hide it from this row and the favorite and schedule pickers. Its settings, favorites and schedules stay.</p>{/if}
      <div class="flex flex-wrap gap-1.5" role="group" aria-label="Choose a mode" data-testid="mode-buttons">
        {#each rowModes as m (m.name)}
          {@const c = modeChip(m, active, app.node.mode?.state)}
          {@const on = m.name === sel}
          {#if editRow}
            {@const vis = !hidden.includes(m.name)}
            <label class="btn !min-h-10 min-w-0 grow cursor-pointer gap-1.5 !px-2.5 sm:grow-0 {vis ? '' : 'opacity-60'}" data-mode={m.name} data-testid="mode-edit-item">
              <input type="checkbox" class="size-4 accent-[var(--accent)]" checked={vis} disabled={hideBusy} aria-label="Show {m.title || modeTitle(m.name)}" onchange={(e) => setHidden(m.name, !e.currentTarget.checked)} />
              <span class="font-medium">{m.title || modeTitle(m.name)}</span>
              {#if !vis}<span class="text-xs text-muted">Hidden</span>{/if}
            </label>
          {:else}
          <button type="button" class="btn !min-h-10 min-w-0 grow gap-1.5 !px-2.5 sm:grow-0 {on ? 'border-accent bg-accent/10 ring-1 ring-accent' : ''}" aria-pressed={on} data-mode={m.name} data-active={m.name === active}
            title={m.configured ? '' : notReadyShort(m)} onclick={() => (picked = m.name)}>
            {#if m.name === active}<Check size={14} strokeWidth={3} class="shrink-0 text-ok" aria-hidden="true" />{/if}
            <span class="size-2 shrink-0 rounded-full {DOT[c.tone]}" aria-hidden="true"></span>
            <span class="font-medium">{m.title || modeTitle(m.name)}</span>
            <span class="text-xs {TXT[c.tone]}">{c.text}</span>
            {#if rfNotPassedText(m, preset, hat)}<span class="badge !px-1.5 !py-0 text-[11px] text-muted" data-testid="mode-rf-badge">{rfNotPassedText(m, preset, hat)}</span>{:else if admin && needsVocoder(m, voc, preset)}<span class="badge border-warn !px-1.5 !py-0 text-[11px] text-warn" data-testid="mode-vocoder-badge">{vocoderBusy(voc) ? 'Installing vocoder…' : 'Needs vocoder'}</span>{/if}
          </button>
          {/if}
        {/each}
        {#if !editRow && admin && hiddenList.length}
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
          {#if isActive}<span class="badge border-accent text-accent">Active</span>{/if}
          {#if isActive && st}<span class="badge {st.state === 'connected' ? 'text-ok' : st.state === 'error' ? 'text-danger' : 'text-warn'}">{stateText(st.state)}</span>{/if}
          {#if op && info.configured}
            <span class="ml-auto flex flex-wrap gap-2">
              {#if sel === 'echotest'}
                <button class="btn btn-sm {isActive ? 'btn-bad-outline' : 'btn-primary'}" disabled={busy} onclick={startStop}><Power size={13} aria-hidden="true" />{isActive ? 'Stop parrot' : 'Start parrot'}</button>
              {:else if isActive}
                <button class="btn btn-sm" disabled={busy} onclick={stop} title="Make no mode active: the radio goes idle"><Unplug size={13} aria-hidden="true" />Stop {title}</button>
              {:else}
                <button class="btn btn-sm btn-accent-outline" disabled={busy} onclick={activate} title="Make {title} the node's active mode without connecting" data-testid="make-active">Make active</button>
              {/if}
            </span>
          {/if}
        </div>

        {#if sel === 'echotest' && admin}
          <div class="space-y-1.5" data-testid="echo-codec">
            <div class="flex flex-wrap items-center gap-2">
              <label class="label !mb-0" for="echo-codec">Codec</label>
              <select id="echo-codec" class="input !min-h-9 !w-auto min-w-0 max-w-full py-1" value={codec} disabled={codecBusy} onchange={setCodec}>
                {#each ECHO_CODECS as o (o.value)}<option value={o.value}>{o.label}</option>{/each}
              </select>
            </div>
            {@render hideSwitch()}
            {#if ambeNote}
              <p class="text-xs text-warn" role="status" data-testid="echo-ambe-note">The AMBE codec needs the software AMBE vocoder. Until it is installed the playback is not coded. Install it in the <a class="underline hover:no-underline" href="#/modes?mode=dmr">DMR+ settings</a>.</p>
            {/if}
          </div>
        {/if}

        {#if !info.configured}
          <p class="text-sm text-muted" data-testid="not-ready-line">{#if admin}This mode is not ready. Open its settings below.{:else}This mode is not set up yet. Ask an administrator.{/if}</p>
        {:else}
          {#snippet talkerName(t: Talker)}<b class="font-mono">{t.callsign || (t.id ? `ID ${t.id}` : 'Someone')}</b>{#if t.name}{' · '}{t.name}{/if}{#if t.place}{' · '}<span class="text-muted">{t.place}</span>{/if}{/snippet}
          <!-- Status: a slim strip (not a control): what it is linked to, who is talking, the counters, the echo test report. -->
          <div class="space-y-0.5 px-0.5" data-testid="mode-status">
            {#each views as v (v.slot)}
              {@const r = v.linked}
              {#if r}
              <div class="space-y-0.5" data-testid="slot-row" data-slot={r.slot}>
                <div class="flex flex-wrap items-center justify-between gap-x-4 gap-y-1">
                  <div class="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-sm">
                    <span class="text-[11px] uppercase tracking-wide text-muted">{targetTag(info)}</span>
                    <span class="min-w-0 truncate font-mono font-medium text-ok" data-testid="slot-target">{targetText(r.target)} · TS{r.slot}</span>
                    {#if op}<button class="btn btn-sm btn-bad-outline shrink-0" disabled={busy} data-testid="slot-disconnect" aria-label="Disconnect TS{r.slot}" onclick={() => disconnectSlot(r.slot)}><Unplug size={12} aria-hidden="true" />Disconnect</button>{/if}
                    {@render dmrKeepBtn(r.slot, r.target)}
                    {#if keep && bmSt && rowGroup(r.target)}
                      {@const tg = rowGroup(r.target)}
                      {@const pinned = isPinned(bmSt, r.slot, tg)}
                      <button type="button" class="btn btn-sm shrink-0 {pinned ? 'border-accent text-accent' : ''}" disabled={!bmSt.keySet || keepBusy[r.slot]} data-testid="slot-keep" aria-pressed={pinned} aria-label={keepLabel(r.slot, tg, pinned)} title={keepLabel(r.slot, tg, pinned)} onclick={() => toggleKeep(r.slot, tg, pinned)}>{#if pinned}<Lock size={12} aria-hidden="true" />{:else}<LockOpen size={12} aria-hidden="true" />{/if}{keepText(r.detail, pinned)}</button>
                      {#if !bmSt.keySet}<button type="button" class="text-xs underline hover:no-underline" data-testid="slot-keep-key" onclick={revealBmKey}>Set API key</button>{/if}
                    {/if}
                  </div>
                  <div class="ml-auto flex min-w-0 max-w-full items-center gap-1.5 rounded border border-line bg-surface-2 px-3 py-1.5 text-sm {r.talker ? (slotLocal(r) ? 'talk-live talk-local' : 'talk-live') : ''}" aria-live="polite" data-testid="slot-now-calling" data-live={r.talker ? (slotLocal(r) ? 'local' : 'remote') : undefined}>
                    <span class="sr-only">Now calling on TS{r.slot}</span>
                    <Mic size={14} class="shrink-0 {r.talker ? (slotLocal(r) ? 'talk-mic text-accent' : 'talk-mic text-danger') : 'text-muted'}" aria-hidden="true" />
                    {#if r.talker}<span class="min-w-0 truncate" data-testid="slot-talker">{@render talkerName(r.talker)}</span>{:else}<span class="text-muted">Nobody is talking</span>{/if}
                  </div>
                </div>
                {#if keep && bmSt && rowGroup(r.target)}
                  {#if keepErr[r.slot]}<p class="break-words text-xs text-danger" role="alert" data-testid="slot-keep-error">{keepErr[r.slot]}</p>{/if}
                  {#if bmSt.keySet}
                    {@const also = alsoStaticText(alsoStatic(bmSt, r.slot, rowGroup(r.target)), (t) => tgName(bmTgs, t))}
                    {#if also}<p class="break-words text-xs text-muted" data-testid="slot-also-static">{also}</p>{/if}
                  {/if}
                {/if}
                {#if r.state !== 'connected' && r.detail?.trim()}<p class="break-words text-xs {r.state === 'error' ? 'text-danger' : 'text-muted'}" data-testid="slot-detail">{r.detail}</p>{/if}
              </div>
              {:else}
              <div class="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm" data-testid="slot-row" data-slot={v.slot} data-linked="false">
                <span class="text-muted" data-testid="slot-unlinked">Not connected · TS{v.slot}</span>
                {#if v.last}
                  <span class="text-muted" aria-hidden="true">·</span>
                  <span class="text-xs text-muted" data-testid="last-tune">Last: <span class="font-mono">{targetTag(info) === 'TG' ? 'TG ' : ''}{targetText(v.last)}</span></span>
                  {#if op && hasTarget(info)}<button type="button" class="btn btn-sm shrink-0" disabled={busy} data-testid="slot-reconnect" aria-label="Reconnect TS{v.slot} to {v.last.id}" title="Connect {title} to {v.last.id} on TS{v.slot} again" onclick={() => v.last && connect(v.last.id, v.last.name && v.last.name !== v.last.id ? v.last.name : '', v.slot)}>Reconnect</button>{/if}
                {/if}
              </div>
              {/if}
            {:else}
            <div class="flex flex-wrap items-center justify-between gap-x-4 gap-y-1">
              {#if sel !== 'echotest'}
                <div class="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-sm">
                  {#if linked}
                    {#if !st?.target?.incoming}<span class="text-[11px] uppercase tracking-wide text-muted">{targetTag(info)}</span>{/if}
                    <span class="min-w-0 truncate font-mono font-medium text-ok" data-testid="linked-target">{targetLine(st?.target, info)}</span>
                    {#if op}<button class="btn btn-sm btn-bad-outline shrink-0" disabled={busy} onclick={disconnect}><Unplug size={12} aria-hidden="true" />Disconnect</button>{/if}
                    {@render dmrKeepBtn(st?.target?.slot ?? defaultSlot(info), st?.target)}
                  {:else if isActive && st?.error}
                    <span class="text-danger" role="alert">{st.error}</span>
                  {:else}
                    <span class="text-muted">{isActive ? 'Not connected' : 'Not the active mode'}</span>
                  {/if}
                  {#if info.last && !linked}
                    <span class="text-muted" aria-hidden="true">·</span>
                    <span class="text-xs text-muted" data-testid="last-tune">Last: <span class="font-mono">{targetLine(info.last, info)}</span></span>
                    {#if op && hasTarget(info)}<button type="button" class="btn btn-sm shrink-0" disabled={busy} data-testid="reconnect" title="Connect {title} to {info.last.id} again" onclick={() => connect(info.last?.id ?? '', info.last?.name && info.last.name !== info.last.id ? info.last.name : '', info.last?.slot)}>Reconnect</button>{/if}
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
            {#if dmrErr && dmrKeep}<p class="break-words text-xs text-danger" role="alert" data-testid="dmr-keep-error">{dmrErr}</p>{/if}
            {#if !views.length && detailLine(sel, st, isActive)}<p class="break-words text-xs text-muted" data-testid="mode-detail">{detailLine(sel, st, isActive)}</p>{/if}
            {#if noteLine(st, isActive)}<p class="break-words text-xs text-warn" role="status" data-testid="mode-note">{noteLine(st, isActive)}</p>{/if}
            {#if radioLine(info)}<p class="break-words text-xs text-muted" data-testid="mode-radio">{radioLine(info)}</p>{/if}
            {#if radioWarning(info)}<p class="text-xs text-warn" data-testid="mode-radio-warning">{radioWarning(info)}</p>{/if}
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
          {#if op && hasTarget(info)}
            <div class="rounded-md border border-accent/40 bg-surface p-3 sm:p-4" data-testid="connect-card">
              <h3 class="mb-2 text-base font-semibold">Connect to a {pickNoun}</h3>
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
                  <button type="button" class="btn btn-icon !min-h-10 !w-10 !px-0 {starred ? 'border-accent' : ''}" disabled={busy || !!block} aria-pressed={!!starred} data-testid="star"
                    aria-label={starred ? 'Already a favorite' : 'Save the target as a favorite'} title={block || 'Save the target as a favorite'} onclick={openStar}>
                    <Star size={16} class={starred ? 'fill-accent text-accent' : 'text-muted'} aria-hidden="true" /></button>
                </div>
                {#if kind === 'hosts' && hostLists[sel] && !hostLists[sel].items.length}
                  <p class="text-xs text-warn" role="status" data-testid="hosts-empty">{emptyListNote(sel, sel.toUpperCase())}{#if admin}{' '}<a class="underline" href="#/settings/station/hostlists">Open it</a>{/if}</p>
                {/if}
                {#if info.targetHelp}<p class="text-xs text-muted">{info.targetHelp}{#if !isActive}{' '}Connecting makes {title} the active mode.{/if}</p>{/if}
              </form>
            </div>
          {/if}

          <!-- Favorites of this mode. -->
          {#if hasTarget(info)}
            <div>
              <div class="mb-1 flex items-center gap-2">
                <h3 class="text-[11px] font-semibold uppercase tracking-wide text-muted">Favorites</h3>
                {#if op}<button class="btn btn-sm ml-auto" onclick={() => { editing = null; dlg = true; }}><Plus size={13} aria-hidden="true" />Add</button>{/if}
              </div>
              {#if favs.length === 0}
                <p class="text-sm text-muted">No favorites for {title} yet.{#if op}{' '}Save a target with the star, or press Add.{/if}</p>
              {:else}
                <div class="flex flex-wrap gap-2" role="group" aria-label="Favorites for {title}" data-testid="favorites">
                  {#each favs as f, i (f.id)}
                    {@const here = favoriteActiveAny(f, active, linkedTargets(app.node.mode))}
                    <span class="inline-flex max-w-full items-stretch" data-active={here}>
                      {#if op}
                        <button type="button" class="btn btn-pin min-w-0 border-accent/50 {here ? 'bg-accent/10' : ''} rounded-r-none" disabled={busy} title="Connect {title} to {f.target}{slotSuffix(f.slot)}" aria-label="Connect {title} to {f.label || f.target}{slotSuffix(f.slot)}" onclick={() => tap(f)}>
                          <PinFace active={here} label={f.label || f.target} sub={favoriteSub(f)} dotId="fav-active" /></button>
                        <button type="button" class="btn btn-pin -ml-px rounded-none border-accent/50 !px-2" aria-pressed={f.pinned} aria-label="{f.pinned ? 'Unpin' : 'Pin'} {f.label || f.target} on the dashboard" title="Pin to the dashboard" onclick={() => pin(f)}>
                          <Pin size={14} class={f.pinned ? 'fill-accent text-accent' : 'text-muted'} aria-hidden="true" /></button>
                        <Menu label="Favorite {f.label || f.target}" btnClass="btn btn-pin -ml-px rounded-l-none border-accent/50 !px-2 text-muted" items={menu}>
                          {#snippet trigger()}<Ellipsis size={14} aria-hidden="true" />{/snippet}
                        </Menu>
                        {#snippet menu(close: () => void)}
                          <button type="button" role="menuitem" class="block w-full rounded px-2 py-1 text-left text-sm hover:bg-surface-2" onclick={() => { close(); editing = f; dlg = true; }}>Edit</button>
                          <button type="button" role="menuitem" class="block w-full rounded px-2 py-1 text-left text-sm hover:bg-surface-2 disabled:opacity-50" disabled={i === 0} onclick={() => { close(); void move(f, -1); }}>Move earlier</button>
                          <button type="button" role="menuitem" class="block w-full rounded px-2 py-1 text-left text-sm hover:bg-surface-2 disabled:opacity-50" disabled={i === favs.length - 1} onclick={() => { close(); void move(f, 1); }}>Move later</button>
                          <button type="button" role="menuitem" class="block w-full rounded px-2 py-1 text-left text-sm text-danger hover:bg-danger/10" onclick={() => { close(); delFav = f; delOpen = true; }}>Remove</button>
                        {/snippet}
                      {:else}
                        <span class="btn btn-pin cursor-default border-accent/50 hover:bg-surface" title={favoriteTargetText(f)}><PinFace active={here} label={f.label || f.target} sub={favoriteSub(f)} dotId="fav-active" />{#if f.pinned}<Pin size={12} class="fill-accent text-accent" aria-label="pinned" />{/if}</span>
                      {/if}
                    </span>
                  {/each}
                </div>
              {/if}
            </div>
            {#if admin && sel === 'bm' && info.connection === 'homebrew'}<BrandMeisterCard />{/if}
            {#if dmrStaticAvailable(info, admin)}<DmrStaticsCard {info} />{/if}
            {#if op && recent.length}
              <div>
                <h3 class="mb-1 text-[11px] font-semibold uppercase tracking-wide text-muted">Recent</h3>
                <div class="flex flex-wrap gap-1.5" data-testid="recent">
                  {#each recent as t (t)}<button type="button" class="btn btn-sm font-mono" onclick={() => (text = t)}>{t}</button>{/each}
                </div>
              </div>
            {/if}
          {/if}
        {/if}

        <!-- The mode's settings, inline. Administrators only; a mode that is not ready opens them. -->
        {#if admin && sel !== 'echotest'}
          <div class="rounded-md border border-line" data-testid="settings-section">
            <button type="button" class="flex min-h-10 w-full items-center gap-2 px-3 text-left text-sm font-medium" aria-expanded={settingsOpen} aria-controls="mode-settings" onclick={() => (openFor[sel] = !settingsOpen)}>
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
          </div>
        {/if}
      </section>
    {/if}
  {/if}
  <Footer />
</div>

{#snippet dmrKeepBtn(slot: number, target: Target | undefined)}
  {@const tg = dmrKeep ? dmrRowGroup(target) : 0}
  {#if tg}
    {@const sl = dmrSlot(dmrDuplex(info), slot)}
    {@const on = isDmrStatic(info, sl, tg)}
    <button type="button" class="btn btn-sm shrink-0 {on ? 'border-accent text-accent' : ''}" disabled={dmrBusy} data-testid="dmr-keep" aria-pressed={on} aria-label={dmrKeepLabel(dmrDuplex(info), sl, tg, on)} title={dmrKeepLabel(dmrDuplex(info), sl, tg, on)} onclick={() => toggleDmr(sl, tg, on)}>{#if on}<Lock size={12} aria-hidden="true" />{:else}<LockOpen size={12} aria-hidden="true" />{/if}{dmrKeepText(on)}</button>
  {/if}
{/snippet}

{#snippet hideSwitch()}
  <div class="mb-3 flex items-center gap-2 text-sm" data-testid="hide-switch">
    <Toggle checked={hidden.includes(sel)} disabled={hideBusy} label="Hide {title}" onchange={(v) => setHidden(sel, v)} />
    <span>Hide this mode<span class="block text-xs text-muted">{hidden.includes(sel) ? `${title} is hidden from the Modes row and the pickers${isActive ? ' (it shows while active)' : ''}.` : 'Remove it from the Modes row and the pickers. Settings, favorites and schedules stay.'}</span></span>
  </div>
{/snippet}

<FavoriteDialog bind:open={dlg} fav={editing} initialMode={sel} initialTarget={value} />
<Confirm bind:open={delOpen} title="Remove favorite" message="Remove {delFav?.label || delFav?.target || ''} from the favorites?" confirmLabel="Remove" onconfirm={remove} />
<Dialog bind:open={starOpen} title="Save favorite">
  <form id="starform" class="space-y-2" onsubmit={saveStar}>
    <div>
      <label class="label" for="starname">Name <span class="font-normal">(optional, up to 40 characters)</span></label>
      <input id="starname" class="input" bind:value={starName} maxlength="40" autocomplete="off" placeholder={current} />
    </div>
    <p class="text-xs text-muted">{title} · <span class="font-mono">{current}</span>{#if curSlot} · {slotName(curSlot)}{/if}</p>
  </form>
  {#snippet footer()}
    <button class="btn" onclick={() => (starOpen = false)}>Cancel</button>
    <button class="btn btn-primary" type="submit" form="starform" disabled={busy || !starOk}>{busy ? 'Saving…' : 'Save'}</button>
  {/snippet}
</Dialog>
