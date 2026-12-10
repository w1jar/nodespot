<script lang="ts">
  // The Listen speaker in the Now calling bar: the same button as the Dashboard tile's (SlotCards), on every page. Clicking toggles Listen on the tile (an AudioContext
  // is created in the click, so the browser lets it play). After a page reload it reads "Tap to resume listening" until it is tapped.
  import { app } from '../lib/store.svelte';
  import { listen, toggleListen } from '../lib/listen.svelte';
  import { hearText, NOVOC_TEXT } from '../lib/listen';
  import { installVocoder, vocoder } from '../lib/vocoder.svelte';
  import { toastError } from '../lib/toast.svelte';
  import VolumeX from '@lucide/svelte/icons/volume-x';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  let { slot }: { slot: number } = $props();
  const noVoc = $derived(!!app.node?.radio.vocoderMissing);
  const hear = $derived(listen.slot === slot);
  const resume = $derived(!hear && listen.resume === slot && !noVoc);
  const text = $derived(hearText({ noVoc, hear, resume }));
  let warnOpen = $state(false);
  $effect(() => { if (!noVoc) warnOpen = false; });
  async function installVoc() { try { await installVocoder(); } catch (e) { toastError(e); } }
</script>

<span class="relative flex shrink-0 items-center" data-testid="bar-hear-wrap">
  <button type="button" class="relative grid size-11 shrink-0 place-items-center rounded transition-colors hover:bg-fg/10 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-accent {hear || resume ? 'text-accent' : ''} {resume ? 'pulse outline outline-2 -outline-offset-2 outline-accent' : ''}"
    aria-pressed={hear} aria-label={text} title={text} data-testid="bar-hear" data-slot={slot} data-status={noVoc ? 'novocoder' : hear ? listen.status : resume ? 'resume' : 'off'}
    onclick={() => { if (noVoc) warnOpen = !warnOpen; else toggleListen(slot); }}>
    {#if hear}
      <svg aria-hidden="true" class="listen-on" class:pulse={listen.status === 'connecting'} xmlns="http://www.w3.org/2000/svg" width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M11 4.702a.705.705 0 0 0-1.203-.498L6.413 7.587A1.4 1.4 0 0 1 5.416 8H3a1 1 0 0 0-1 1v6a1 1 0 0 0 1 1h2.416a1.4 1.4 0 0 1 .997.413l3.383 3.384A.705.705 0 0 0 11 19.298z" /><path class="arc1" d="M16 9a5 5 0 0 1 0 6" /><path class="arc2" d="M19.364 18.364a9 9 0 0 0 0-12.728" /></svg>
      <span class="absolute inset-x-[7px] bottom-0 flex h-[9px] items-center justify-center" aria-hidden="true"><span class="h-[3px] w-full overflow-hidden rounded-full bg-accent/25"><span class="block h-full rounded-full bg-accent" style="width: {Math.round(listen.level * 100)}%"></span></span></span>
    {:else if noVoc}
      <span class="relative" aria-hidden="true"><VolumeX size={22} /><TriangleAlert size={11} class="absolute -right-1.5 -top-1.5 text-warn" /></span>
    {:else}
      <VolumeX size={22} aria-hidden="true" />
    {/if}
  </button>
  {#if noVoc && warnOpen}
    <div class="absolute right-0 top-full z-20 mt-1 w-64 rounded-md border border-line bg-surface p-3 text-left text-sm text-fg shadow-lg" role="group" aria-label="Digital voice needs the vocoder" data-testid="bar-hear-novoc">
      <p>{NOVOC_TEXT}</p>
      {#if vocoder.status?.supported !== false}
        <button type="button" class="btn btn-primary mt-2 min-h-11" disabled={vocoder.status?.job === 'running'} data-testid="bar-hear-install" onclick={installVoc}>{vocoder.status?.job === 'running' ? 'Installing…' : 'Install the vocoder'}</button>
      {/if}
    </div>
  {/if}
</span>
