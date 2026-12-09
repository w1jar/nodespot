<script lang="ts">
  // The QSOs in progress as a small floating panel (not modal; the page stays usable). It lives on the node's data, so it
  // is back after a reload and in other browsers. Collapsible to a single line.
  import { onMount } from 'svelte';
  import { loadQsoDefaults, logAnyway, openExisting, qsoState, refreshOpenQsos, watchOpenQsos } from '../lib/qso.svelte';
  import QsoPanelItem from './QsoPanelItem.svelte';
  import ClockWarn from './QsoClockWarn.svelte';
  import Dialog from './Dialog.svelte';
  import ChevronDown from '@lucide/svelte/icons/chevron-down';
  import ChevronUp from '@lucide/svelte/icons/chevron-up';

  onMount(() => { void refreshOpenQsos(); void loadQsoDefaults(); watchOpenQsos(); });
  let collapsed = $state(false);
  // Opening a new QSO expands the panel.
  $effect(() => { if (qsoState.panelOpen) collapsed = false; });
  let dupOpen = $state(false);
  $effect(() => { dupOpen = !!qsoState.dup; });
  $effect(() => { if (!dupOpen && qsoState.dup) qsoState.dup = null; });
  const n = $derived(qsoState.open.length);
</script>

{#if n > 0}
  <aside class="fixed bottom-2 right-2 z-40 w-[min(22rem,calc(100vw-1rem))] rounded-md border border-line bg-surface shadow-lg" aria-label="QSOs in progress" data-testid="qso-panel">
    <button class="flex w-full items-center gap-1.5 px-2 py-1 text-left text-xs font-semibold" aria-expanded={!collapsed} onclick={() => { collapsed = !collapsed; qsoState.panelOpen = !collapsed; }}>
      <span class="size-2 rounded-full bg-ok" aria-hidden="true"></span>
      <span class="uppercase tracking-wide text-muted">QSO in progress</span>{#if n > 1}<span class="badge">{n}</span>{/if}
      <span class="ml-auto text-muted">{#if collapsed}<ChevronUp size={14} />{:else}<ChevronDown size={14} />{/if}</span>
    </button>
    {#if !collapsed}
      <div class="px-2"><ClockWarn /></div>
      <ul class="max-h-[60dvh] overflow-y-auto">
        {#each qsoState.open as q (q.id)}<QsoPanelItem qso={q} />{/each}
      </ul>
    {/if}
  </aside>
{/if}

<Dialog bind:open={dupOpen} title="QSO logged already">
  <p class="text-sm">A QSO with this call and start time is in the log already. Open it, or log another one anyway?</p>
  {#snippet footer()}
    <button class="btn" onclick={logAnyway}>Log another</button>
    <button class="btn btn-primary" onclick={openExisting}>Open existing</button>
  {/snippet}
</Dialog>
