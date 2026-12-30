<script lang="ts">
  // The one Listen button, in the header of every page and of the Now Calling map: on or off. Everything else about Listen is in the bar at the bottom (ListenBar).
  // The click creates the AudioContext, so the browser lets it play. `slot` is the timeslot the map shows; elsewhere it starts on the one picked last.
  import { app } from '../lib/store.svelte';
  import { router } from '../lib/router.svelte';
  import { listen, savedSlot, startListen, stopListen } from '../lib/listen.svelte';
  import { releaseAfterPointer } from '../lib/focusmode';
  import { hearText, novocPopover } from '../lib/listen';
  import { startSlot } from '../lib/tiles';
  import { tiles } from '../lib/tiles.svelte';
  import { listenNoVocoder, trackVocoder } from '../lib/vocoder.svelte';
  import VocoderAction from './VocoderAction.svelte';
  import Headphones from '@lucide/svelte/icons/headphones';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';

  // `cls`: the classes of a button in the phone's header row, where the name stands under the icon.
  let { map = false, slot = 0, cls = '' }: { map?: boolean; slot?: number; cls?: string } = $props();
  $effect(() => trackVocoder());
  const on = $derived(listen.status !== 'off');
  /** Off on the Dashboard: blue, so it is easy to find. */
  const call = $derived(!on && router.path === '/');
  // Without the vocoder digital voice cannot be played: the button stays and explains it.
  const noVoc = $derived(!on && listenNoVocoder());
  const pop = $derived(novocPopover(app.node?.vocoder));
  let warnOpen = $state(false);
  $effect(() => { if (!noVoc) warnOpen = false; });
  function click(e: MouseEvent) {
    if (noVoc) { warnOpen = !warnOpen; return; }
    if (on) stopListen(); else startListen(slot || startSlot(tiles.list, savedSlot()));
    releaseAfterPointer(e);
  }
</script>

<span class="relative flex {cls ? 'min-w-0 flex-auto' : 'shrink-0 items-center'}" data-testid="listen-wrap">
  <button type="button" class={cls ? `${cls} ${on ? 'bg-accent text-accent-fg' : call ? 'text-accent' : 'text-muted hover:text-fg'}` : map ? `flex h-11 items-center gap-2 rounded px-3.5 font-semibold hover:bg-fg/10 max-[600px]:px-[11px] ${on ? 'text-accent' : ''}` : `btn gap-1.5 max-lg:size-11 max-lg:px-0 lg:min-h-[1.6rem] lg:px-3 lg:py-0.5 ${on ? 'btn-primary' : call ? 'text-accent' : ''}`}
    aria-pressed={on} aria-label="Listen" title={hearText({ noVoc, hear: on })} data-testid="listen" data-status={on ? listen.status : noVoc ? 'novocoder' : 'off'} onclick={click}>
    <span class="relative" aria-hidden="true"><Headphones size={cls ? 20 : map ? 22 : 18} class={map || cls ? '' : 'lg:size-4'} />{#if noVoc}<TriangleAlert size={11} class="absolute -right-1.5 -top-1.5 text-warn" />{/if}</span>
    <span class={cls ? '' : map ? 'max-[600px]:hidden' : 'max-lg:hidden'} aria-hidden="true">Listen</span>
  </button>
  {#if warnOpen}
    <div class="absolute top-full z-20 mt-1 w-64 rounded-md border border-line bg-surface p-3 text-left text-sm text-fg shadow-lg {map ? 'left-0' : 'right-0'}" role="group" aria-label="Digital voice needs the vocoder" data-testid="listen-novoc">
      <p>{pop.text}</p>
      <div class="mt-2 flex flex-wrap items-center gap-2"><VocoderAction cls="btn btn-primary min-h-11" testid="listen-install" onleave={() => (warnOpen = false)} /></div>
    </div>
  {/if}
</span>
