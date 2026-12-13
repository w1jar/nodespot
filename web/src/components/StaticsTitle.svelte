<script lang="ts">
  // The statics title on one line: lists as many statics as fit the width of the line (at most 4), the rest as "+N".
  import { STATICS_MAX, staticsHead, type StaticsFit } from '../lib/tglist';
  import { fitCount, textWidth } from '../lib/fitstatics';
  let { fit }: { fit: StaticsFit } = $props();
  let host = $state<HTMLElement>();
  let width = $state(0);
  const n = $derived.by(() => {
    if (!host || !width) return Math.min(STATICS_MAX, fit.tgs.length);
    return fitCount(fit, (t) => textWidth(host!.parentElement ?? host!, t) <= width);
  });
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

<span bind:this={host}>{staticsHead(fit, n)}</span>
