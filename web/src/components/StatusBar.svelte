<script lang="ts">
  // The Dashboard's status bar: the callsign and small glyphs (radio, PTT, COS, station ID) in one quiet row, and with schedules the next one with its Pause switch (a second line on a phone); with none, a muted "No schedules · Add one" link to the schedules page. Muted unless
  // something is on or needs a look (PTT keyed red, COS open green, ID due amber); an attention dot shows while a schedule runs, schedules are
  // paused or the node is down. Tapping it opens the Station sheet: the radio state in words, the audio levels, the schedule controls, the
  // system status and the restart buttons.
  import { api } from '../lib/api';
  import { app, clock, setSchedulesEnabled } from '../lib/store.svelte';
  import { toastError } from '../lib/toast.svelte';
  import { countdown, evLabel, fmtAt, nextShort, nodeParts } from '../lib/schedules';
  import { scheduleBrief, statusGlyphs, statusOpen, type StatusGlyph } from '../lib/dashboard';
  import type { RadioLevels, Reading } from '../lib/types';
  import ChevronRight from '@lucide/svelte/icons/chevron-right';
  import Dialog from './Dialog.svelte';
  import Toggle from './Toggle.svelte';
  import SchedulesCard from './SchedulesCard.svelte';
  import Footer from './Footer.svelte';
  import ChevronDown from '@lucide/svelte/icons/chevron-down';
  import SlidersHorizontal from '@lucide/svelte/icons/sliders-horizontal';
  import { silent } from '../lib/audioprefs';
  import { audio } from '../lib/audioprefs.svelte';

  let { audioOpen = false, onaudio }: { /** The audio panel under the bar is open. */ audioOpen?: boolean; onaudio: (e: MouseEvent) => void } = $props();
  const node = $derived(app.node!);
  const quiet = $derived(silent(audio));
  const audioLabel = $derived(`Audio levels and devices${quiet ? ': Listen is muted' : ''}`);
  const sched = $derived(scheduleBrief(app.schedules));
  const glyphs = $derived(statusGlyphs(node, sched, clock.now));
  const attention = $derived(statusOpen({ snap: app.schedules, nodeDown: !node.running }));
  let open = $state(false);

  // The sound chip's levels, polled while the sheet is open.
  let lv = $state<RadioLevels | null>(null);
  $effect(() => {
    if (!open || !node.radio.present) return;
    let stop = false;
    const tick = () => api.radio().then((l) => { if (!stop) lv = l; }).catch(() => {});
    tick();
    const t = setInterval(tick, 2000);
    return () => { stop = true; clearInterval(t); };
  });
  const db = (r: Reading | undefined) => (r && Number.isFinite(r.RMSDb) && r.RMSDb > -120 ? `${r.RMSDb.toFixed(0)} dB` : '—');
  const TONE: Record<StatusGlyph['tone'], string> = { ok: 'text-ok', warn: 'text-warn', danger: 'text-danger', muted: 'text-muted' };
  const TID: Record<StatusGlyph['key'], string> = { radio: 'radio-kind', ptt: 'ptt', cos: 'cos', id: 'id-state', sched: 'schedule-brief' };
  const on = (g: StatusGlyph) => g.tone !== 'muted';
  // The schedule item of the line (only with schedules): the Pause switch and "Next Tue 07:00 · EchoLink N1CALL-L" or "Paused"; the sentence in full is its title.
  const snap = $derived(app.schedules);
  const next = $derived(snap?.upcoming[0]);
  const running = $derived(snap ? snap.active.map((a) => ({ a, s: snap.schedules.find((x) => x.id === a.id) })).filter((r) => r.s) : []);
  const schedFull = $derived.by(() => {
    if (!snap) return '';
    if (!snap.enabled) return 'Schedules paused' + (snap.resumeAt ? ' until midnight' : '') + (snap.pausedReason ? ` (${snap.pausedReason})` : '');
    if (next) return `Next: ${evLabel(next)}${next.name ? ` (${next.name})` : ''}, ${fmtAt(next.at, snap.now)}, ${countdown(next.at, clock.now)}`;
    const r = running[0];
    return r ? `Running: ${r.s!.name || evLabel({ ...r.s!, action: 'connect' })} until ${nodeParts(r.a.end).time}` : 'Nothing upcoming';
  });
  const schedText = $derived(!snap ? '' : !snap.enabled ? 'Paused' : next ? nextShort(next, snap.now) : running.length ? 'Running' : 'Nothing upcoming');
  let schedBusy = $state(false);
  async function toggleSched(on: boolean) {
    schedBusy = true;
    try { await setSchedulesEnabled(on); } catch (e) { toastError(e); } finally { schedBusy = false; }
  }
  const label = $derived(`${node.callsign || 'Station'}: ${glyphs.map((g) => g.label).join(', ')}. Open the station details`);
</script>

<!-- The line is a div so the schedule's switch is not a button inside the button: the button covers the line (stretched ::after) and the schedule item sits above it. -->
<div class="relative -mx-1 -mt-2 mb-2 flex w-[calc(100%+0.5rem)] flex-wrap items-center gap-x-2.5 rounded px-1 hover:bg-surface-2/60" data-testid="status-line">
  <button type="button" class="flex min-h-11 min-w-0 flex-1 items-center gap-2.5 text-left after:absolute after:inset-0 after:content-['']" aria-haspopup="dialog" aria-label={label} data-testid="status-toggle" onclick={() => (open = true)}>
    <span class="shrink-0 text-[15px] font-semibold" data-testid="station-card">{node.callsign || 'Station'}</span>
    <span class="no-scrollbar flex min-w-0 flex-1 items-center gap-2.5 overflow-hidden text-[11px] font-semibold uppercase tracking-wider">
      {#each glyphs.filter((g) => g.key !== 'sched') as g (g.key)}
        <span class="inline-flex shrink-0 items-center gap-1 {TONE[g.tone]} {g.key === 'radio' && g.tone === 'ok' ? 'max-sm:hidden' : ''}" title={g.label} data-testid={TID[g.key]} data-on={on(g)}>
          {#if g.key !== 'id'}<span class="size-1.5 rounded-full {on(g) ? 'bg-current' : 'bg-muted/40'}" aria-hidden="true"></span>{/if}{g.text}
        </span>
      {/each}
    </span>
  </button>
  {#if snap?.schedules.length}
    <div class="relative z-10 order-3 flex min-w-0 max-w-full items-center gap-2 text-[13px] font-medium max-sm:-mt-2 max-sm:min-h-9 max-sm:basis-full sm:order-2 sm:max-w-[22rem]" data-testid="schedule-row" title={schedFull}>
      <Toggle tap checked={snap.enabled} disabled={schedBusy} label={snap.enabled ? 'Pause all schedules' : 'Resume schedules'} onchange={toggleSched} />
      <span class="min-w-0 truncate tabular-nums {snap.enabled ? 'text-muted' : 'text-warn'}" aria-hidden="true">{schedText}</span>
      <span class="sr-only">{schedFull}</span>
    </div>
  {:else if snap}
    <div class="relative z-10 order-3 flex min-w-0 max-w-full items-center gap-3 text-[13px] font-medium text-muted max-sm:-mt-2 max-sm:min-h-10 max-sm:basis-full sm:order-2 sm:max-w-[22rem]" data-testid="schedule-empty">
      <span>No schedules</span>
      <a href="#/schedules" class="inline-flex min-h-10 items-center gap-0.5 rounded px-2 text-[13px] font-semibold text-accent hover:underline">Add one<ChevronRight size={14} aria-hidden="true" /></a>
    </div>
  {/if}
  <!-- aria-pressed, not aria-expanded: with that Esc would not end Listen (ListenKeeper). -->
  <button type="button" class="relative z-10 order-2 grid size-11 shrink-0 sm:size-9 place-items-center rounded-md border sm:order-3 {audioOpen ? 'border-accent bg-accent/15 text-accent' : quiet ? 'border-warn text-warn' : 'border-line text-fg hover:bg-surface-2'}"
    aria-pressed={audioOpen} aria-controls={audioOpen ? 'dash-audio-panel' : undefined} aria-label={audioLabel} title={audioLabel} data-testid="dash-audio" onclick={onaudio}><SlidersHorizontal size={20} aria-hidden="true" /></button>
  <span class="pointer-events-none order-2 flex shrink-0 items-center gap-2.5 max-sm:ml-auto sm:order-3">
    {#if attention}<span class="size-2 rounded-full bg-warn" data-testid="status-attention" title="Something needs a look" aria-hidden="true"></span>{/if}
    <ChevronDown size={16} class="text-muted" aria-hidden="true" />
  </span>
</div>

<Dialog bind:open title={node.callsign || 'Station'} sheet testid="status-detail">
  <div class="space-y-4">
    <dl class="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-sm">
      {#each glyphs as g (g.key)}
        <dt class="text-muted">{({ radio: 'Radio', ptt: 'PTT', cos: 'COS', id: 'Station ID', sched: 'Schedule' } as const)[g.key]}</dt>
        <dd class={TONE[g.tone] === 'text-muted' ? '' : TONE[g.tone]}>{g.label}</dd>
      {/each}
    </dl>
    {#if lv}
      <dl class="grid grid-cols-2 gap-2" data-testid="levels">
        <div class="rounded bg-surface-2/70 px-3 py-2"><dt class="text-[11px] uppercase tracking-wide text-muted">RX level</dt><dd class="font-mono text-lg font-semibold tabular-nums">{db(lv.Rx)}</dd></div>
        <div class="rounded bg-surface-2/70 px-3 py-2"><dt class="text-[11px] uppercase tracking-wide text-muted">TX level</dt><dd class="font-mono text-lg font-semibold tabular-nums">{db(lv.Tx)}</dd></div>
      </dl>
    {/if}
    <SchedulesCard />
    <p class="text-xs text-muted">The licensee is responsible for identifying the station.</p>
    <Footer />
  </div>
</Dialog>
