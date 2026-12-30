<script lang="ts">
  // The Listen bar: across the bottom of every page, the map included, while Listen is on, so nothing above it moves. The timeslot (with two), the
  // meter, mute and volume, the one talk button, and the arrow that opens the audio panel upwards. The talk button says where it sends.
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
  import { busyOf, destText, listenable, listenTiles } from '../lib/tiles';
  import { tiles } from '../lib/tiles.svelte';
  import { MIC_HREF } from '../lib/tuning';
  import AudioMeter from './AudioMeter.svelte';
  import AudioPanel from './AudioPanel.svelte';
  import ChevronDown from '@lucide/svelte/icons/chevron-down';
  import ChevronUp from '@lucide/svelte/icons/chevron-up';
  import Mic from '@lucide/svelte/icons/mic';
  import MicOff from '@lucide/svelte/icons/mic-off';
  import Volume2 from '@lucide/svelte/icons/volume-2';
  import VolumeX from '@lucide/svelte/icons/volume-x';
  import X from '@lucide/svelte/icons/x';

  // The pages, the toasts and the map keep clear of the bar (--listen-bar, app.css).
  let height = $state(0);
  $effect(() => { document.documentElement.style.setProperty('--listen-bar', `${height}px`); });
  onDestroy(() => { document.documentElement.style.removeProperty('--listen-bar'); });

  const onMap = $derived(router.path === '/map');
  // On the pages the bar is a slim strip (a phone: one row); the map, which has the room, has large buttons.
  const slim = $derived(!onMap);
  const run = $derived(listenTiles(tiles.list));
  const two = $derived(run.length > 1 && !onMap); // the map's own switch picks the timeslot it shows and plays
  const tile = $derived(run.find((m) => m.slot === listen.slot && listenable(m)));
  const title = $derived(tile ? modeTitle(tile.mode, app.modes) : '');
  const where = $derived(tile ? [title, destText(tile, clock.now)].filter(Boolean).join(' ') : '');
  const muted = $derived(silent(audio));
  /** A phone's one row has the words (connecting, nothing connected, or with push-to-talk off what plays) in place of the talk button. */
  const says = $derived(!app.pttOn || !tile || listen.status === 'connecting');
  function mute(e: MouseEvent) { setMuted(!muted); applyVolume(); releaseAfterPointer(e); }
  function volume(v: number) { setVolume(v); applyVolume(); }

  // ---- Talking: one press starts and the next stops, or with Hold to Talk on the button is held (holds).
  if (!secureNow()) void loadHttps();
  const secureUrl = $derived(ptt.https?.enabled && ptt.https.running && ptt.https.url ? ptt.https.url : '');
  const slot = $derived(tile?.slot ?? -1);
  const pa = $derived(stateFor(slot, tile ? busyOf(tile, app.node?.callsign) : null, app.pttOn));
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
    if (!app.pttOn || keyIgnored(t, !!document.querySelector('dialog[open]'), e) || (!held && spacePresses(router.path, t))) return;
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
  $effect(() => { if (held && (!app.pttOn || !tile || ptt.slot !== slot)) pttUp(); });
  onDestroy(pttUp);

  // ---- The audio panel, above the bar. It closes with its buttons and Esc, not with a press elsewhere: the gain is set while talking. Not a <dialog>,
  // which would take Space from push-to-talk. Esc closes the panel and only that: preventDefault keeps Listen on (ListenKeeper).
  let open = $state(false), arrow = $state<HTMLButtonElement>();
  function close() {
    if (document.activeElement?.closest('#listen-panel')) arrow?.focus({ preventScroll: true }); // keyboard users come back to the button
    open = false;
  }
  function panelEsc(e: KeyboardEvent) {
    if (!open || e.type !== 'keydown' || e.defaultPrevented || document.querySelector('dialog[open]')) return;
    e.preventDefault(); e.stopPropagation(); close();
  }
</script>

<svelte:window onkeydowncapture={key} onkeyup={key} />

<section class="fixed inset-x-0 bottom-0 z-30 border-t border-accent bg-surface text-sm text-fg shadow-[0_-4px_16px_rgb(0_0_0/0.25)]" aria-label="Listen in this browser" bind:offsetHeight={height} data-over-map data-testid="listen-bar" {@attach releasePointerFocus}>
  <div class="relative mx-auto {onMap ? '' : 'max-w-[1100px]'}">
    {#if open}
      <section id="listen-panel" class="absolute bottom-full right-0 mb-2 max-h-[calc(100dvh-var(--listen-bar,0px)-4.5rem)] w-full max-w-[720px] overflow-y-auto overscroll-contain rounded-lg border border-line bg-surface p-3 shadow-lg max-sm:mx-2 max-sm:w-[calc(100%-1rem)] sm:mr-4" aria-label="Audio levels and devices" data-over-map data-testid="listen-panel">
        <div class="mb-1 flex items-center"><h2 class="mr-auto text-base font-semibold">Audio</h2>
          <button type="button" class="-my-2 -mr-2 grid size-11 shrink-0 place-items-center rounded text-muted hover:text-fg" aria-label="Close the audio panel" title="Close" data-testid="listen-panel-close" onclick={close}><X size={20} aria-hidden="true" /></button></div>
        <AudioPanel idp="bar" />
      </section>
    {/if}
    <div class="flex items-center gap-x-3 gap-y-2 px-3 pt-2 pb-[max(0.5rem,env(safe-area-inset-bottom))] {onMap ? 'max-sm:flex-wrap sm:px-[clamp(16px,2vw,32px)]' : 'max-sm:gap-x-2 max-sm:px-2 sm:px-4 sm:py-1 pointer-coarse:sm:py-1.5'}">
      {#if two}
        <div class="flex shrink-0 overflow-hidden rounded border border-line" role="group" aria-label="Timeslot you hear and talk on" data-testid="listen-slots">
          {#each run as m (m.slot)}<button type="button" class="min-h-11 px-3 font-semibold max-sm:px-2.5 sm:min-h-8 pointer-coarse:min-h-11 {listen.only === m.slot ? 'bg-accent/20 text-accent' : 'text-muted hover:text-fg'}" aria-pressed={listen.only === m.slot} title="{modeTitle(m.mode, app.modes)} {destText(m, clock.now)}" onclick={() => pickSlot(m.slot)}>TS{m.slot}</button>{/each}
        </div>
      {/if}
      <div class="flex min-w-0 items-center gap-2 {!slim ? 'flex-1' : `${says ? 'max-sm:flex-1' : 'max-sm:hidden'} sm:flex-1`}" data-testid="listen-now">
        {#if listen.status === 'connecting'}<span class="truncate text-muted" role="status">Connecting…</span>
        {:else if !tile}<span class="truncate text-muted" role="status">Nothing connected</span>
        {:else}
          {#if !app.pttOn}<span class="min-w-0 truncate font-semibold {slim ? 'sm:max-w-[60%]' : 'max-w-[60%]'}" title={where}>{where}</span>{/if}
          {#if muted && !held}<span class="min-w-0 truncate font-semibold text-warn {slim ? 'max-sm:hidden' : ''}" role="status" data-testid="muted-notice">Listen is muted</span>
          {:else}<div class="flex min-w-0 items-center flex-1 {slim ? 'max-sm:hidden' : ''}"><AudioMeter /></div>{/if}
        {/if}
      </div>
      <div class="flex shrink-0 items-center gap-1">
        <button type="button" class="grid h-11 place-items-center rounded font-semibold hover:bg-fg/10 {slim ? 'min-w-9 sm:h-8 pointer-coarse:sm:h-11' : 'min-w-11'} {muted ? `text-warn ${slim ? 'sm:px-2' : 'px-2'}` : ''}" aria-pressed={muted} aria-label={muted ? 'Unmute' : 'Mute'} title={muted ? 'Unmute' : 'Mute'} data-testid="listen-mute" onclick={mute}>
          {#if muted}<span class="flex items-center gap-1.5 {slim ? 'max-sm:flex-col max-sm:gap-0 max-sm:text-[11px] max-sm:leading-tight' : ''}" aria-hidden="true"><VolumeX size={20} />{#if slim}<span class="sm:hidden">Muted</span><span class="max-sm:hidden">Unmute</span>{:else}Unmute{/if}</span>{:else}<Volume2 size={20} aria-hidden="true" />{/if}
        </button>
        {#if slim && !(muted && !held)}<span class="flex sm:hidden"><AudioMeter tall /></span>{/if}
        <input type="range" class="w-28 accent-accent max-md:hidden {slim ? 'lg:w-52' : 'lg:w-36'}" min={0} max={VOLUME_MAX} step={5} value={audio.muted ? 0 : audio.volume} aria-label="Volume" aria-valuetext={muted ? 'Muted' : `${audio.volume}%`} title={muted ? 'Muted' : `Volume ${audio.volume}%`} data-testid="listen-volume" oninput={(e) => volume(e.currentTarget.valueAsNumber)} />
      </div>
      {#if app.pttOn}
        <div class={slim ? `${says && !held ? 'max-sm:hidden' : ''} min-w-0 max-sm:flex-1 sm:relative sm:w-72 lg:w-80` : 'relative max-sm:order-last max-sm:w-full sm:w-72 lg:w-[23rem]'}>
          <button type="button" class="relative flex w-full select-none items-center justify-center gap-2 rounded-md border font-semibold {slim ? 'min-h-12 px-3 max-sm:px-2 sm:min-h-8 pointer-coarse:sm:min-h-11' : 'min-h-14 px-3 sm:min-h-12'} {f.face === 'tx' ? 'pulse border-danger bg-[var(--row-tx)] text-white' : f.face === 'ready' ? 'border-line bg-surface-2 hover:bg-line/60' : f.face === 'wait' ? 'border-accent bg-surface-2 text-accent' : f.face === 'refused' ? 'border-warn bg-surface-2 text-muted' : 'border-line bg-surface-2 text-muted'}"
            style="touch-action: none; -webkit-touch-callout: none" aria-pressed={f.face === 'tx'} aria-disabled={!!f.why} aria-label={label} title={f.face === 'tx' ? undefined : label} data-testid="talk" data-state={f.face} data-why={pa.why}
            onpointerdown={down} onpointerup={up} onpointercancel={pttUp} onlostpointercapture={up} oncontextmenu={(e) => e.preventDefault()} onclick={() => { if (f.why) asked = !asked; }} onkeydown={enter}>
            {#if f.face === 'off' || f.face === 'refused'}<MicOff size={20} class="shrink-0" aria-hidden="true" />{:else}<Mic size={20} class="shrink-0" aria-hidden="true" />{/if}
            <span class="flex min-w-0 {slim ? 'max-sm:flex-col max-sm:text-left max-sm:text-[13px] max-sm:leading-tight' : ''} sm:gap-2 {slim ? '' : 'gap-2'}" aria-hidden="true">
              <span class="shrink-0 {f.face === 'off' ? `!shrink ${slim ? 'max-sm:line-clamp-2 sm:truncate' : 'truncate'}` : ''}">{text}{#if slim && f.face === 'tx' && ptt.left !== null}<span class="ml-2 font-mono tabular-nums sm:hidden">{countdown(ptt.left)}</span>{/if}</span>
              {#if where && f.face !== 'off'}<span class="min-w-0 truncate {f.face === 'wait' ? '' : 'font-normal opacity-80'}" data-testid="talk-where">{where}</span>{/if}
            </span>
            {#if f.face === 'tx' && ptt.left !== null}<span class="shrink-0 font-mono tabular-nums {slim ? 'max-sm:hidden' : ''}" aria-hidden="true" data-testid="talk-left">{countdown(ptt.left)}</span>
            {:else if f.face === 'ready' && !coarse}<kbd class="shrink-0 rounded border border-line px-1.5 text-xs font-normal text-muted max-lg:hidden" aria-hidden="true">Space</kbd>{/if}
          </button>
          {#if note}
            <div class="absolute inset-x-0 bottom-full mb-3 {slim ? 'max-sm:mx-2' : ''} rounded-md border border-line bg-surface p-3 shadow-lg" role="status" data-testid="talk-note">
              <p>{note}</p>
              {#if pa.why === 'https'}<p class="mt-1 text-xs text-muted">The microphone works only on the secure page.</p><a class="btn btn-primary mt-2 min-h-11" href={secureUrl || '#/settings/network/web'}>{secureUrl ? 'Open the secure page' : 'Set up the secure page'}</a>{/if}
              {#if pa.why === 'mic' || pa.why === 'timeout' || pa.why === 'other'}<a class="mt-2 inline-block text-xs text-accent underline" href={MIC_HREF}>Tune your mic</a>{/if}
            </div>
          {/if}
        </div>
      {/if}
      <button type="button" class="grid size-11 shrink-0 place-items-center rounded text-muted hover:bg-fg/10 hover:text-fg {slim ? 'max-sm:w-9 sm:size-8 pointer-coarse:sm:size-11' : 'max-sm:-ml-2'}" bind:this={arrow} aria-expanded={open} aria-controls={open ? 'listen-panel' : undefined} aria-label="Audio levels and devices" title="Audio levels and devices" data-testid="listen-more"
        onclick={(e) => { open = !open; releaseAfterPointer(e); }}>{#if open}<ChevronDown size={22} aria-hidden="true" />{:else}<ChevronUp size={22} aria-hidden="true" />{/if}</button>
    </div>
  </div>
</section>
