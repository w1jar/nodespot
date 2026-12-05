<script lang="ts">
  // Dashboard hint: the last few DMR transmissions on a hat were all too loud or all too quiet. Dismissible; links to the Audio tab.
  import { app } from '../lib/store.svelte';
  import { HAT_HREF, hintVisible, loadDismissed, nextDismissed, saveDismissed, trendText } from '../lib/hatlevel';
  import SlidersHorizontal from '@lucide/svelte/icons/sliders-horizontal';

  let dismissed = $state(loadDismissed());
  const trend = $derived(app.node?.running ? app.node.radio.hatTrend : undefined);
  $effect(() => { const n = nextDismissed(trend, dismissed); if (n !== dismissed) { dismissed = n; saveDismissed(n); } });
</script>

{#if hintVisible(trend, dismissed)}
  <section class="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-md border border-warn/50 bg-warn/10 px-3 py-2 text-sm" aria-label="Radio level" data-testid="hat-hint">
    <SlidersHorizontal size={15} class="shrink-0 text-warn" aria-hidden="true" />
    <p class="min-w-0 flex-1 basis-48">{trendText(trend)}</p>
    <div class="flex shrink-0 items-center gap-2">
      <a class="btn btn-primary btn-sm" href={HAT_HREF} data-testid="hat-hint-open">Check it</a>
      <button type="button" class="btn btn-sm" data-testid="hat-hint-dismiss" onclick={() => { dismissed = trend ?? ''; saveDismissed(dismissed); }}>Dismiss</button>
    </div>
  </section>
{/if}
