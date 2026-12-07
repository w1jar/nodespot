<script lang="ts">
  // The Dashboard, the radio's front panel on a phone: the status bar (callsign and glyphs; it opens the Station sheet with the levels and system), one-line notices (audio tuning, radio level, alerts, the vocoder install), the radio tiles (SlotCards: one per timeslot on a
  // Split or Duplex hat, else one; each with its channel strip and the tuner) and the activity timeline (Last heard across all modes).
  import { api } from '../lib/api';
  import { app, refreshNode } from '../lib/store.svelte';
  import { TUNE_HREF, showTuneBanner, showTuneRunning, tuneRunningText } from '../lib/tuning';
  import { toastError } from '../lib/toast.svelte';
  import { isDismissed, loadDismissed, saveDismissed, withDismissed } from '../lib/dismissed';
  import { hasSlots, modeTitle } from '../lib/modes';
  import { mergeHeard } from '../lib/lastheard';
  import { isSplit } from '../lib/hatsplit';
  import { slotUi } from '../lib/slotactions.svelte';
  import { trackVocoder } from '../lib/vocoder.svelte';
  import ModeChips from './ModeChips.svelte';
  import SchedulesCard from './SchedulesCard.svelte';
  import SlotCards from './SlotCards.svelte';
  import StatusBar from './StatusBar.svelte';
  import Notice from './Notice.svelte';
  import VocoderBanner from './VocoderBanner.svelte';
  import HeardList from './HeardList.svelte';
  import HatHint from './HatHint.svelte';
  import SlidersHorizontal from '@lucide/svelte/icons/sliders-horizontal';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  const node = $derived(app.node);
  const feed = $derived(mergeHeard(app.nowcalling?.recent, app.heard, 12, (k) => hasSlots(app.modes.find((m) => m.name === k))));
  const hatSplit = $derived(isSplit(node));
  $effect(() => trackVocoder());

  // Alerts: one line each with where to fix it; × hides that alert, remembered in this browser until its text changes.
  const alerts = $derived.by(() => {
    const a: { key: string; text: string; href: string; act: string }[] = [];
    if (node && !node.running) a.push({ key: 'node', text: `The node is not running${node.error ? `: ${node.error}` : ''}`, href: '/settings/system/node', act: 'Open' });
    if (hatSplit) { const c = node?.slots?.find((x) => x.slot === 1); if (c?.active && c.mode?.state === 'error') a.push({ key: 'mode1', text: `TS1 ${modeTitle(c.active, app.modes)}: ${c.mode.error || c.mode.detail || 'error'}`, href: `/connections?mode=${encodeURIComponent(c.active)}`, act: 'Fix' }); }
    if (node?.mode?.state === 'error') a.push({ key: 'mode', text: `${hatSplit ? 'TS2 ' : ''}${modeTitle(node.active ?? '', app.modes)}: ${node.mode.error || node.mode.detail || 'error'}`, href: `/connections?mode=${encodeURIComponent(node.active ?? '')}`, act: 'Fix' });
    if (node?.registration && !node.registration.registered && node.active === 'allstar') a.push({ key: 'reg', text: `ASL registration: ${node.registration.lastError || 'not registered yet'}`, href: '/connections?mode=allstar', act: 'Fix' });
    return a;
  });
  let hidden = $state(loadDismissed());
  const shownAlerts = $derived(alerts.filter((a) => !isDismissed(hidden, a.key, a.text)));
  function hideAlert(a: { key: string; text: string }) { hidden = withDismissed(hidden, a.key, a.text); saveDismissed(hidden); }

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
  const ACT = 'inline-flex min-h-11 items-center px-2 font-semibold underline-offset-2 hover:underline';
</script>

<div class="space-y-3">
  {#if !node}
    <p class="py-10 text-center text-sm text-muted" role="status">Loading node status…</p>
  {:else}
    <StatusBar />
    {#if tuneRunning || tuneBanner || shownAlerts.length}
      <div class="space-y-1.5" data-testid="alerts">
        {#each shownAlerts as a (a.key)}
          <Notice tone="danger" role="alert" testid="alert" clamp={a.text} ondismiss={() => hideAlert(a)} dismissLabel="Hide this alert">
            {#snippet icon()}<TriangleAlert size={16} />{/snippet}
            {a.text}
            {#snippet action()}<a class="{ACT} text-danger" href={'#' + a.href}>{a.act}</a>{/snippet}
          </Notice>
        {/each}
        {#if tuneRunning}
          <Notice label="Guided audio test" testid="tune-running">
            {#snippet icon()}<SlidersHorizontal size={16} />{/snippet}
            {tuneRunningText(node.radio)}
            {#snippet action()}<a class="{ACT} text-warn" href={TUNE_HREF} data-testid="tune-running-open">Open</a><button type="button" class="{ACT} text-warn" disabled={!!slotUi.busy} data-testid="tune-running-cancel" onclick={cancelTune}>{slotUi.busy === 'tunecancel' ? 'Cancelling…' : 'Cancel'}</button>{/snippet}
          </Notice>
        {/if}
        {#if tuneBanner}
          <Notice label="Tune your audio" testid="tune-banner" ondismiss={dismissTune}>
            {#snippet icon()}<SlidersHorizontal size={16} />{/snippet}
            Your radio audio isn't tuned yet.
            {#snippet action()}<a class="{ACT} text-warn" href={TUNE_HREF} data-testid="tune-now">Tune now</a>{/snippet}
          </Notice>
        {/if}
      </div>
    {/if}
    <HatHint />
    <VocoderBanner />

    <!-- The station row: the mode chips (from lg) and the schedule with its Pause switch pushed to the right; it wraps, and below lg holds only the schedule. -->
    <div class="-mt-1.5 mb-1.5 flex-wrap items-center gap-1.5 {app.schedules?.schedules.length ? 'flex' : 'hidden lg:flex'}" data-testid="station-row">
      <ModeChips />
      <SchedulesCard inline />
    </div>

    <section aria-label="Radio">
      <SlotCards />
    </section>

    <section aria-label="Last heard" class="pt-1">
      <h2 class="mb-0.5 text-[11px] font-semibold uppercase tracking-[0.14em] text-muted">Last heard</h2>
      {#if feed.length === 0}
        <p class="py-4 text-sm text-muted" data-testid="activity-empty">Nothing heard yet.</p>
      {:else}
        <HeardList rows={feed} testid="activity" tag={hatSplit} />
      {/if}
    </section>
  {/if}
</div>
