<script lang="ts">
  // Dashboard hint: the last few DMR transmissions on a hat were all too loud or all too quiet. Dismissible; links to the Levels page.
  import { app } from '../lib/store.svelte';
  import { HAT_HREF, hintVisible, loadDismissed, nextDismissed, saveDismissed, trendText } from '../lib/hatlevel';
  import Notice from './Notice.svelte';
  import SlidersHorizontal from '@lucide/svelte/icons/sliders-horizontal';

  let dismissed = $state(loadDismissed());
  const trend = $derived(app.node?.running ? app.node.radio.hatTrend : undefined);
  $effect(() => { const n = nextDismissed(trend, dismissed); if (n !== dismissed) { dismissed = n; saveDismissed(n); } });
</script>

{#if hintVisible(trend, dismissed)}
  <Notice label="Radio level" testid="hat-hint" ondismiss={() => { dismissed = trend ?? ''; saveDismissed(dismissed); }}>
    {#snippet icon()}<SlidersHorizontal size={16} />{/snippet}
    {trendText(trend)}
    {#snippet action()}<a class="inline-flex min-h-11 items-center px-2 font-semibold text-warn underline-offset-2 hover:underline" href={HAT_HREF} data-testid="hat-hint-open">Check it</a>{/snippet}
  </Notice>
{/if}
