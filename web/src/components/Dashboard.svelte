<script lang="ts">
  // The Dashboard, where the radio is operated: a compact status line (callsign, radio, PTT/COS/ID, schedules; it opens to the levels and the
  // schedule controls, and opens by itself when something needs a look), the banners and alerts, the mode cards (SlotCards: one per slot on a
  // duplex DMR hat, else one), pinned favorites and one Last heard list across all modes.
  import { api } from '../lib/api';
  import { app, clock, refreshNode } from '../lib/store.svelte';
  import { TUNE_HREF, showTuneBanner, showTuneRunning, tuneRunningText } from '../lib/tuning';
  import { toastError } from '../lib/toast.svelte';
  import { hasSlots, favoriteActiveAny, favoriteSub, favoriteTargetText, linkedTargets, slotSuffix, modeTitle, pinnedFavorites } from '../lib/modes';
  import { agoText } from '../lib/nowcalling';
  import { mergeHeard } from '../lib/lastheard';
  import { isSplit, splitFavoriteActive } from '../lib/hatsplit';
  import { scheduleBrief, statusOpen } from '../lib/dashboard';
  import SlotCards from './SlotCards.svelte';
  import { slotUi, tap } from '../lib/slotactions.svelte';
  import type { RadioLevels, Reading } from '../lib/types';
  import VocoderBanner from './VocoderBanner.svelte';
  import { trackVocoder } from '../lib/vocoder.svelte';
  import LastHeardTable from './LastHeardTable.svelte';
  import SchedulesCard from './SchedulesCard.svelte';
  import HatHint from './HatHint.svelte';
  import Footer from './Footer.svelte';
  import RadioTower from '@lucide/svelte/icons/radio-tower';
  import ChevronDown from '@lucide/svelte/icons/chevron-down';
  import CalendarClock from '@lucide/svelte/icons/calendar-clock';
  import PinFace from './PinFace.svelte';
  import SlidersHorizontal from '@lucide/svelte/icons/sliders-horizontal';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  const node = $derived(app.node);
  const feed = $derived(mergeHeard(app.nowcalling?.recent, app.heard, 12, (k) => hasSlots(app.modes.find((m) => m.name === k))));
  const pins = $derived(pinnedFavorites(app.favorites));
  const hatSplit = $derived(isSplit(node));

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
    if (hatSplit) { const c = node?.slots?.find((x) => x.slot === 1); if (c?.active && c.mode?.state === 'error') a.push({ key: 'mode1', text: `TS1 ${modeTitle(c.active, app.modes)}: ${c.mode.error || c.mode.detail || 'error'}`, href: '/connections' }); }
    if (node?.mode?.state === 'error') a.push({ key: 'mode', text: `${modeTitle(node.active ?? '', app.modes)}: ${node.mode.error || node.mode.detail || 'error'}`, href: '/connections' });
    if (node?.registration && !node.registration.registered && node.active === 'allstar') a.push({ key: 'reg', text: `ASL registration: ${node.registration.lastError || 'not registered yet'}`, href: '/connections?mode=allstar' });
    return a;
  });

  const tuneBanner = $derived(showTuneBanner(node));
  async function dismissTune() {
    if (slotUi.busy) return;
    slotUi.busy = 'tune';
    try { await api.dismissTuning(); await refreshNode(); } catch (e) { toastError(e); } finally { slotUi.busy = ''; }
  }

  const tuneRunning = $derived(showTuneRunning(node));
  async function cancelTune() {
    if (slotUi.busy) return;
    slotUi.busy = 'tunecancel';
    try { await api.tuneCancel(); await refreshNode(); } catch (e) { toastError(e); } finally { slotUi.busy = ''; }
  }

  const idText = $derived.by(() => {
    const i = node?.id;
    if (!i) return '';
    if (!i.enabled) return 'Off';
    if (i.owed) return `Due${i.why ? ` (${i.why})` : ''}`;
    return i.last ? `Last ${agoText((clock.now - Date.parse(i.last)) / 1000)}` : 'On';
  });
  /** "MMDVM hat · ready", "Radio", "No radio". */
  const radioText = $derived(!node ? '' : node.radio.kind === 'mmdvm' ? `MMDVM hat · ${node.radio.modem ? 'ready' : 'not found'}` : node.radio.present ? 'Radio · ready' : 'No radio');
  const sched = $derived(scheduleBrief(app.schedules));
  // The status line's details (levels, schedule controls): opened by hand, or by itself while a schedule runs, schedules are paused or the node is down.
  let openPick = $state<boolean | null>(null);
  const autoOpen = $derived(statusOpen({ snap: app.schedules, nodeDown: !!node && !node.running }));
  const statusShown = $derived(openPick ?? autoOpen);
</script>


<div class="space-y-2">
  {#if !node}
    <p class="py-10 text-center text-sm text-muted" role="status">Loading node status…</p>
  {:else}
    <section class="card px-3 py-1.5" aria-label="Status" data-testid="station-card">
      <button type="button" class="flex min-h-9 w-full items-center gap-2 text-left" aria-expanded={statusShown} aria-controls="status-detail" data-testid="status-toggle" onclick={() => (openPick = !statusShown)}>
        <span class="flex min-w-0 flex-1 flex-wrap items-center gap-x-2 gap-y-1">
        <span class="inline-flex items-center gap-1 font-semibold"><RadioTower size={14} class="text-accent" aria-hidden="true" />{node.callsign || 'Station'}</span>
        <span class="text-xs text-muted" data-testid="radio-kind">{radioText}</span>
        <span class="flex flex-wrap items-center gap-1 text-xs">
          <span class="badge {node.radio.ptt ? 'border-danger text-danger' : ''}" data-testid="ptt">PTT {node.radio.ptt ? 'on' : 'off'}</span>
          <span class="badge {node.radio.cos ? 'border-ok text-ok' : ''}" data-testid="cos">COS {node.radio.cos ? 'active' : 'idle'}</span>
          <span class="badge" data-testid="id-state" title="Station ID. The licensee is responsible for IDing.">ID {idText}</span>
        </span>
        {#if sched.text}<span class="inline-flex min-w-0 items-center gap-1 text-xs {sched.tone === 'ok' ? 'text-ok' : sched.tone === 'warn' ? 'text-warn' : 'text-muted'}" data-testid="schedule-brief"><CalendarClock size={13} class="shrink-0" aria-hidden="true" /><span class="truncate">{sched.text}</span></span>{/if}
        </span>
        <ChevronDown size={16} class=" shrink-0 text-muted transition-transform {statusShown ? 'rotate-180' : ''}" aria-hidden="true" />
        <span class="sr-only">{statusShown ? 'Hide' : 'Show'} details</span>
      </button>
      {#if statusShown}
        <div id="status-detail" class="space-y-2 border-t border-line pb-1 pt-2" data-testid="status-detail">
          {#if lv}
            <dl class="grid grid-cols-[auto_auto_auto_auto] justify-start gap-x-3 gap-y-0.5 text-xs" data-testid="levels">
              <dt class="text-muted">RX level</dt><dd class="tabular-nums">{db(lv.Rx)}</dd>
              <dt class="text-muted">TX level</dt><dd class="tabular-nums">{db(lv.Tx)}</dd>
            </dl>
          {/if}
          <SchedulesCard />
        </div>
      {/if}
    </section>
    {#if tuneRunning}
      <section class="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-md border border-warn/50 bg-warn/10 px-3 py-2 text-sm" aria-label="Guided audio test" role="status" data-testid="tune-running">
        <SlidersHorizontal size={15} class="shrink-0 text-warn" aria-hidden="true" />
        <p class="min-w-0 flex-1 basis-48">{tuneRunningText(node.radio)}</p>
        <div class="flex shrink-0 items-center gap-2">
          <a class="btn btn-sm" href={TUNE_HREF} data-testid="tune-running-open">Open</a>
          <button type="button" class="btn btn-primary btn-sm" disabled={!!slotUi.busy} data-testid="tune-running-cancel" onclick={cancelTune}>{slotUi.busy === 'tunecancel' ? 'Cancelling…' : 'Cancel'}</button>
        </div>
      </section>
    {/if}
    {#if tuneBanner}
      <section class="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-md border border-warn/50 bg-warn/10 px-3 py-2 text-sm" aria-label="Tune your audio" data-testid="tune-banner">
        <SlidersHorizontal size={15} class="shrink-0 text-warn" aria-hidden="true" />
        <p class="min-w-0 flex-1 basis-48">Your radio audio hasn't been tuned yet.</p>
        <div class="flex shrink-0 items-center gap-2">
          <a class="btn btn-primary btn-sm" href={TUNE_HREF} data-testid="tune-now">Tune now</a>
          <button type="button" class="btn btn-sm" disabled={!!slotUi.busy} data-testid="tune-dismiss" onclick={dismissTune}>Dismiss</button>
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

    <VocoderBanner />
    <section aria-label="Radio">
      <SlotCards />
    </section>

    {#if pins.length}
      <section aria-label="Pinned favorites">
        <h2 class="mb-1 text-sm font-semibold uppercase tracking-wide text-muted">Pinned</h2>
        <div class="flex flex-wrap gap-2" data-testid="pins">
          {#each pins as p (p.id)}
            {@const here = hatSplit ? splitFavoriteActive(node, p) : favoriteActiveAny(p, node.active, linkedTargets(node.mode))}
            <button type="button" class="btn btn-pin max-w-full {here ? 'btn-accent-outline' : ''}" disabled={!!slotUi.busy} aria-pressed={here} aria-label="Connect {modeTitle(p.mode, app.modes)} to {p.label || p.target}{hatSplit ? '' : slotSuffix(p.slot)}" title="Switch to {modeTitle(p.mode, app.modes)} and connect to {hatSplit ? p.target : favoriteTargetText(p)}" data-pin={p.id} onclick={() => tap(p)}>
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

