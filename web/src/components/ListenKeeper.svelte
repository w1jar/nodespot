<script lang="ts">
  // Listen lives on every page, not on the Dashboard's tiles: this component (mounted once while signed in) keeps it on its tile through mode and target
  // changes (from here, another tab or a schedule), and ends it when you sign out. A page reload starts with Listen off (the audio never starts by itself).
  import { onDestroy, untrack } from 'svelte';
  import { escStopsListen, keyIgnored, listenKeyTarget, SETTLE_MS, START_GUARD_MS } from '../lib/ptt';
  import { ptt, pttUp, settleTalk } from '../lib/ptt.svelte';
  import { app } from '../lib/store.svelte';
  import { audio } from '../lib/audioprefs.svelte';
  import { settings } from '../lib/settings.svelte';
  import { trackBM } from '../lib/bmstate.svelte';
  import { bindTile, flushAudio, listen, pickSlot, reopen, savedSlot, startListen, stopListen } from '../lib/listen.svelte';
  import { router } from '../lib/router.svelte';
  import { tiles } from '../lib/tiles.svelte';
  import { bmWatched, destStep, followSlot, heardKey, listenable, listenTiles, type Dest } from '../lib/tiles';
  import { toast, toasts } from '../lib/toast.svelte';
  import { listenNoVocoder } from '../lib/vocoder.svelte';

  // The tiles read BrandMeister's statics, so they are kept loaded while the tiles need them (on every page, for the Listen bar): read once and on returning to the tab.
  const bmWatch = $derived(bmWatched(app.node, app.modes));
  $effect(() => { if (bmWatch) return trackBM(); });
  $effect(() => {
    if (listen.status === 'off') return;
    const to = followSlot(tiles.list, listen.only, listen.slot);
    if (to.only !== listen.only) listen.only = to.only;
    if (to.slot !== listen.slot) bindTile(to.slot);
  });
  // The audio path stays open across changes: drop the old audio still buffered when the heard tile's mode, target or name or the timeslot changes (not on the first look).
  const key = $derived(heardKey(tiles.list, listen.slot));
  let flushed: { slot: number; key: string | null } | null = null;
  $effect(() => {
    const k = key, slot = listen.slot, on = listen.status !== 'off';
    untrack(() => {
      if (!on) { flushed = null; return; }
      if (flushed && (flushed.slot !== slot || flushed.key !== k)) flushAudio();
      flushed = { slot, key: k };
    });
  });
  // "HD in Listen" changed: the socket is opened again. It carries push-to-talk too, so not while the key is held: then once it is released.
  $effect(() => {
    if (listen.wide !== null && listen.wide !== audio.hd && ptt.slot < 0) untrack(reopen);
  });
  // Another destination: talking stops, and waits until you have seen the new one on the talk button.
  let dest: Dest | null = null;
  $effect(() => {
    const m = listen.status === 'off' ? undefined : tiles.list.find((x) => x.slot === listen.slot), on = listen.status !== 'off';
    untrack(() => {
      if (!on) { dest = null; return; }
      const first = !dest, s = destStep(dest, m);
      dest = s.last;
      if (s.moved) settleTalk(first ? START_GUARD_MS : SETTLE_MS);
      else if (s.lost) pttUp();
    });
  });
  onDestroy(stopListen); // signing out

  /** On the Dashboard 1 and 2 put Listen on the TS1 and TS2 tile, and stop it there (either key with a single tile). */
  function slotKey(e: KeyboardEvent) {
    const slot = listenKeyTarget(e, listenTiles(tiles.list).map((m) => m.slot)), m = tiles.list.find((x) => x.slot === slot);
    if (!m || !listenable(m)) return;
    e.preventDefault();
    if (listen.status === 'off') { if (!listenNoVocoder()) { if (slot) pickSlot(slot); startListen(slot || savedSlot()); } }
    else if (listen.slot === slot) stopListen();
    else pickSlot(slot);
  }
  // Esc stops Listen on every page, unless a dialog, a menu or an open list wants the key (it is still marked open while this runs), a drag took it
  // (preventDefault), or the focus is in a field.
  function onKey(e: KeyboardEvent) {
    const t = e.target as HTMLElement | null;
    if (e.key === 'Escape') {
      const open = !!document.querySelector('dialog[open], [aria-expanded="true"]');
      if (!escStopsListen(e, t, listen.status !== 'off', open)) return;
      e.preventDefault();
      stopListen();
      return;
    }
    if (router.path !== '/' || e.repeat || keyIgnored(t, !!document.querySelector('dialog[open]'), e)) return;
    if (e.key !== ' ' && e.code !== 'Space') { slotKey(e); return; }
    // Space without Listen keeps its use in the page (it scrolls, or presses the focused button), and says what is missing.
    const say = 'Turn on Listen to talk';
    if (listen.status === 'off' && settings.webPtt && tiles.list.some(listenable) && !t?.closest?.('button, a, summary') && !toasts.list.some((x) => x.text === say)) toast(say, 'info');
  }
</script>
<svelte:window onkeydown={onKey} />
