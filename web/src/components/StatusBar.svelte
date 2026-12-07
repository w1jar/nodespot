<script lang="ts">
  // The Dashboard's status bar: the callsign and small glyphs (radio, PTT, COS, station ID, the schedule) in one quiet row. Muted unless
  // something is on or needs a look (PTT keyed red, COS open green, ID due amber); an attention dot shows while a schedule runs, schedules are
  // paused or the node is down. Tapping it opens the Station sheet: the radio state in words, the audio levels, the schedule controls, the
  // system status and the restart buttons.
  import { api } from '../lib/api';
  import { app, clock } from '../lib/store.svelte';
  import { scheduleBrief, statusGlyphs, statusOpen, type StatusGlyph } from '../lib/dashboard';
  import type { RadioLevels, Reading } from '../lib/types';
  import Dialog from './Dialog.svelte';
  import SchedulesCard from './SchedulesCard.svelte';
  import Footer from './Footer.svelte';
  import RadioTower from '@lucide/svelte/icons/radio-tower';
  import CalendarClock from '@lucide/svelte/icons/calendar-clock';
  import ChevronDown from '@lucide/svelte/icons/chevron-down';

  const node = $derived(app.node!);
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
  const label = $derived(`${node.callsign || 'Station'}: ${glyphs.map((g) => g.label).join(', ')}. Open the station details`);
</script>

<button type="button" class="-mx-1 flex min-h-11 w-[calc(100%+0.5rem)] items-center gap-2.5 rounded-lg px-1 text-left hover:bg-surface-2/60" aria-haspopup="dialog" aria-label={label} data-testid="status-toggle" onclick={() => (open = true)}>
  <span class="inline-flex shrink-0 items-center gap-1.5 text-[15px] font-semibold" data-testid="station-card"><RadioTower size={15} class="text-accent" aria-hidden="true" />{node.callsign || 'Station'}</span>
  <span class="no-scrollbar flex min-w-0 flex-1 items-center gap-2.5 overflow-hidden text-[11px] font-semibold uppercase tracking-wider">
    {#each glyphs as g (g.key)}
      <span class="inline-flex shrink-0 items-center gap-1 {TONE[g.tone]} {g.key === 'sched' ? 'normal-case tracking-normal' : ''} {g.key === 'radio' && g.tone === 'ok' ? 'max-sm:hidden' : ''}" title={g.label} data-testid={TID[g.key]} data-on={on(g)}>
        {#if g.key === 'sched'}<CalendarClock size={12} class="shrink-0" aria-hidden="true" /><span class="truncate">{g.text}</span>
        {:else}{#if g.key !== 'id'}<span class="size-1.5 rounded-full {on(g) ? 'bg-current' : 'bg-muted/40'}" aria-hidden="true"></span>{/if}{g.text}{/if}
      </span>
    {/each}
  </span>
  {#if attention}<span class="size-2 shrink-0 rounded-full bg-warn" data-testid="status-attention" title="Something needs a look" aria-hidden="true"></span>{/if}
  <ChevronDown size={16} class="shrink-0 text-muted" aria-hidden="true" />
</button>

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
        <div class="rounded-lg bg-surface-2/70 px-3 py-2"><dt class="text-[11px] uppercase tracking-wide text-muted">RX level</dt><dd class="font-mono text-lg font-semibold tabular-nums">{db(lv.Rx)}</dd></div>
        <div class="rounded-lg bg-surface-2/70 px-3 py-2"><dt class="text-[11px] uppercase tracking-wide text-muted">TX level</dt><dd class="font-mono text-lg font-semibold tabular-nums">{db(lv.Tx)}</dd></div>
      </dl>
    {/if}
    <SchedulesCard />
    <p class="text-xs text-muted">The licensee is responsible for identifying the station.</p>
    <Footer />
  </div>
</Dialog>
