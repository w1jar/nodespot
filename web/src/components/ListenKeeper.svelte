<script lang="ts">
  // Listen lives on every page, not on the Dashboard tiles: this component (mounted once while signed in) ends it when its tile is gone, disconnected or
  // changed (a mode or target change from here, another tab or a schedule), when you sign out, and offers "tap to resume" after a page reload (the audio never starts by itself).
  import { onDestroy, untrack } from 'svelte';
  import { app } from '../lib/store.svelte';
  import { bmShared, trackBM } from '../lib/bmstate.svelte';
  import { auto, bindTile, listen, offerResume, dropResume, stopListen } from '../lib/listen.svelte';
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
    const pick = autoPick(tiles.list, listen.slot);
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
  // After a reload: offer the saved tile once the tiles are known (the node, the modes and, for BrandMeister, its statics).
  const ready = $derived(!!app.node && app.modes.length > 0 && (!bmWatch || !!bmShared.st));
  let offered = false;
  $effect(() => {
    if (!ready) return;
    const s = slots;
    untrack(() => {
      if (!offered) { offered = true; offerResume(s); } else if (listen.resume >= 0 && !s.includes(listen.resume)) dropResume();
    });
  });
  onDestroy(stopListen); // signing out
</script>
