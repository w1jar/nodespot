<script lang="ts">
  // "Past QSOs": the QSOs already logged with one call (exact match), newest first, in a dialog opened from the Dashboard tile and the caller sheet.
  // Times are UTC, as everywhere on the Dashboard. The full log is one link away.
  import { api } from '../lib/api';
  import { modeTitle } from '../lib/modes';
  import { fmtTime, where } from '../lib/qso';
  import { navigate } from '../lib/router.svelte';
  import type { Qso } from '../lib/types';
  import { notePastCount } from '../lib/pastqsos.svelte';
  import Dialog from './Dialog.svelte';

  let { open = $bindable(false), call }: { open: boolean; call: string } = $props();
  const LIMIT = 50;
  let items = $state<Qso[]>([]), total = $state(0), loading = $state(false), error = $state('');
  let seq = 0;
  $effect(() => {
    if (!open || !call) return;
    const n = ++seq, c = call;
    items = []; total = 0; error = ''; loading = true;
    api.qsos({ call: c, limit: LIMIT }).then((p) => { if (n === seq) { items = p.items; total = p.total; notePastCount(c, p.total); } })
      .catch((e) => { if (n === seq) error = e instanceof Error ? e.message : 'Could not load the QSOs'; })
      .finally(() => { if (n === seq) loading = false; });
  });
  function openLog() { open = false; navigate(`/qso?q=${encodeURIComponent(call)}`); }
</script>

<Dialog bind:open title="QSOs with {call}" wide testid="past-qsos">
  {#if loading}
    <p class="text-sm text-muted" role="status">Loading…</p>
  {:else if error}
    <p class="text-sm text-danger" role="alert" data-testid="past-qsos-error">{error}</p>
  {:else if items.length === 0}
    <p class="text-sm text-muted" data-testid="past-qsos-empty">No QSO logged with {call} yet.</p>
  {:else}
    <ul class="divide-y divide-line/50 text-[13px]" data-testid="past-qsos-list" aria-label="QSOs with {call}">
      {#each items as x (x.id)}
        <li class="flex flex-col gap-0.5 py-2 first:pt-0 sm:flex-row sm:flex-wrap sm:items-baseline sm:gap-x-3">
          <span class="whitespace-nowrap font-mono">{fmtTime(x.timeOn, 'utc', false)} UTC</span>
          <span class="flex min-w-0 flex-wrap items-baseline gap-x-3 gap-y-0.5">
            <span class="whitespace-nowrap font-semibold">{modeTitle(x.mode)}</span>
            {#if where(x)}<span class="whitespace-nowrap font-mono">{where(x)}</span>{/if}
            {#if x.band}<span class="whitespace-nowrap font-mono text-muted">{x.band}</span>{/if}
            {#if !x.timeOff}<span class="badge border-ok text-ok">In progress</span>{/if}
          </span>
          {#if x.notes}<span class="min-w-0 break-words text-muted sm:basis-full">{x.notes}</span>{/if}
        </li>
      {/each}
    </ul>
    {#if total > items.length}<p class="mt-2 text-xs text-muted" data-testid="past-qsos-count">{items.length} of {total}</p>{/if}
  {/if}
  {#snippet footer()}
    {#if items.length > 0}<button type="button" class="btn" data-testid="past-qsos-log" onclick={openLog}>Open in QSO log</button>{/if}
    <button type="button" class="btn btn-primary" onclick={() => (open = false)}>Close</button>
  {/snippet}
</Dialog>
