<script lang="ts">
  // The statics title on one line: lists as many statics as fit the width of the line (at most 4), the rest as "+N".
  import { STATICS_MAX, staticsHead, staticsParts, type StaticsFit } from '../lib/tglist';
  import { fitCount, textWidth } from '../lib/fitstatics';
  let { fit }: { fit: StaticsFit } = $props();
  let host = $state<HTMLElement>();
  let width = $state(0);
  const n = $derived.by(() => {
    if (!host || !width) return Math.min(STATICS_MAX, fit.tgs.length);
    return fitCount(fit, (t) => textWidth(host!.parentElement ?? host!, t) <= width);
  });
  const parts = $derived(staticsParts(fit, n));
  $effect(() => {
    const p = host?.parentElement;
    if (!p) return;
    width = p.clientWidth;
    if (typeof ResizeObserver === 'undefined') return;
    const ro = new ResizeObserver(() => { width = p.clientWidth; });
    ro.observe(p);
    return () => ro.disconnect();
  });
</script>

<!-- Fitting measures the plain text, a bit wider than the tight dots below, so it stays safe. -->
<span bind:this={host} aria-label={staticsHead(fit, n)}>{parts.lead}{#each parts.tgs as t, i}{#if i > 0}<span class="mx-[0.35em] align-middle text-[0.7em] font-normal text-muted" aria-hidden="true">·</span>{/if}{t}{/each}{#if parts.more > 0} +{parts.more}{/if}</span>
