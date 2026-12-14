<script lang="ts">
  // The country flag of a caller, an SVG (country-flag-icons, 3:2) sized in em so it matches the cap height of the text next to it. The images are
  // loaded one by one, when a caller needs them. Nothing is shown without a known code.
  let { cc = '', country = '' }: { cc?: string; country?: string } = $props();
  const flags = import.meta.glob('/node_modules/country-flag-icons/3x2/*.svg', { query: '?url', import: 'default' }) as Record<string, () => Promise<string>>;
  let src = $state('');
  $effect(() => {
    const load = Object.entries(flags).find(([k]) => k.endsWith(`/${cc.toUpperCase()}.svg`))?.[1];
    let live = true;
    src = '';
    if (cc && load) void load().then((u) => { if (live) src = u; }, () => {});
    return () => { live = false; };
  });
</script>

{#if src}
  <span class="ml-2 inline-block h-[0.75em] w-[1.125em] align-baseline" title={country || undefined} role="img" aria-label={country || cc.toUpperCase()} data-testid="caller-flag"><img {src} alt="" class="block h-full w-full rounded-[2px] ring-1 ring-black/20" draggable="false" /></span>
{/if}
