<script lang="ts">
  // The receive tuner for the MMDVM hat: the node restarts into a tuning mode, retunes the hat's receive offset by itself
  // while a handheld transmits, and suggests the offset with the lowest BER. In this mode the hat only receives.
  import { api, lostConnection } from '../../lib/api';
  import { toast, toastError } from '../../lib/toast.svelte';
  import { RXTUNE_CONFIRM, RXTUNE_INTRO, berText, chartOf, mhzText, offsetText, closeText, progressPct, progressText, resultLine, stateText } from '../../lib/rxtune';
  import type { RXTune } from '../../lib/types';
  import Confirm from '../Confirm.svelte';

  let { onsaved }: { onsaved?: () => void } = $props();
  let t = $state<RXTune | null>(null), busy = $state(''), trans = $state<'' | 'start' | 'back'>(''), askStart = $state(false);
  let transSince = 0, nowMs = $state(Date.now());

  async function refresh() {
    try {
      const r = await api.rxTune();
      t = r;
      if (trans === 'start' && r.active) trans = '';
      else if (trans === 'back' && !r.active) { trans = ''; toast('The node is back to normal'); onsaved?.(); }
    } catch { /* the node restarts; keep asking */ }
  }
  $effect(() => {
    refresh();
    const id = setInterval(() => {
      nowMs = Date.now();
      if (t?.active || trans) {
        if (trans && Date.now() - transSince > 120000) { trans = ''; toast('The node did not answer in time', 'error'); }
        void refresh();
      }
    }, 1000);
    return () => clearInterval(id);
  });

  async function act(action: 'start' | 'save' | 'discard' | 'again', offsetHz?: number) {
    busy = action;
    try {
      t = await api.rxTuneAction(action, offsetHz);
      if (action === 'start') { trans = 'start'; transSince = Date.now(); }
      else if (action === 'save' || action === 'discard') { trans = 'back'; transSince = Date.now(); }
    } catch (e) {
      if (lostConnection(e) && action !== 'again') { trans = action === 'start' ? 'start' : 'back'; transSince = Date.now(); }
      else toastError(e);
    } finally { busy = ''; }
  }

  const text = $derived(stateText(t));
  const chart = $derived(t?.points?.length ? chartOf(t.points, t.savedHz, t.result?.offsetHz) : null);
  const closes = $derived(closeText(t?.until, nowMs));
  const r = $derived(t?.result);
</script>

<div class="rounded-md border border-line p-3 text-sm" data-testid="rxtune">
  <p class="font-medium">Receive tuner</p>

  {#if trans === 'start'}
    <p class="mt-1 text-muted" role="status" data-testid="rxtune-wait">The node restarts into the tuning mode. This takes a few seconds…</p>
  {:else if trans === 'back'}
    <p class="mt-1 text-muted" role="status" data-testid="rxtune-wait">The node restarts back to normal. This takes a few seconds…</p>
  {:else if !t?.active}
    <p class="mt-1 text-xs text-muted">{RXTUNE_INTRO}</p>
    {#if t?.unavailable}
      <p class="mt-2 text-xs text-warn" data-testid="rxtune-unavailable">{t.unavailable}</p>
    {:else if t}
      <button type="button" class="btn btn-sm btn-accent-outline mt-2" disabled={!!busy} onclick={() => (askStart = true)} data-testid="rxtune-start">{busy === 'start' ? 'Starting…' : 'Start receive tuner'}</button>
    {/if}
  {:else}
    <p class="mt-1 text-xs text-muted">The hat only receives now, and the node's modes do not use it.{closes && (t.state === 'done' || t.state === 'failed') ? ` ${closes}.` : ''}</p>
    {#if t.rxFreqHz && t.state !== 'done' && t.state !== 'failed'}
      <p class="mt-2" data-testid="rxtune-setup">Key a DMR handheld once on a simplex channel on <b class="font-mono">{mhzText(t.rxFreqHz)}</b> with color code <b>{t.colorCode}</b>, near the hat.</p>
    {/if}
    {#if text && t.state !== 'done'}
      <p class="mt-2 flex flex-wrap items-center gap-2" role="status" data-testid="rxtune-state" class:text-danger={t.state === 'failed'}>
        <span>{text}</span>
        {#if t.undecodedHz === undefined}<span class="badge" class:text-ok={t.keyed} data-testid="rxtune-heard">{t.keyed ? 'Heard' : t.state === 'measuring' ? 'No decode here yet' : 'Not heard'}</span>{/if}
        {#if t.keyed && t.liveBer !== undefined}<span class="tabular-nums text-muted" data-testid="rxtune-live">BER {berText(t.liveBer)}</span>{/if}
      </p>
    {/if}
    {#if t.state === 'failed' && t.error}<p class="mt-1 text-danger" data-testid="rxtune-error">{t.error}</p>{/if}
    {#if t.state === 'measuring' || t.state === 'waiting'}
      <div class="mt-2" data-testid="rxtune-progress">
        <div class="h-2 w-full overflow-hidden rounded bg-surface-2" role="progressbar" aria-valuemin="0" aria-valuemax="100" aria-valuenow={progressPct(t)}><div class="h-full bg-accent" style="width:{progressPct(t)}%"></div></div>
        <p class="mt-1 text-xs text-muted tabular-nums">{progressText(t)}</p>
      </div>
    {/if}

    {#if chart}
      <svg viewBox="0 0 {chart.w} {chart.h}" class="mt-2 w-full max-w-xl" role="img" aria-label="BER by receive offset" data-testid="rxtune-chart">
        {#each chart.yTicks as k}
          <line x1={chart.left} x2={chart.w - chart.right} y1={k.y} y2={k.y} stroke="var(--line)" stroke-width="1" />
          <text x={chart.left - 4} y={k.y + 3} text-anchor="end" font-size="10" fill="var(--muted)">{k.label}</text>
        {/each}
        {#each chart.xTicks as k}
          <line x1={k.x} x2={k.x} y1={chart.h - chart.bottom} y2={chart.h - chart.bottom + 3} stroke="var(--muted)" />
          <text x={k.x} y={chart.h - 6} text-anchor="middle" font-size="10" fill="var(--muted)">{k.label}</text>
        {/each}
        <text x={chart.left} y={chart.deafY + 3} font-size="9" fill="var(--muted)" dx="-36">no decode</text>
        {#if chart.savedX !== null}
          <line x1={chart.savedX} x2={chart.savedX} y1={chart.top - 4} y2={chart.h - chart.bottom} stroke="var(--muted)" stroke-width="1.5" stroke-dasharray="4 3" />
        {/if}
        {#if chart.bestX !== null}
          <line x1={chart.bestX} x2={chart.bestX} y1={chart.top - 4} y2={chart.h - chart.bottom} stroke="var(--ok)" stroke-width="1.5" />
        {/if}
        {#each chart.dots as d}
          {#if d.deaf}
            <text x={d.x} y={d.y + 4} text-anchor="middle" font-size="11" fill="var(--danger)"><title>{offsetText(d.offsetHz)}: no decode</title>×</text>
          {:else}
            <circle cx={d.x} cy={d.y} r="3.5" fill="var(--accent)"><title>{offsetText(d.offsetHz)}: BER {berText(d.ber)}</title></circle>
          {/if}
        {/each}
      </svg>
      <p class="text-xs text-muted">Offset in Hz, BER in percent. The dashed line is the saved offset{r ? ', the green line the suggested one' : ''}. A cross means nothing was decoded.</p>
    {/if}

    {#if t.state === 'done'}
      <p class="mt-2 text-lg font-semibold text-ok" role="status" data-testid="rxtune-done">{text}</p>
    {/if}
    {#if t.state === 'done' && r}
      <p class="mt-2 font-medium" data-testid="rxtune-result">{resultLine(r, t.savedHz)}</p>
      {#if r.flat}<p class="mt-1 text-xs text-muted" data-testid="rxtune-flat">Every offset was equally good, so the saved one is fine.</p>{/if}
      {#if r.edge}<p class="mt-1 text-xs text-warn" data-testid="rxtune-edge">The good range reaches the end of the search, so the best offset may lie beyond it. Search again to search around {offsetText(r.offsetHz)}.</p>{/if}
      <div class="mt-2 flex flex-wrap gap-2">
        <button type="button" class="btn btn-sm btn-accent-outline" disabled={!!busy} onclick={() => act('save', r.offsetHz)} data-testid="rxtune-save">Save {offsetText(r.offsetHz)}</button>
        <button type="button" class="btn btn-sm" disabled={!!busy} onclick={() => act('again')} data-testid="rxtune-again">Search again</button>
        <button type="button" class="btn btn-sm" disabled={!!busy} onclick={() => act('discard')} data-testid="rxtune-discard">Close without saving</button>
      </div>
    {:else if t.state === 'failed'}
      <div class="mt-2 flex flex-wrap gap-2">
        <button type="button" class="btn btn-sm btn-accent-outline" disabled={!!busy} onclick={() => act('again')} data-testid="rxtune-again">Again</button>
        <button type="button" class="btn btn-sm" disabled={!!busy} onclick={() => act('discard')} data-testid="rxtune-discard">Close</button>
      </div>
    {:else}
      <div class="mt-2"><button type="button" class="btn btn-sm" disabled={!!busy} onclick={() => act('discard')} data-testid="rxtune-discard">Stop and close</button></div>
    {/if}
  {/if}
</div>

<Confirm bind:open={askStart} title="Start receive tuner" message={RXTUNE_CONFIRM} confirmLabel="Start" onconfirm={() => act('start')} />
