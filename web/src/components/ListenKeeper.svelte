<script lang="ts">
  // Listen lives on every page, not on the Dashboard tiles: this component (mounted once while signed in) ends it when its tile is gone, disconnected or
  // changed (a mode or target change from here, another tab or a schedule), and when you sign out. A page reload starts with Listen off (the audio never starts by itself).
  import { onDestroy, untrack } from 'svelte';
  import { escStopsListen } from '../lib/ptt';
  import { app } from '../lib/store.svelte';
  import { trackBM } from '../lib/bmstate.svelte';
  import { auto, bindTile, flushAudio, listen, stopListen } from '../lib/listen.svelte';
  import { tiles } from '../lib/tiles.svelte';
  import { autoPick, bmWatched, heardKey, listenSlots } from '../lib/tiles';

  // The tiles read BrandMeister's statics, so they are kept loaded while the tiles need them (on every page, for the bar's buttons): read once and on returning to the tab.
  const bmWatch = $derived(bmWatched(app.node, app.modes));
  $effect(() => { if (bmWatch) return trackBM(); });
  const slots = $derived(listenSlots(tiles.list));
  $effect(() => { if (!auto.on && listen.slot >= 0 && !slots.includes(listen.slot)) stopListen(); }); // the tile is gone or has disconnected
  // Auto Listen: the bound tile stays through mode/target changes and calls elsewhere; when it is gone (or nothing is bound) bind the only listenable tile, else the first with a call, else wait.
  $effect(() => {
    if (!auto.on || listen.status === 'off') return;
    const pick = autoPick(auto.only ? tiles.list.filter((m) => m.slot === auto.only) : tiles.list, listen.slot);
    if (pick !== listen.slot) bindTile(pick);
  });
  const key = $derived(heardKey(tiles.list, listen.slot));
  let heard: { slot: number; key: string | null } | null = null;
  $effect(() => {
    const k = key, slot = listen.slot, follow = auto.on;
    untrack(() => {
      if (slot < 0 || follow) { heard = null; return; }
      if (!heard || heard.slot !== slot) heard = { slot, key: k };
      else if (heard.key !== k) { heard = null; stopListen(); }
    });
  });
  // Auto Listen keeps the audio path open across changes: drop the old audio still buffered when the heard tile's mode/target/name or the bound slot changes (not on the first look).
  let flushed: { slot: number; key: string | null } | null = null;
  $effect(() => {
    const k = key, slot = listen.slot, on = auto.on && listen.status !== 'off';
    untrack(() => {
      if (!on) { flushed = null; return; }
      if (flushed && (flushed.slot !== slot || flushed.key !== k)) flushAudio();
      flushed = { slot, key: k };
    });
  });
  onDestroy(stopListen); // signing out
  // Esc stops Listen on every page (and turns Auto Listen and Enable PTT off, like the heard tile's speaker), unless a dialog, a menu or an open list
  // wants the key (it is still marked open while this runs), a drag took it (preventDefault), or the focus is in a field.
  function onEsc(e: KeyboardEvent) {
    const open = !!document.querySelector('dialog[open], [aria-expanded="true"]');
    if (!escStopsListen(e, e.target as HTMLElement | null, listen.status !== 'off', open)) return;
    e.preventDefault();
    stopListen();
  }
</script>
<svelte:window onkeydown={onEsc} />
