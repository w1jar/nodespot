<script lang="ts">
  // The country flag of a caller, an SVG (flag-icons, 4:3, square, no outline), sized in the CSS cap unit of the callsign's monospace font: 15% taller
  // than the capitals and centred on them (a solid flag exactly cap high looks smaller than the letters). The em values before the cap ones are for
  // browsers without cap. The images are loaded one by one, when a caller needs them. Nothing is shown without a known code.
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
  <span class="ml-2 inline-block font-mono" style="height: 0.83em; width: 1.1em; vertical-align: -0.05em; height: calc(1cap * 1.15); width: calc(1cap * 1.5333); vertical-align: calc(-0.075cap)" title={country || undefined} role="img" aria-label={country || cc.toUpperCase()} data-testid="caller-flag"><img {src} alt="" class="block h-full w-full" draggable="false" /></span>
{/if}
