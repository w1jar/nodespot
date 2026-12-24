<script lang="ts">
  import { untrack } from 'svelte';
  import { cachedFlag, loadFlag } from '../lib/flags';
  // The country flag of a caller, an SVG (flag-icons, 4:3, square, no outline), sized in the CSS cap unit of the callsign's monospace font: 15% taller
  // than the capitals and centred on them (a solid flag exactly cap high looks smaller than the letters). The em values before the cap ones are for
  // browsers without cap. The images are loaded one by one, when a caller needs them. Nothing is shown without a known code.
  // `size` (a CSS length, the height) is for a large flag beside the text instead of one in a line of it.
  let { cc = '', country = '', size = '' }: { cc?: string; country?: string; size?: string } = $props();
  const flags = import.meta.glob('/node_modules/flag-icons/flags/4x3/*.svg', { query: '?url', import: 'default' }) as Record<string, () => Promise<string>>;
  // The URLs are cached (lib/flags), so a remounted flag, as when the tile swaps between the live caller and the last heard, shows at once.
  let src = $state(untrack(() => (cc ? (cachedFlag(cc) ?? '') : '')));
  $effect(() => {
    const code = cc;
    let live = true;
    const hit = code ? cachedFlag(code) : undefined;
    if (hit) src = hit;
    else {
      // Not loaded yet (a new caller's country, or none): show nothing until it is.
      src = '';
      if (code) void loadFlag(code, flags).then((u) => { if (live && u) src = u; });
    }
    return () => { live = false; };
  });
</script>

{#if src}
  <span class={size ? 'block shrink-0' : 'ml-2 inline-block font-mono'} style={size ? `height: ${size}; width: calc(${size} * 4 / 3)` : 'height: 0.83em; width: 1.1em; vertical-align: -0.05em; height: calc(1cap * 1.15); width: calc(1cap * 1.5333); vertical-align: calc(-0.075cap)'} title={country || undefined} role="img" aria-label={country || cc.toUpperCase()} data-testid="caller-flag"><img {src} alt="" class="block h-full w-full" draggable="false" /></span>
{/if}
