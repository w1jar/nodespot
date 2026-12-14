<script lang="ts">
  // The country flag of a caller, an SVG (flag-icons, 4:3) sized in the CSS cap unit (0.72em high before it, for browsers without cap) (in the monospace font of the callsign, so 1cap is its cap height) so its top meets the capitals and its bottom sits on the baseline. The images are
  // loaded one by one, when a caller needs them. Nothing is shown without a known code.
  let { cc = '', country = '' }: { cc?: string; country?: string } = $props();
  const flags = import.meta.glob('/node_modules/flag-icons/flags/4x3/*.svg', { query: '?url', import: 'default' }) as Record<string, () => Promise<string>>;
  // flag-icons has no plain "ac" (Ascension Island); its file is named sh-ac, under Saint Helena.
  const alias: Record<string, string> = { ac: 'sh-ac' };
  let src = $state('');
  $effect(() => {
    const code = cc.toLowerCase();
    const load = Object.entries(flags).find(([k]) => k.endsWith(`/${alias[code] ?? code}.svg`))?.[1];
    let live = true;
    src = '';
    if (cc && load) void load().then((u) => { if (live) src = u; }, () => {});
    return () => { live = false; };
  });
</script>

{#if src}
  <span class="ml-2 inline-block align-baseline font-mono" style="height: 0.72em; width: 0.96em; height: 1cap; width: 1.3333cap" title={country || undefined} role="img" aria-label={country || cc.toUpperCase()} data-testid="caller-flag"><img {src} alt="" class="block h-full w-full rounded-[2px] ring-1 ring-black/20" draggable="false" /></span>
{/if}
