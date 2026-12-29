<script lang="ts">
  // The Listen speaker in the Now calling bar: the same button as the Dashboard tile's (SlotCards), on every page. Clicking toggles Listen on the tile (an AudioContext
  // is created in the click, so the browser lets it play). On the Now Calling map it has a label (not on a phone held upright, where only the speaker fits) and `follow`: it listens as Auto Listen does, so a display goes on
  // playing after a mode or reflector change and PTT is not armed; slot -1, or a tile that is not connected, is waited for.
  import { app } from '../lib/store.svelte';
  import { listen, setAuto, stopListen, toggleListen } from '../lib/listen.svelte';
  import { releaseAfterPointer } from '../lib/focusmode';
  import { hearText, novocPopover } from '../lib/listen';
  import { listenNoVocoder, trackVocoder } from '../lib/vocoder.svelte';
  import { silent } from '../lib/audioprefs';
  import { audio } from '../lib/audioprefs.svelte';
  import VocoderAction from './VocoderAction.svelte';
  import VolumeX from '@lucide/svelte/icons/volume-x';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  let { slot, label = '', follow = false }: { slot: number; label?: string; follow?: boolean } = $props();
  const noVoc = $derived(listenNoVocoder());
  $effect(() => trackVocoder());
  const hear = $derived(follow ? listen.status !== 'off' : listen.slot === slot);
  const muted = $derived(hear && silent(audio));
  const text = $derived((label ? `${label}: ` : '') + hearText({ noVoc, hear }) + (muted ? ', muted' : ''));
  function toggle() {
    if (!follow) toggleListen(slot);
    else if (hear) stopListen();
    else setAuto(true); // ListenKeeper binds the tile
  }
  const pop = $derived(novocPopover(app.node?.vocoder));
  let warnOpen = $state(false);
  $effect(() => { if (!noVoc) warnOpen = false; });
</script>

<span class="relative flex shrink-0 items-center" data-testid="bar-hear-wrap">
  <button type="button" class="relative {label ? 'flex h-11 items-center gap-2 rounded-[10px] px-3.5 font-semibold max-[600px]:px-[11px]' : 'grid size-11 place-items-center rounded'} shrink-0 transition-colors hover:bg-fg/10 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-accent {hear ? 'text-accent' : ''}"
    aria-pressed={hear} aria-label={text} title={text} data-testid="bar-hear" data-slot={slot} data-status={hear ? listen.status : noVoc ? 'novocoder' : 'off'}
    onclick={(e) => { if (noVoc && !hear) warnOpen = !warnOpen; else { toggle(); releaseAfterPointer(e); } }}>
    {#if hear}
      <span class="relative flex" aria-hidden="true"><svg aria-hidden="true" class="listen-on" class:pulse={listen.status === 'connecting'} xmlns="http://www.w3.org/2000/svg" width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M11 4.702a.705.705 0 0 0-1.203-.498L6.413 7.587A1.4 1.4 0 0 1 5.416 8H3a1 1 0 0 0-1 1v6a1 1 0 0 0 1 1h2.416a1.4 1.4 0 0 1 .997.413l3.383 3.384A.705.705 0 0 0 11 19.298z" /><path class="arc1" d="M16 9a5 5 0 0 1 0 6" /><path class="arc2" d="M19.364 18.364a9 9 0 0 0 0-12.728" /></svg>{#if muted}<span data-testid="hear-muted"><TriangleAlert size={11} class="absolute -right-1.5 -top-1.5 text-warn" /></span>{/if}</span>
      <!-- With the map's label the button has an edge: the meter keeps clear of it, as wide as the icon and the text. -->
      <span class="absolute flex items-center justify-center {label ? 'inset-x-3.5 bottom-1.5 max-[600px]:inset-x-[11px]' : 'inset-x-[7px] bottom-0 h-[9px]'}" aria-hidden="true"><span class="h-[3px] w-full overflow-hidden rounded-full bg-accent/25"><span class="block h-full rounded-full bg-accent" style="width: {Math.round(listen.level * 100)}%"></span></span></span>
    {:else if noVoc}
      <span class="relative" aria-hidden="true"><VolumeX size={22} /><TriangleAlert size={11} class="absolute -right-1.5 -top-1.5 text-warn" /></span>
    {:else}
      <VolumeX size={22} aria-hidden="true" />
    {/if}
    {#if label}<span class="max-[600px]:hidden" aria-hidden="true">{label}</span>{/if}
  </button>
  {#if noVoc && !hear && warnOpen}
    <div class="absolute left-0 top-full z-20 mt-1 w-64 rounded-md border border-line bg-surface p-3 text-left text-sm text-fg shadow-lg" role="group" aria-label="Digital voice needs the vocoder" data-testid="bar-hear-novoc">
      <p>{pop.text}</p>
      <div class="mt-2 flex flex-wrap items-center gap-2"><VocoderAction cls="btn btn-primary min-h-11" testid="bar-hear-install" onleave={() => (warnOpen = false)} /></div>
    </div>
  {/if}
</span>
