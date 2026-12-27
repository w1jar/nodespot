<script lang="ts">
  // Push-to-talk on the Now Calling map: a button after the timeslots, or on a phone a bar across the bottom (`bar`). It talks on the tile Listen plays (`tile`).
  // Unlike the Dashboard's button it must be armed first, with a tap that sends nothing: a map often stays open on a tablet, where any touch would transmit.
  // The rules are lib/ptt.ts (talkFace, availability); the key itself, and everything that lets go of it, is lib/ptt.svelte.ts.
  import { onDestroy } from 'svelte';
  import { releaseAfterPointer } from '../lib/focusmode';
  import { auto, listen, setArmPtt, setAuto } from '../lib/listen.svelte';
  import { ARM_GUARD_MS, countdown, keyIgnored, spaceAct, talkFace } from '../lib/ptt';
  import { holds, loadHttps, ptt, pttDown, pttToggle, pttUp, secureNow, stateFor } from '../lib/ptt.svelte';
  import { app } from '../lib/store.svelte';
  import { busyOf, type Model } from '../lib/tiles';
  import Mic from '@lucide/svelte/icons/mic';
  import MicOff from '@lucide/svelte/icons/mic-off';

  let { tile, bar = false }: { tile: Model | undefined; bar?: boolean } = $props();

  if (!secureNow()) void loadHttps();
  const secureUrl = $derived(ptt.https?.enabled && ptt.https.running && ptt.https.url ? ptt.https.url : '');
  const slot = $derived(tile?.slot ?? -1);
  const armed = $derived(auto.on && auto.ptt);
  const pa = $derived(stateFor(slot, tile ? busyOf(tile, app.node?.callsign) : null, app.pttOn));
  const held = $derived(ptt.slot >= 0);
  const f = $derived(talkFace(pa, { listenOn: listen.status !== 'off', tile: !!tile, armed }));
  // One press starts and the next stops, or with Hold to Talk on the button is held (holds).
  const coarse = matchMedia('(pointer: coarse)').matches;
  const hold = $derived(holds().button), verb = $derived(hold ? 'Hold' : coarse ? 'Tap' : 'Click');
  const left = $derived(ptt.left !== null ? countdown(ptt.left) : '');
  /** The button's text, and a shorter one for a phone on its side. */
  const text = $derived.by((): [string, string] => {
    switch (f.face) {
      case 'tx': return bar ? [`Transmitting · ${hold ? 'release' : verb.toLowerCase()} to stop${left && ` · ${left}`}`, ''] : [left ? `Talking · ${left}` : 'Talking', left || 'On air'];
      case 'ready': return [`${verb} to talk`, 'Talk'];
      case 'arm': return ['Arm PTT', 'Arm'];
      case 'busy': return ['Busy', 'Busy'];
      case 'refused': return ['Not sent', 'Not sent'];
      default: return [bar ? f.why ?? 'PTT' : 'PTT', 'PTT'];
    }
  });
  const label = $derived(f.face === 'tx' ? 'Stop transmitting' : f.face === 'ready' ? `Push to talk: ${verb.toLowerCase()} to talk${hold ? '' : `, ${verb.toLowerCase()} again to stop`}${coarse ? '' : `, or ${holds().space ? 'hold' : 'press'} Space`}` : f.face === 'arm' ? 'Arm PTT: the first press only arms push-to-talk, nothing is sent' : `Push to talk: ${f.why ?? ''}`);

  // The note says why it cannot talk: on a press, and by itself while a key that was refused is still held.
  let asked = $state(false);
  $effect(() => { void f.why; asked = false; });
  const note = $derived(f.why && (asked || (held && (f.face === 'refused' || f.face === 'busy'))) ? f.why : '');

  let armedAt = 0; // a double tap on "Arm PTT" must not start talking
  const start = () => { if (f.face === 'ready' && performance.now() - armedAt > ARM_GUARD_MS) pttDown(slot); };
  function toggle() { if (held) pttToggle(slot); else start(); }
  function down(e: PointerEvent & { currentTarget: HTMLElement }) {
    if (e.button !== 0 || (!held && f.face !== 'ready')) return;
    e.preventDefault();
    if (!hold) { toggle(); return; }
    pressed = true;
    e.currentTarget.setPointerCapture(e.pointerId);
    start();
  }
  let pressed = false; // the button is held down: letting go of it stops, also when the switch changes meanwhile
  const up = () => { if (pressed) { pressed = false; pttUp(); } };
  function click(e: MouseEvent) {
    if (f.face === 'arm' && !held) { setAuto(true); setArmPtt(true); armedAt = performance.now(); releaseAfterPointer(e); }
    else if (f.why) asked = !asked;
  }
  let spaceDown = false;
  function key(e: KeyboardEvent) {
    if (e.key !== ' ' && e.code !== 'Space') return;
    const isUp = e.type === 'keyup';
    if (isUp && spaceDown) { e.preventDefault(); spaceDown = false; pttUp(); return; } // always let go, whatever has the focus now
    if (!armed || !tile || keyIgnored(e.target as HTMLElement | null, !!document.querySelector('dialog[open]'), e)) return;
    e.preventDefault(); // no click on a focused button
    const spaceHold = holds().space, act = spaceAct({ up: isUp, repeat: e.repeat }, { hold: spaceHold, on: held, down: spaceDown });
    if (act === 'stop') pttUp();
    if (act === 'take') spaceDown = true;
    if (act !== 'start') return;
    start();
    spaceDown = spaceHold && ptt.slot >= 0;
  }
  function enter(e: KeyboardEvent) {
    if (e.key !== 'Enter' || (!held && f.face !== 'ready')) return;
    e.preventDefault();
    if (!e.repeat) toggle();
  }
  $effect(() => { if (!held) spaceDown = false; });
  // Let go when the page moves to another timeslot, Listen leaves the tile, PTT is disarmed or the setting goes off.
  $effect(() => { if (held && (!app.pttOn || !armed || !tile || ptt.slot !== slot || listen.slot !== slot)) pttUp(); });
  onDestroy(pttUp);
</script>

<svelte:window onkeydown={key} onkeyup={key} />

<div class="talk" class:bar data-over-map data-testid="map-ptt-wrap">
  <button type="button" class="{f.face}" class:pulse={f.face === 'tx'} aria-pressed={f.face === 'tx'} aria-disabled={!!f.why} aria-label={label} title={f.face === 'tx' ? undefined : label} data-testid="map-ptt" data-state={f.face}
    onpointerdown={down} onpointerup={up} onpointercancel={pttUp} onlostpointercapture={up} oncontextmenu={(e) => e.preventDefault()} onclick={click} onkeydown={enter}>
    {#if f.face === 'off' || f.face === 'refused'}<MicOff size={22} aria-hidden="true" />{:else}<Mic size={22} aria-hidden="true" />{/if}
    <span class="long" aria-hidden="true">{text[0]}</span>{#if !bar}<span class="short" aria-hidden="true">{text[1]}</span>{/if}
    {#if f.face === 'tx'}<span class="meter" aria-hidden="true"><i style="width: {Math.round(ptt.level * 100)}%"></i></span>{/if}
  </button>
  {#if note}
    <div class="note" role="status" data-testid="map-ptt-note">
      <p>{note}</p>
      {#if pa.why === 'https'}<p class="mt-1 text-xs text-muted">The microphone works only on the secure page.</p><a class="btn btn-primary mt-2 min-h-11" href={secureUrl || '#/settings/network/web'}>{secureUrl ? 'Open the secure page' : 'Set up the secure page'}</a>{/if}
    </div>
  {/if}
</div>

<style>
  .talk { position: relative; pointer-events: auto; }
  button { --edge: color-mix(in srgb, var(--fg) 34%, transparent); position: relative; height: 44px; padding: 0 13px; display: flex; align-items: center; justify-content: center; gap: 8px; border-radius: 10px; font-weight: 600; white-space: nowrap; font-variant-numeric: tabular-nums;
    border: 1px solid var(--edge); background: color-mix(in srgb, var(--fg) 13%, var(--surface)); box-shadow: 0 1px 4px rgb(0 0 0 / 0.35); touch-action: none; -webkit-touch-callout: none; }
  button:hover { background: color-mix(in srgb, var(--fg) 21%, var(--surface)); }
  button :global(svg) { flex: none; }
  .long { overflow: hidden; text-overflow: ellipsis; }
  .short { display: none; }
  .ready { --edge: var(--accent); color: var(--accent); }
  .off, .busy { color: var(--sub); --edge: color-mix(in srgb, var(--fg) 18%, transparent); }
  .off :global(svg), .busy :global(svg) { opacity: 0.7; }
  .refused { --edge: var(--warn); }
  .tx, .tx:hover { --edge: var(--ring); background: var(--live); color: #fff; }
  /* The voice level, as on the Listen button: clear of the edge, as wide as the icon and the text. */
  .meter { position: absolute; inset: auto 13px 5px; height: 3px; border-radius: 2px; overflow: hidden; background: rgb(255 255 255 / 0.3); }
  .meter i { display: block; height: 100%; border-radius: 2px; background: #fff; }
  .note { position: absolute; left: 0; top: calc(100% + 8px); z-index: 20; width: 17rem; padding: 12px; border-radius: 10px; border: 1px solid var(--line); background: var(--surface); font-size: 14px; box-shadow: 0 6px 22px rgb(0 0 0 / 0.35); }

  .bar { width: 100%; }
  .bar button { width: 100%; height: 56px; }
  .bar .meter { inset: auto 14px 7px; }
  .bar .note { top: auto; bottom: calc(100% + 8px); width: 100%; }
  @media (max-width: 400px) { .bar button { font-size: 15px; padding: 0 8px; gap: 6px; } }
  @media (max-width: 860px) { .talk:not(.bar) .long { display: none; } .short { display: inline; } }
</style>
