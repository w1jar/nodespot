<script lang="ts">
  // Overview: the station (radio, PTT/COS, levels, ID), the active mode and target, who is talking,
  // pinned favorites, schedules and one Last heard list across all modes.
  import { api } from '../lib/api';
  import { app, clock, refreshNode } from '../lib/store.svelte';
import { TUNE_HREF, showTuneBanner, showTuneRunning, tuneRunningText } from '../lib/tuning';
  import { toast, toastError } from '../lib/toast.svelte';
  import { hasSlots, isAnalogRadio, txLine, favoriteActiveAny, favoriteSub, favoriteTargetText, linkedSlots, linkedTargets, perSlotActive, slotViews, slotFor, slotLocal, slotsLive, slotSuffix, modeTitle, needsVocoder, pinnedFavorites, stateText, targetBody, targetTag, targetText } from '../lib/modes';
  import { bmShared, trackBM } from '../lib/bmstate.svelte';
  import { canReconnect, modeStatics, slotLine, staticsKnown } from '../lib/tglist';
  import { agoText, noModeNote, who } from '../lib/nowcalling';
  import { mergeHeard } from '../lib/lastheard';
  import { isSplit, slotCards, slotChoice, splitFavorites, splitFavoriteActive, modeOnSlot, tsName, type SlotCard, type SlotNumber, type SlotOption } from '../lib/hatsplit';
  import { pickerModes } from '../lib/modes';
  import { settings } from '../lib/settings.svelte';
  import SlotPickDialog from './SlotPickDialog.svelte';
  import { followNow, followTalker } from '../lib/callsheet.svelte';
  import CallerButton from './CallerButton.svelte';
  import type { ModeState, Favorite, RadioLevels, Reading, Talker, Target } from '../lib/types';
  import VocoderBanner from './VocoderBanner.svelte';
  import { trackVocoder, vocoder } from '../lib/vocoder.svelte';
  import LastHeardTable from './LastHeardTable.svelte';
  import SchedulesCard from './SchedulesCard.svelte';
  import HatHint from './HatHint.svelte';
  import Footer from './Footer.svelte';
  import RadioTower from '@lucide/svelte/icons/radio-tower';
  import Mic from '@lucide/svelte/icons/mic';
  import Unplug from '@lucide/svelte/icons/unplug';
  import PinFace from './PinFace.svelte';
  import SlidersHorizontal from '@lucide/svelte/icons/sliders-horizontal';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  const node = $derived(app.node);
  const feed = $derived(mergeHeard(app.nowcalling?.recent, app.heard, 12, (k) => hasSlots(app.modes.find((m) => m.name === k))));
  const pins = $derived(pinnedFavorites(app.favorites));
  // Split timeslots: one card per slot, each with its own mode. Duplex keeps the single card.
  const hatSplit = $derived(isSplit(node));
  const cards = $derived(hatSplit ? slotCards(node, app.modes) : []);
  const callsNow = $derived(app.nowcalling?.calls ?? (app.nowcalling?.current ? [app.nowcalling.current] : []));
  const FAV_CAP = 8;

  // The sound chip's levels, polled while the page is open.
  let lv = $state<RadioLevels | null>(null);
  $effect(() => {
    if (!node?.radio.present) return;
    let stop = false;
    const tick = () => api.radio().then((l) => { if (!stop) lv = l; }).catch(() => {});
    tick();
    const t = setInterval(tick, 2000);
    return () => { stop = true; clearInterval(t); };
  });
  $effect(() => trackVocoder());
  const db = (r: Reading | undefined) => (r && Number.isFinite(r.RMSDb) && r.RMSDb > -120 ? `${r.RMSDb.toFixed(0)} dB` : '—');

  const alerts = $derived.by(() => {
    const a: { key: string; text: string; href: string }[] = [];
    if (node && !node.running) a.push({ key: 'node', text: `The node is not running${node.error ? `: ${node.error}` : ''}`, href: '/settings/system/node' });
    if (hatSplit) { const c = node?.slots?.find((x) => x.slot === 1); if (c?.active && c.mode?.state === 'error') a.push({ key: 'mode1', text: `TS1 ${modeTitle(c.active, app.modes)}: ${c.mode.error || c.mode.detail || 'error'}`, href: '/modes' }); }
    if (node?.mode?.state === 'error') a.push({ key: 'mode', text: `${modeTitle(node.active ?? '', app.modes)}: ${node.mode.error || node.mode.detail || 'error'}`, href: '/modes' });
    if (node?.registration && !node.registration.registered && node.active === 'allstar') a.push({ key: 'reg', text: `ASL registration: ${node.registration.lastError || 'not registered yet'}`, href: '/modes?mode=allstar' });
    return a;
  });

  const tuneBanner = $derived(showTuneBanner(node));
  async function dismissTune() {
    if (busy) return;
    busy = 'tune';
    try { await api.dismissTuning(); await refreshNode(); } catch (e) { toastError(e); } finally { busy = ''; }
  }

  const tuneRunning = $derived(showTuneRunning(node));
  async function cancelTune() {
    if (busy) return;
    busy = 'tunecancel';
    try { await api.tuneCancel(); await refreshNode(); } catch (e) { toastError(e); } finally { busy = ''; }
  }

  let busy = $state('');
  async function unlink() {
    if (busy) return;
    busy = 'unlink';
    try { await api.disconnect(); toast('Disconnected'); } catch (e) { toastError(e); } finally { busy = ''; }
  }
  async function unlinkSlot(n: number) {
    if (busy) return;
    busy = `unlink${n}`;
    try { await api.disconnect(n); toast(`Disconnected TS${n}`); } catch (e) { toastError(e); } finally { busy = ''; }
  }
  async function reconnect(t: Target, slot: number) {
    if (busy || !node?.active) return;
    busy = `re${slot}`;
    try { await api.select(node.active, targetBody(t.id, { ...(t.name && t.name !== t.id ? { name: t.name } : {}), slot })); toast(`${modeTitle(node.active, app.modes)}: connecting to ${t.id} on TS${slot}`); } catch (e) { toastError(e); } finally { busy = ''; }
  }
  // Split: a favorite whose mode is not running on a slot always asks which slot to run it on (a mode already on a slot just changes its talkgroup).
  let pickOpen = $state(false), pickFav = $state<Favorite | null>(null), pickOptions = $state<SlotOption[]>([]);
  async function tap(f: Favorite) {
    if (busy) return;
    if (hatSplit) {
      const ch = slotChoice(node, f.mode, callsNow);
      if (ch.kind === 'ask') { pickFav = f; pickOptions = ch.options; pickOpen = true; return; }
      return doTap(f, ch.slot);
    }
    return doTap(f);
  }
  /** `radioSlot`: Split, the slot the mode goes on (the stored favorite slot is ignored). */
  async function doTap(f: Favorite, radioSlot?: SlotNumber) {
    if (busy) return;
    busy = String(f.id);
    const sl = radioSlot ?? slotFor(app.modes.find((m) => m.name === f.mode), f.slot);
    try { await api.select(f.mode, targetBody(f.target, { ...(f.label && f.label !== f.target ? { name: f.label } : {}), ...(sl ? { slot: sl } : {}) })); toast(`${modeTitle(f.mode, app.modes)}: connecting to ${f.label || f.target}${radioSlot ? ` on ${tsName(radioSlot)}` : ''}`);
      if (needsVocoder(app.modes.find((m) => m.name === f.mode), vocoder.status, node?.radio.preset)) toast('Connected, but no voice until the AMBE vocoder is installed.', 'info', 7000); } catch (e) { toastError(e); } finally { busy = ''; }
  }
  // Split: the mode picker of a slot card. An empty value stops the slot's mode; the other slot keeps running.
  async function pickMode(slot: SlotNumber, name: string, el: HTMLSelectElement, was: string) {
    if (busy || name === was) return;
    busy = `pick${slot}`;
    try { await api.select(name, { slot }); toast(name ? `${modeTitle(name, app.modes)} on ${tsName(slot)}` : `${tsName(slot)} stopped`); } catch (e) { toastError(e); el.value = was; } finally { busy = ''; }
  }
  const talker = $derived(node?.mode?.talker);
  // A talker line opens the caller details sheet; it stays on the clicked talker and says "ended" when that one stops.
  const talkersNow = () => [node?.mode?.talker, ...(node?.mode?.talkers ?? []), ...(node?.mode?.slots?.map((s) => s.talker) ?? [])];
  // A mode that holds a talkgroup per slot: a line per linked slot; the card lights up when any slot has a talker.
  const slotRows = $derived(linkedSlots(node?.mode));
  // On a per-slot mode that is active, both slots always have a row: linked, or not connected with the remembered talkgroup.
  const modeInfo = $derived(app.modes.find((m) => m.name === node?.active));
  /** On a sound-chip radio: where a key-up goes (the active mode's tuned target). */
  const tx = $derived(txLine(modeInfo, node?.mode, !!node?.active, isAnalogRadio(node?.radio)));
  const slotsOn = $derived(perSlotActive(modeInfo, node?.mode));
  const views = $derived(!hatSplit && node?.active && perSlotActive(modeInfo, node.mode) ? slotViews(modeInfo, node.mode) : []);
  // BrandMeister's statics and DMR+'s (the mode list) make the slot lines read "TS1 · Static TG 91" instead of "Not connected".
  const bmWatch = $derived(node?.active === 'bm' && modeInfo?.connection === 'homebrew');
  // Split: BrandMeister on a slot shows its statics on that slot's card too.
  const bmSplit = $derived(hatSplit && cards.some((c) => c.mode === 'bm' && c.info?.connection === 'homebrew'));
  $effect(() => { if (bmWatch || bmSplit) return trackBM(); });
  const statics = $derived(modeStatics(modeInfo, bmWatch ? bmShared.st : null));
  const known = $derived(!!node?.active && staticsKnown(modeInfo, bmWatch ? bmShared.st : null));
  const staticTgs = (slot: number): number[] => [...new Set(statics.filter((x) => !slot || x.slot === slot).map((x) => x.tg))].sort((a, b) => a - b);
  const lineFor = (slot: number, tuned: Target | undefined, last: Target | undefined, state: ModeState | undefined) => slotLine({ slot, statics: staticTgs(slot), tuned, last, state });
  const single = $derived(known && !views.length ? lineFor(0, node?.mode?.target && (node.mode.state === 'connected' || node.mode.state === 'connecting') ? node.mode.target : undefined, modeInfo?.last, node?.mode?.state) : undefined);
  /** A local station is transmitting into the receiver and its audio goes to the active mode. */
  const localTx = $derived(!!node?.radio.rxActive && !!node?.active);
  const live = $derived(localTx && node?.active ? 'local' : slotRows.length ? slotsLive(slotRows) : talker || app.nowcalling?.current ? 'remote' : undefined);
  const idText = $derived.by(() => {
    const i = node?.id;
    if (!i) return '';
    if (!i.enabled) return 'Off';
    if (i.owed) return `Due${i.why ? ` (${i.why})` : ''}`;
    return i.last ? `Last ${agoText((clock.now - Date.parse(i.last)) / 1000)}` : 'On';
  });
</script>

{#snippet splitCard(c: SlotCard)}
  {@const st = c.status}
  {@const ours = [st?.talker, ...(st?.talkers ?? [])]}
  {@const linked = !!st?.target && (st.state === 'connected' || st.state === 'connecting')}
  {@const favs = c.mode ? splitFavorites(app.favorites, c.mode) : []}
  {@const bmCard = c.mode === 'bm' && c.info?.connection === 'homebrew'}
  {@const bmStatics = bmCard ? [...new Set(modeStatics(c.info, bmShared.st).map((x) => x.tg))].sort((a, b) => a - b) : []}
  {@const bmLine = bmCard && staticsKnown(c.info, bmShared.st) ? slotLine({ slot: 0, statics: bmStatics, tuned: linked ? st?.target : undefined, last: c.info?.last, state: st?.state }) : undefined}
  {@const choices = pickerModes(app.modes, settings.hiddenModes, c.mode ? [c.mode] : [])}
  <div class="card space-y-1 px-3 py-2 {st?.talker ? (st.talker.via === 'rf' ? 'talk-live talk-local' : 'talk-live') : ''}" data-testid="slot-card" data-slot={c.slot} data-live={st?.talker ? (st.talker.via === 'rf' ? 'local' : 'remote') : undefined}>
    <div class="flex items-baseline gap-2">
      <span class="text-xs font-semibold uppercase tracking-wide text-muted">{tsName(c.slot)}</span>
      {#if c.mode}
        <a class="min-w-0 flex-1 truncate text-base font-semibold hover:underline" href="#/modes?mode={c.mode}">{modeTitle(c.mode, app.modes)}</a>
        <span class="badge {st?.state === 'connected' ? 'text-ok' : st?.state === 'error' ? 'text-danger' : 'text-warn'}">{stateText(st?.state)}</span>
      {:else}
        <span class="min-w-0 flex-1 truncate text-base font-semibold text-muted" data-testid="slot-empty">No mode</span>
      {/if}
    </div>
    {#if c.mode}
      <div class="flex items-center gap-2">
        {#if bmLine && bmLine.kind !== 'idle'}
          <div class="min-w-0 flex-1 truncate text-sm font-mono" data-testid="slot-card-target">{bmLine.text}{#if bmLine.listening}<span class="ml-2 font-sans text-xs text-muted" data-testid="slot-listening">Listening</span>{/if}</div>
        {:else}
          <div class="min-w-0 flex-1 truncate text-sm {st?.target ? 'font-mono' : 'text-muted'}" data-testid="slot-card-target">{st?.target ? targetText(st.target) : 'No target'}</div>
        {/if}
        {#if linked && (!bmLine || bmLine.disconnect)}<button type="button" class="btn btn-sm btn-bad-outline shrink-0" disabled={!!busy} data-testid="slot-unlink" aria-label="Disconnect {tsName(c.slot)}" onclick={() => unlinkSlot(c.slot)}><Unplug size={12} aria-hidden="true" />{bmLine?.disconnect ?? 'Disconnect'}</button>{/if}
      </div>
      <div class="flex items-center gap-1.5 py-1 text-sm" data-testid="slot-talker" aria-live="polite">
        <Mic size={14} class="shrink-0 {st?.talker ? (st.talker.via === 'rf' ? 'talk-mic text-accent' : 'talk-mic text-danger') : 'text-muted'}" aria-hidden="true" />
        {#if st?.talker}{@const t = st.talker}<span class="min-w-0 truncate"><CallerButton get={followTalker(t, c.mode, false, () => ours)}><b class="font-mono">{t.callsign || (t.id ? `ID ${t.id}` : 'Someone')}</b></CallerButton>{#if t.name}{' · '}{t.name}{/if}{#if t.place}{' · '}<span class="text-muted">{t.place}</span>{/if}</span>
        {:else}<span class="text-muted">Nobody is talking</span>{/if}
      </div>
    {:else}
      <p class="text-sm text-muted">Nothing runs on {tsName(c.slot)}.</p>
    {/if}
    <label class="sr-only" for="slot-pick-{c.slot}">Mode on {tsName(c.slot)}</label>
    <select id="slot-pick-{c.slot}" class="input !min-h-9 py-1" disabled={!!busy} value={c.mode} data-testid="slot-mode-pick" onchange={(e) => pickMode(c.slot, e.currentTarget.value, e.currentTarget, c.mode)}>
      {#if !c.mode}<option value="">Pick a mode</option>{:else}<option value="">None (stop {tsName(c.slot)})</option>{/if}
      {#each choices as m (m.name)}
        {@const other = modeOnSlot(node, c.slot === 1 ? 2 : 1) === m.name}
        <option value={m.name} disabled={other}>{m.title || modeTitle(m.name)}{other ? ` (on ${tsName(c.slot === 1 ? 2 : 1)})` : ''}</option>
      {/each}
    </select>
    {#if favs.length}
      <div class="flex flex-wrap gap-1.5 pt-1" data-testid="slot-favorites">
        {#each favs.slice(0, FAV_CAP) as f (f.id)}
          <button type="button" class="btn btn-sm max-w-full truncate" disabled={!!busy} title="Connect {modeTitle(f.mode, app.modes)} to {f.target}" onclick={() => tap(f)}>{f.label || f.target}</button>
        {/each}
        {#if favs.length > FAV_CAP}<a class="btn btn-sm" href="#/modes?mode={c.mode}">+{favs.length - FAV_CAP} more</a>{/if}
      </div>
    {/if}
  </div>
{/snippet}

<div class="space-y-3">
  {#if !node}
    <p class="py-10 text-center text-sm text-muted" role="status">Loading node status…</p>
  {:else}
    <SchedulesCard />
    {#if tuneRunning}
      <section class="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-md border border-warn/50 bg-warn/10 px-3 py-2 text-sm" aria-label="Guided audio test" role="status" data-testid="tune-running">
        <SlidersHorizontal size={15} class="shrink-0 text-warn" aria-hidden="true" />
        <p class="min-w-0 flex-1 basis-48">{tuneRunningText(node.radio)}</p>
        <div class="flex shrink-0 items-center gap-2">
          <a class="btn btn-sm" href={TUNE_HREF} data-testid="tune-running-open">Open</a>
          <button type="button" class="btn btn-primary btn-sm" disabled={!!busy} data-testid="tune-running-cancel" onclick={cancelTune}>{busy === 'tunecancel' ? 'Cancelling…' : 'Cancel'}</button>
        </div>
      </section>
    {/if}
    {#if tuneBanner}
      <section class="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-md border border-warn/50 bg-warn/10 px-3 py-2 text-sm" aria-label="Tune your audio" data-testid="tune-banner">
        <SlidersHorizontal size={15} class="shrink-0 text-warn" aria-hidden="true" />
        <p class="min-w-0 flex-1 basis-48">Your radio audio hasn't been tuned yet.</p>
        <div class="flex shrink-0 items-center gap-2">
          <a class="btn btn-primary btn-sm" href={TUNE_HREF} data-testid="tune-now">Tune now</a>
          <button type="button" class="btn btn-sm" disabled={!!busy} data-testid="tune-dismiss" onclick={dismissTune}>Dismiss</button>
        </div>
      </section>
    {/if}
    <HatHint />
    {#if alerts.length}
      <section class="space-y-1" aria-label="Alerts" data-testid="alerts">
        {#each alerts as a (a.key)}
          <a href={'#' + a.href} class="flex items-center gap-2 rounded-md border border-warn/50 bg-warn/10 px-3 py-1.5 text-sm text-warn hover:bg-warn/20">
            <TriangleAlert size={15} class="shrink-0" aria-hidden="true" /><span class="min-w-0">{a.text}</span>
          </a>
        {/each}
      </section>
    {/if}

    <section class="grid grid-cols-1 gap-2 {hatSplit ? '' : 'md:grid-cols-2'}" aria-label="Status">
      <div class="card px-3 py-2 {hatSplit ? 'flex flex-wrap items-center gap-x-4 gap-y-1' : 'space-y-2'}" data-testid="station-card">
        <div class="flex items-baseline gap-2">
          <span class="inline-flex items-center gap-1 text-base font-semibold"><RadioTower size={14} class="text-accent" aria-hidden="true" />{node.callsign || 'Station'}</span>
          <span class="text-xs text-muted" data-testid="radio-kind">{node.radio.kind === 'mmdvm' ? `MMDVM hat · ${node.radio.modem ?? 'not found'}` : node.radio.present ? 'Radio' : 'No radio'}</span>
        </div>
        <div class="flex flex-wrap items-center gap-1.5 text-xs">
          <span class="badge {node.radio.ptt ? 'border-danger text-danger' : ''}" data-testid="ptt">PTT {node.radio.ptt ? 'on' : 'off'}</span>
          <span class="badge {node.radio.cos ? 'border-ok text-ok' : ''}" data-testid="cos">COS {node.radio.cos ? 'active' : 'idle'}</span>
          <span class="badge" data-testid="id-state" title="Station ID. The licensee is responsible for IDing.">ID {idText}</span>
        </div>
        {#if lv}
          <dl class="grid {hatSplit ? 'grid-cols-[auto_auto_auto_auto]' : 'grid-cols-[auto_1fr_auto_1fr]'} gap-x-3 gap-y-0.5 text-xs" data-testid="levels">
            <dt class="text-muted">RX level</dt><dd class="tabular-nums">{db(lv.Rx)}</dd>
            <dt class="text-muted">TX level</dt><dd class="tabular-nums">{db(lv.Tx)}</dd>
          </dl>
        {/if}
      </div>

      <VocoderBanner />
      {#if hatSplit}
        <div class="grid grid-cols-1 gap-2 md:grid-cols-2" data-testid="slot-cards">
          {#each cards as c (c.slot)}{@render splitCard(c)}{/each}
        </div>
      {:else}
      <div class="card space-y-1 px-3 py-2 {live === 'local' ? 'talk-live talk-local' : live ? 'talk-live' : ''}" data-testid="mode-card" data-live={live}>
        <div class="flex items-baseline gap-2">
          <span class="text-xs font-semibold uppercase tracking-wide text-muted">Mode</span>
          <a class="min-w-0 flex-1 truncate text-base font-semibold hover:underline" href="#/modes">{node.active ? modeTitle(node.active, app.modes) : 'None active'}</a>
          {#if node.active}<span class="badge {node.mode?.state === 'connected' ? 'text-ok' : node.mode?.state === 'error' ? 'text-danger' : 'text-warn'}">{stateText(node.mode?.state)}</span>{/if}
        </div>
        {#snippet talkerName(t: Talker)}<CallerButton get={followTalker(t, node?.active ?? '', slotsOn, talkersNow)}><b class="font-mono">{t.callsign || (t.id ? `ID ${t.id}` : 'Someone')}</b></CallerButton>{#if t.name}{' · '}{t.name}{/if}{#if t.place}{' · '}<span class="text-muted">{t.place}</span>{/if}{/snippet}
        {#each views as v (v.slot)}
        {@const r = v.linked}
        {@const ln = known ? lineFor(v.slot, r?.target, v.last, node.mode?.state) : undefined}
        {@const sr = r ?? node.mode?.slots?.find((x) => x.slot === v.slot)}
        {#if r || ln?.kind === 'statics'}
          <div class="space-y-0.5" data-testid="slot-row" data-slot={v.slot}>
            <div class="flex items-center gap-2">
              <div class="min-w-0 flex-1 truncate text-sm font-mono" data-testid="slot-target">{ln ? ln.text : `${targetText(r?.target)} · TS${v.slot}`}{#if ln?.listening}<span class="ml-2 font-sans text-xs text-muted" data-testid="slot-listening">Listening</span>{/if}</div>
              {#if r && (!ln || ln.disconnect)}<button type="button" class="btn btn-sm btn-bad-outline shrink-0" disabled={!!busy} data-testid="slot-unlink" aria-label={ln?.disconnect ? `${ln.disconnect} on TS${v.slot}` : `Disconnect TS${v.slot}`} onclick={() => unlinkSlot(v.slot)}><Unplug size={12} aria-hidden="true" />{ln?.disconnect ?? 'Disconnect'}</button>{/if}
              {#if ln?.reconnect}{@const lt = ln.reconnect}<button type="button" class="btn btn-sm shrink-0" disabled={!!busy} data-testid="slot-reconnect" aria-label="Reconnect TS{v.slot} to {lt.id}" onclick={() => reconnect(lt, v.slot)}>Reconnect</button>{/if}
            </div>
            <div class="flex items-center gap-1.5 text-sm" data-testid="slot-talker" data-live={sr?.talker ? (slotLocal(sr) ? 'local' : 'remote') : undefined} aria-live="polite">
              <Mic size={14} class="shrink-0 {sr?.talker ? (slotLocal(sr) ? 'talk-mic text-accent' : 'talk-mic text-danger') : 'text-muted'}" aria-hidden="true" />
              {#if sr?.talker}<span class="min-w-0 truncate">{@render talkerName(sr.talker)}</span>{:else}<span class="text-muted">Nobody is talking</span>{/if}
            </div>
          </div>
        {:else}
          <div class="flex items-center gap-2 text-sm" data-testid="slot-row" data-slot={v.slot} data-linked="false">
            <div class="min-w-0 flex-1 truncate text-muted" data-testid="slot-unlinked">Not connected · TS{v.slot}{#if v.last}{' · '}Last: <span class="font-mono">{targetTag(modeInfo) === 'TG' ? 'TG ' : ''}{targetText(v.last)}</span>{/if}</div>
            {#if v.last && (ln ? ln.reconnect : canReconnect(v.last, statics, v.slot))}<button type="button" class="btn btn-sm shrink-0" disabled={!!busy} data-testid="slot-reconnect" aria-label="Reconnect TS{v.slot} to {v.last.id}" onclick={() => v.last && reconnect(v.last, v.slot)}>Reconnect</button>{/if}
          </div>
        {/if}
        {:else}
        <div class="flex items-center gap-2">
          {#if single && single.kind !== 'idle'}
            <div class="min-w-0 flex-1 truncate text-sm font-mono" data-testid="mode-target">{single.text}{#if single.listening}<span class="ml-2 font-sans text-xs text-muted" data-testid="slot-listening">Listening</span>{/if}</div>
            {#if single.disconnect}<button type="button" class="btn btn-sm btn-bad-outline shrink-0" disabled={!!busy} data-testid="tile-unlink" aria-label={single.disconnect} onclick={unlink}><Unplug size={12} aria-hidden="true" />{single.disconnect}</button>{/if}
          {:else}
          <div class="min-w-0 flex-1 truncate text-sm {node.mode?.target ? 'font-mono' : 'text-muted'}" data-testid="mode-target">{node.mode?.target ? targetText(node.mode.target) : node.active ? 'No target' : 'Pick a mode on the Modes page.'}</div>
          {#if node.mode?.target && (node.mode.state === 'connected' || node.mode.state === 'connecting')}
            <button type="button" class="btn btn-sm btn-bad-outline shrink-0" disabled={!!busy} data-testid="tile-unlink" onclick={unlink}><Unplug size={12} aria-hidden="true" />Disconnect</button>
          {/if}
          {/if}
        </div>
        <div class="flex items-center gap-1.5 py-1 text-sm" data-testid="talker" data-live={live} aria-live="polite">
          <Mic size={14} class="shrink-0 {localTx && node.active ? 'talk-mic text-accent' : talker || app.nowcalling?.current ? 'talk-mic text-danger' : 'text-muted'}" aria-hidden="true" />
          {#if localTx && node.active}<span class="min-w-0 truncate" data-testid="local-tx"><b>Local station</b> · sending to {modeTitle(node.active, app.modes)}</span>
          {:else if talker}<span class="min-w-0 truncate">{@render talkerName(talker)}</span>
          {:else if app.nowcalling?.current}<span class="min-w-0 truncate"><CallerButton get={followNow(app.nowcalling.current, slotsOn)}><b class="font-mono">{who(app.nowcalling.current)}</b></CallerButton>{#if noModeNote(app.nowcalling.current)}{' · '}<span class="text-muted" data-testid="talker-note">{noModeNote(app.nowcalling.current)}</span>{/if}</span>
          {:else}<span class="text-muted">Nobody is talking</span>{/if}
        </div>
        {/each}
        {#if tx}<p class="break-words text-xs {tx.warn ? 'text-warn' : 'text-muted'}" data-testid="tx-target" data-warn={tx.warn}>{tx.text}</p>{/if}
      </div>
      {/if}
    </section>

    {#if pins.length}
      <section aria-label="Pinned favorites">
        <h2 class="mb-1 text-sm font-semibold uppercase tracking-wide text-muted">Pinned</h2>
        <div class="flex flex-wrap gap-2" data-testid="pins">
          {#each pins as p (p.id)}
            {@const here = hatSplit ? splitFavoriteActive(node, p) : favoriteActiveAny(p, node.active, linkedTargets(node.mode))}
            <button type="button" class="btn btn-pin max-w-full {here ? 'btn-accent-outline' : ''}" disabled={!!busy} aria-pressed={here} aria-label="Connect {modeTitle(p.mode, app.modes)} to {p.label || p.target}{hatSplit ? '' : slotSuffix(p.slot)}" title="Switch to {modeTitle(p.mode, app.modes)} and connect to {hatSplit ? p.target : favoriteTargetText(p)}" data-pin={p.id} onclick={() => tap(p)}>
              <PinFace active={here} dotId="pin-active" tag={modeTitle(p.mode, app.modes)} label={p.label || p.target} sub={favoriteSub(hatSplit ? { ...p, slot: undefined } : p)} />
            </button>
          {/each}
        </div>
      </section>
    {/if}

    <section aria-label="Last heard">
      <h2 class="mb-1 text-sm font-semibold uppercase tracking-wide text-muted">Last heard</h2>
      <div class="rounded-md border border-line bg-surface px-3 py-1">
        {#if feed.length === 0}
          <p class="py-3 text-center text-sm text-muted">Nothing heard yet.</p>
        {:else}
          <LastHeardTable rows={feed} testid="activity" tag={hatSplit} />
        {/if}
      </div>
    </section>
  {/if}
  <Footer />
</div>
<SlotPickDialog bind:open={pickOpen} mode={pickFav?.mode ?? ''} options={pickOptions} onpick={(n) => pickFav && doTap(pickFav, n)} />
