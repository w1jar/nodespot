<script lang="ts">
  // The Listen bar: across the bottom of every page, the map included, while Listen is on, so nothing above it moves. The one talk button is in
  // the middle and says where it sends; left of it mute and volume, right of it the timeslot (with two) and the button that opens the audio panel upwards.
  // The meter runs along the bar's top edge.
  // The rules are lib/ptt.ts (talkFace, availability); the key itself, and everything that lets go of it, is lib/ptt.svelte.ts.
  import { onDestroy } from 'svelte';
  import { silent, VOLUME_MAX } from '../lib/audioprefs';
  import { audio, setMuted, setVolume } from '../lib/audioprefs.svelte';
  import { modeTitle } from '../lib/modes';
  import { releaseAfterPointer, releasePointerFocus } from '../lib/focusmode';
  import { applyVolume, listen, pickSlot } from '../lib/listen.svelte';
  import { countdown, keyIgnored, spaceAct, spacePresses, talkFace } from '../lib/ptt';
  import { holds, loadHttps, ptt, pttDown, pttToggle, pttUp, secureNow, stateFor } from '../lib/ptt.svelte';
  import { router } from '../lib/router.svelte';
  import { app, clock } from '../lib/store.svelte';
  import { settings } from '../lib/settings.svelte';
  import { busyOf, destText, listenable, listenTiles } from '../lib/tiles';
  import { tiles } from '../lib/tiles.svelte';
  import { MIC_HREF } from '../lib/tuning';
  import AudioMeter from './AudioMeter.svelte';
  import AudioPanel from './AudioPanel.svelte';
  import Mic from '@lucide/svelte/icons/mic';
  import MicOff from '@lucide/svelte/icons/mic-off';
  import SlidersHorizontal from '@lucide/svelte/icons/sliders-horizontal';
  import Volume2 from '@lucide/svelte/icons/volume-2';
  import VolumeX from '@lucide/svelte/icons/volume-x';
  import X from '@lucide/svelte/icons/x';

  // The pages, the toasts and the map keep clear of the bar (--listen-bar, app.css).
  let height = $state(0);
  $effect(() => { document.documentElement.style.setProperty('--listen-bar', `${height}px`); });
  onDestroy(() => { document.documentElement.style.removeProperty('--listen-bar'); });

  const onMap = $derived(router.path === '/map');
  // One row everywhere. On the pages the bar is a slim strip; the map, which has the room, has larger buttons.
  const slim = $derived(!onMap);
  const run = $derived(listenTiles(tiles.list));
  const two = $derived(run.length > 1 && !onMap); // the map's own switch picks the timeslot it shows and plays
  const tile = $derived(run.find((m) => m.slot === listen.slot && listenable(m)));
  const title = $derived(tile ? modeTitle(tile.mode, app.modes) : '');
  const where = $derived(tile ? [title, destText(tile, clock.now)].filter(Boolean).join(' ') : '');
  const muted = $derived(silent(audio));
  /** The middle has words in place of the talk button: connecting, nothing connected, or with push-to-talk off what plays. */
  const says = $derived(!settings.webPtt || !tile || listen.status === 'connecting');
  function mute(e: MouseEvent) { setMuted(!muted); applyVolume(); releaseAfterPointer(e); }
  function volume(v: number) { setVolume(v); applyVolume(); }

  // ---- Talking: one press starts and the next stops, or with Hold to Talk on the button is held (holds).
  if (!secureNow()) void loadHttps();
  const secureUrl = $derived(ptt.https?.enabled && ptt.https.running && ptt.https.url ? ptt.https.url : '');
  const slot = $derived(tile?.slot ?? -1);
  const pa = $derived(stateFor(slot, tile ? busyOf(tile, app.node?.callsign) : null, settings.webPtt === true));
  const held = $derived(ptt.slot >= 0);
  // Nowhere to send to: nothing is connected on the tile and no call hang runs (Parrot needs neither). The node would refuse it.
  const goes = $derived(!!tile && (tile.mode === 'echotest' || !!tile.cur || !!tile.hang));
  const f = $derived(talkFace(pa, goes, tile?.fit ? 'Pick a talkgroup to talk' : undefined));
  const coarse = matchMedia('(pointer: coarse)').matches;
  const hold = $derived(holds().button), verb = $derived(hold ? 'Hold' : coarse ? 'Tap' : 'Click');
  const text = $derived.by((): string => {
    switch (f.face) {
      case 'tx': return `${hold ? 'Release' : verb} to stop`;
      case 'ready': return `${verb} to talk`;
      case 'wait': return 'Now on';
      case 'busy': return 'Busy';
      case 'refused': return 'Not sent';
      default: return f.why ?? '';
    }
  });
  const label = $derived(f.face === 'tx' ? `Stop transmitting on ${where}` : f.face === 'ready' ? `Push to talk on ${where}: ${verb.toLowerCase()} to talk${hold ? '' : `, ${verb.toLowerCase()} again to stop`}${coarse ? '' : `, or ${holds().space ? 'hold' : 'press'} Space`}` : `Push to talk: ${f.why ?? ''}`);
  // The note says why it cannot talk: on a press, and by itself while a key that was refused is still held.
  let asked = $state(false);
  const why = $derived(f.why); // on its own: `f` is a new object with every status from the node, which must not close the note
  $effect(() => { void why; asked = false; });
  const note = $derived(f.why && f.face !== 'wait' && (asked || (held && (f.face === 'refused' || f.face === 'busy'))) ? f.why : '');

  function toggle() { if (held) pttToggle(slot); else if (f.face === 'ready') pttDown(slot); }
  let pressed = false; // the button is held down: letting go of it stops, also when the switch changes meanwhile
  function down(e: PointerEvent & { currentTarget: HTMLElement }) {
    if (e.button !== 0 || (!held && f.face !== 'ready')) return;
    e.preventDefault();
    if (!hold) { toggle(); return; }
    pressed = true;
    e.currentTarget.setPointerCapture(e.pointerId);
    if (!held) pttDown(slot);
  }
  const up = () => { if (pressed) { pressed = false; pttUp(); } };
  function enter(e: KeyboardEvent) {
    if (e.key !== 'Enter' || (!held && f.face !== 'ready')) return;
    e.preventDefault();
    if (!e.repeat) toggle();
  }
  let spaceDown = false;
  function key(e: KeyboardEvent) {
    if (e.key === 'Escape') { panelEsc(e); return; }
    if (e.key !== ' ' && e.code !== 'Space') return;
    const isUp = e.type === 'keyup';
    if (isUp && spaceDown) { e.preventDefault(); spaceDown = false; pttUp(); return; } // always let go, whatever has the focus now
    const t = e.target as HTMLElement | null;
    if (!settings.webPtt || keyIgnored(t, !!document.querySelector('dialog[open]'), e) || (!held && spacePresses(router.path, t))) return;
    e.preventDefault(); // no page scroll, no click on a focused button
    const spaceHold = holds().space, act = spaceAct({ up: isUp, repeat: e.repeat }, { hold: spaceHold, on: held, down: spaceDown });
    if (act === 'stop') pttUp();
    if (act === 'take') spaceDown = true;
    if (act !== 'start') return;
    if (f.face === 'ready') pttDown(slot); else if (f.why) asked = true;
    spaceDown = spaceHold && ptt.slot >= 0;
  }
  $effect(() => { if (!held) spaceDown = false; });
  // Let go when Listen leaves the tile, the tile is gone, or push-to-talk is turned off in the settings.
  $effect(() => { if (held && (!settings.webPtt || !tile || ptt.slot !== slot)) pttUp(); });
  onDestroy(pttUp);

  // ---- The audio panel, above the bar. It closes with its buttons and Esc, not with a press elsewhere: the gain is set while talking. Not a <dialog>,
  // which would take Space from push-to-talk. Esc closes the panel and only that: preventDefault keeps Listen on (ListenKeeper).
  let open = $state(false), tuneBtn = $state<HTMLButtonElement>();
  function close() {
    if (document.activeElement?.closest('#listen-panel')) tuneBtn?.focus({ preventScroll: true }); // keyboard users come back to the button
    open = false;
  }
  function panelEsc(e: KeyboardEvent) {
    if (!open || e.type !== 'keydown' || e.defaultPrevented || document.querySelector('dialog[open]')) return;
    e.preventDefault(); e.stopPropagation(); close();
  }
</script>

<svelte:window onkeydowncapture={key} onkeyup={key} />

<section class="fixed inset-x-0 bottom-0 z-30 border-t border-line bg-surface text-sm text-fg shadow-[0_-4px_16px_rgb(0_0_0/0.25)]" aria-label="Listen in this browser" bind:offsetHeight={height} data-over-map data-testid="listen-bar" {@attach releasePointerFocus}>
  <div class="relative mx-auto {onMap ? '' : 'max-w-[1100px]'}">
    {#if open}
      <section id="listen-panel" class="absolute bottom-full right-0 mb-2 max-h-[calc(100dvh-var(--listen-bar,0px)-4.5rem)] w-full max-w-[720px] overflow-y-auto overscroll-contain rounded-lg border border-line bg-surface p-3 shadow-lg max-sm:mx-2 max-sm:w-[calc(100%-1rem)] sm:mr-4" aria-label="Audio levels and devices" data-over-map data-testid="listen-panel">
        <div class="mb-1 flex items-center"><h2 class="mr-auto text-base font-semibold">Audio</h2>
          <button type="button" class="-my-2 -mr-2 grid size-11 shrink-0 place-items-center rounded text-muted hover:text-fg" aria-label="Close the audio panel" title="Close" data-testid="listen-panel-close" onclick={close}><X size={20} aria-hidden="true" /></button></div>
        <AudioPanel idp="bar" />
      </section>
    {/if}
    {#if tile && listen.status !== 'connecting' && !(muted && !held)}<AudioMeter />{/if}
    <div class="grid grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-2 px-2 pt-[9px] pb-[max(0.5rem,env(safe-area-inset-bottom))] sm:grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] sm:gap-5 {onMap ? 'sm:px-[clamp(16px,2vw,32px)]' : 'sm:px-4'}">
      <div class="flex min-w-0 items-center gap-2">
        <button type="button" class="grid shrink-0 place-items-center rounded font-semibold hover:bg-fg/10 max-sm:h-12 max-sm:w-11 max-sm:border max-sm:border-line max-sm:bg-surface-2 {slim ? 'sm:h-8 sm:min-w-9 pointer-coarse:sm:h-11' : 'sm:h-11 sm:min-w-11'} {muted ? 'text-warn sm:px-2' : ''}" aria-pressed={muted} aria-label={muted ? 'Unmute' : 'Mute'} title={muted ? 'Unmute' : 'Mute'} data-testid="listen-mute" onclick={mute}>
          {#if muted}<span class="flex items-center gap-1.5 max-sm:flex-col max-sm:gap-0 max-sm:text-[11px] max-sm:leading-tight" aria-hidden="true"><VolumeX size={20} /><span class="sm:hidden">Muted</span><span class="max-sm:hidden">Unmute</span></span>{:else}<Volume2 size={20} aria-hidden="true" />{/if}
        </button>
        <input type="range" class="w-0 min-w-0 max-w-52 flex-1 accent-accent max-md:hidden" min={0} max={VOLUME_MAX} step={5} value={audio.muted ? 0 : audio.volume} aria-label="Volume" aria-valuetext={muted ? 'Muted' : `${audio.volume}%`} title={muted ? 'Muted' : `Volume ${audio.volume}%`} data-testid="listen-volume" oninput={(e) => volume(e.currentTarget.valueAsNumber)} />
      </div>
      <div class="min-w-0 sm:relative {slim ? 'sm:w-72 lg:w-[23rem]' : 'sm:w-72 lg:w-[26rem]'}">
        {#if says && !held}
          <p class="flex min-h-12 items-center justify-center {slim ? 'sm:min-h-8 pointer-coarse:sm:min-h-11' : ''}" role="status" data-testid="listen-now">
            {#if listen.status === 'connecting'}<span class="truncate text-muted">Connecting…</span>
            {:else if !tile}<span class="truncate text-muted">Nothing connected</span>
            {:else}<span class="min-w-0 truncate font-semibold" title={where}>{where}</span>{/if}
          </p>
        {/if}
        {#if settings.webPtt}
          <div class={says && !held ? 'hidden' : ''}>
            <button type="button" class="relative flex w-full select-none items-center justify-center gap-2 rounded border font-semibold min-h-12 px-3 max-sm:px-2 {slim ? 'sm:min-h-8 pointer-coarse:sm:min-h-11' : ''} {f.face === 'tx' ? 'pulse border-danger bg-[var(--row-tx)] text-white' : f.face === 'ready' ? 'border-line bg-surface-2 hover:bg-line/60' : f.face === 'wait' ? 'border-accent bg-surface-2 text-accent' : f.face === 'refused' ? 'border-warn bg-surface-2 text-muted' : 'border-line bg-surface-2 text-muted'}"
              style="touch-action: none; -webkit-touch-callout: none" aria-pressed={f.face === 'tx'} aria-disabled={!!f.why} aria-label={label} title={f.face === 'tx' ? undefined : label} data-testid="talk" data-state={f.face} data-why={pa.why}
              onpointerdown={down} onpointerup={up} onpointercancel={pttUp} onlostpointercapture={up} oncontextmenu={(e) => e.preventDefault()} onclick={() => { if (f.why) asked = !asked; }} onkeydown={enter}>
              {#if f.face === 'off' || f.face === 'refused'}<MicOff size={20} class="shrink-0" aria-hidden="true" />{:else}<Mic size={20} class="shrink-0" aria-hidden="true" />{/if}
              <span class="flex min-w-0 max-sm:flex-col max-sm:text-left max-sm:text-[13px] max-sm:leading-tight sm:gap-2" aria-hidden="true">
                <span class="shrink-0 {f.face === 'off' ? '!shrink max-sm:line-clamp-2 sm:truncate' : ''}">{text}{#if f.face === 'tx' && ptt.left !== null}<span class="ml-2 font-mono tabular-nums sm:hidden">{countdown(ptt.left)}</span>{/if}</span>
                {#if where && f.face !== 'off'}<span class="min-w-0 truncate {f.face === 'wait' ? '' : 'font-normal opacity-80'}" data-testid="talk-where">{where}</span>{/if}
              </span>
              {#if f.face === 'tx' && ptt.left !== null}<span class="shrink-0 font-mono tabular-nums max-sm:hidden" aria-hidden="true" data-testid="talk-left">{countdown(ptt.left)}</span>
              {:else if f.face === 'ready' && !coarse}<kbd class="shrink-0 rounded border border-line px-1.5 text-xs font-normal text-muted max-lg:hidden" aria-hidden="true">Space</kbd>{/if}
            </button>
            {#if note}
              <div class="absolute inset-x-0 bottom-full mb-3 rounded-md max-sm:mx-2 sm:mb-5 border border-line bg-surface p-3 shadow-lg" role="status" data-testid="talk-note">
                <p>{note}</p>
                {#if pa.why === 'https'}<p class="mt-1 text-xs text-muted">The microphone works only on the secure page.</p><a class="btn btn-primary mt-2 min-h-11" href={secureUrl || '#/settings/network/web'}>{secureUrl ? 'Open the secure page' : 'Set up the secure page'}</a>{/if}
                {#if pa.why === 'mic' || pa.why === 'timeout' || pa.why === 'other'}<a class="mt-2 inline-block text-xs text-accent underline" href={MIC_HREF}>Tune your mic</a>{/if}
              </div>
            {/if}
          </div>
        {/if}
      </div>
      <div class="flex min-w-0 items-center justify-end gap-2 sm:gap-3">
        {#if muted && !held && tile}<span class="min-w-0 truncate font-semibold text-warn {two ? 'max-lg:hidden' : 'max-sm:hidden'}" role="status" data-testid="muted-notice">Listen is muted</span>{/if}
        {#if two}
          <div class="flex h-12 shrink-0 overflow-hidden rounded border border-line sm:h-8 pointer-coarse:sm:h-11" role="group" aria-label="Timeslot you hear and talk on" data-testid="listen-slots">
            {#each run as m (m.slot)}<button type="button" class="px-3 font-semibold max-sm:px-2 {listen.only === m.slot ? 'bg-accent/20 text-accent' : 'text-muted hover:text-fg'}" aria-pressed={listen.only === m.slot} title="{modeTitle(m.mode, app.modes)} {destText(m, clock.now)}" onclick={() => pickSlot(m.slot)}>TS{m.slot}</button>{/each}
          </div>
        {/if}
        <button type="button" class="grid h-12 w-11 shrink-0 place-items-center rounded border bg-surface-2 hover:bg-line/60 {slim ? 'sm:h-8 sm:w-10 pointer-coarse:sm:size-11' : 'sm:w-12'} {open ? 'border-accent text-accent' : 'border-line'}" bind:this={tuneBtn} aria-expanded={open} aria-controls={open ? 'listen-panel' : undefined} aria-label="Audio levels and devices" title="Audio levels and devices" data-testid="listen-more"
          onclick={(e) => { open = !open; releaseAfterPointer(e); }}><SlidersHorizontal size={20} aria-hidden="true" /></button>
      </div>
    </div>
  </div>
</section>
