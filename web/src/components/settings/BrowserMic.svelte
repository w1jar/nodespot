<script lang="ts">
  // "Browser mic" under Sound: how this browser's microphone sounds when you talk from the Dashboard (push-to-talk from the browser).
  // The settings are this browser's own (localStorage): every device has its own microphone. The mic check opens the mic here and sends nothing.
  import { onDestroy, untrack } from 'svelte';
  import { router } from '../../lib/router.svelte';
  import { wantsMicFocus } from '../../lib/tuning';
  import { settings } from '../../lib/settings.svelte';
  import { gainsText, handVerdict } from '../../lib/audioprefs';
  import { audio, leveling, setManualGains } from '../../lib/audioprefs.svelte';
  import { applyCheck, check, gainNow, mic, setAutoGain, setMicGain, startMicCheck, stopMicCheck, talkKind } from '../../lib/ptt.svelte';
  import { CHECK_AGC_WINDOW_DB, CHECK_SECONDS, GAIN_MAX, GAIN_MIN, gainText, takeVerdict } from '../../lib/micCheck';
  import LevelControls from '../LevelControls.svelte';
  import LevelSlider from './LevelSlider.svelte';
  import SwitchRow from './SwitchRow.svelte';

  onDestroy(() => stopMicCheck(false));
  // Opened from a "Browser mic" link (#/settings/sound/mic?mic=1): the card scrolls into view and is highlighted for a few seconds.
  // The card above it can still change its height, so it is scrolled to again once it has settled.
  const focusMe = wantsMicFocus(untrack(() => router.query));
  let box = $state<HTMLElement | null>(null), emphasize = $state(false);
  $effect(() => {
    if (!focusMe || !box) return;
    const el = box;
    const go = () => el.scrollIntoView({ block: 'start', behavior: matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth' });
    go();
    emphasize = true;
    const again = setTimeout(go, 700), off = setTimeout(() => (emphasize = false), 4000);
    return () => { clearTimeout(again); clearTimeout(off); };
  });
  const res = $derived(check.result);
  // The level the node aims for in the mode you would talk on (loaded by the page, MicPtt), and what the take says about each way to set the level.
  const target = $derived(Math.round(leveling.targets[talkKind() || 'analog'])), leveled = $derived(leveling.agcOn);
  const verdict = $derived(audio.manual ? null : takeVerdict(res, target, leveled));
  const hand = $derived(audio.manual ? handVerdict(res, leveling.targets, audio.gains) : null);
  const canApply = $derived(!!verdict && verdict.kind !== 'good' && verdict.gainDb !== gainNow());
</script>

<section class="card space-y-4 p-4 scroll-mt-28 {emphasize ? 'ring-2 ring-accent ring-offset-2 ring-offset-bg' : ''}" aria-label="Browser mic" data-testid="au-box-mic" data-emphasis={emphasize ? 'on' : undefined} bind:this={box}>
  <div>
    <h2 class="text-base font-semibold">Browser mic</h2>
    <p class="text-xs text-muted">How you sound when you talk from this browser. These settings are for this device only; each device has its own microphone.</p>
  </div>
  {#if !settings.webPtt}
    <p class="text-xs text-warn" role="status" data-testid="mic-off">Push-to-talk from the browser is off. Turn it on above to use it.</p>
  {/if}

  <div class="set-rows border-t border-line pt-3">
    <LevelControls idp="card" />
    {#if !audio.manual}
    <SwitchRow label="Browser auto-gain" checked={mic.autoGain} testid="mic-auto" onchange={(on) => setAutoGain(on)}
      help="Lets the browser raise a quiet microphone and lower a loud one. Turn it off if your voice pumps up and down, or to set the level yourself with the slider. Takes effect the next time you press the mic button." />
    <LevelSlider id="mic-gain" label="Mic gain" testid="mic-gain" sliderTestid="mic-gain-slider" min={GAIN_MIN} max={GAIN_MAX} step={1} bind:value={mic.gainDb}
      valueText={gainText(mic.gainDb)} ends={['Quieter', 'Louder']} help="Applied to your voice before it is sent, on top of the browser's auto-gain. Peaks are limited so a boost does not clip."
      oninput={(v) => setMicGain(v)} />
    {/if}
  </div>

  <div class="space-y-3 border-t border-line pt-3" data-testid="mic-check">
    <h3 class="text-sm font-semibold">Mic check</h3>
    <p class="text-xs text-muted">Talk normally for {CHECK_SECONDS} seconds. The check listens to your microphone here and sends nothing.{" "}{#if audio.manual}It measures the microphone without a gain and works out both gains from that.{:else if leveled}The node levels each transmission to {target} dBFS, so anything from {target - CHECK_AGC_WINDOW_DB} dBFS up is fine, as long as it doesn't clip.{:else}Leveling is off on the node, so your level is sent as is. It aims for {target} dBFS.{/if}</p>
    <div class="flex flex-wrap items-center gap-3">
      {#if check.running}
        <button class="btn btn-accent-outline" type="button" onclick={() => stopMicCheck(false)} data-testid="mic-stop">Stop</button>
        <span class="text-sm tabular-nums" role="status" data-testid="mic-left">Talk now… {check.left} s</span>
      {:else}
        <button class="btn btn-primary" type="button" onclick={() => void startMicCheck()} data-testid="mic-start">{res ? 'Check again' : 'Start mic check'}</button>
      {/if}
    </div>
    <div class="h-3 overflow-hidden rounded bg-black/10 dark:bg-white/10" role="meter" aria-label="Microphone level" aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(check.level * 100)} data-testid="mic-meter">
      <div class="h-full bg-accent" style="width: {Math.round(check.level * 100)}%"></div>
    </div>
    {#if check.error}
      <p class="text-sm text-warn" role="alert" data-testid="mic-error">{check.error}</p>
    {:else if res}
      <div class="rounded border border-line p-3" data-testid="mic-result" data-kind={verdict?.kind ?? hand?.kind ?? 'none'}>
        {#if hand && res.speech}
          <p class="text-sm font-semibold {hand.kind === 'good' ? 'text-ok' : hand.kind === 'clip' ? 'text-warn' : ''}" role="status" data-testid="mic-verdict">{hand.kind === 'good' ? '✓ ' : hand.kind === 'clip' ? '⚠ ' : ''}{hand.text}</p>
          <p class="mt-1 text-sm tabular-nums" data-testid="mic-level">You: {Math.round(res.speech.dbov)} dBov without a gain · Target: digital {Math.round(leveling.targets.digital)}, analog {Math.round(leveling.targets.analog)} dBFS</p>
          {#if hand.change}<button class="btn btn-sm btn-accent-outline mt-2" type="button" onclick={() => setManualGains(hand.gains)} data-testid="mic-apply">Apply: {gainsText(hand.gains)}</button>{/if}
          {#if hand.limited && hand.kind !== 'clip'}<p class="mt-1 text-xs text-muted">That is as far as a slider goes. Raise or lower the microphone in your system's sound settings too.</p>{/if}
        {:else if verdict && res.speech}
          <p class="text-sm font-semibold {verdict.kind === 'good' ? 'text-ok' : 'text-warn'}" role="status" data-testid="mic-verdict">{verdict.kind === 'good' ? '✓ ' : '⚠ '}{verdict.text}</p>
          <p class="mt-1 text-sm tabular-nums" data-testid="mic-level">You: {Math.round(res.speech.dbov)} dBov · Target: {target} dBFS{leveled ? ` (fine from ${target - CHECK_AGC_WINDOW_DB} up)` : ''}</p>
          {#if !leveled}<p class="text-xs text-muted" data-testid="mic-agc-off">Leveling is off, so your level is sent as is.</p>{/if}
          {#if canApply}
            <button class="btn btn-sm btn-accent-outline mt-2" type="button" onclick={() => applyCheck(verdict)} data-testid="mic-apply">Apply: set the mic gain to {gainText(verdict.gainDb)}</button>
            {#if verdict.limited}<p class="mt-1 text-xs text-muted">That is as far as the slider goes. Raise or lower the microphone in your system's sound settings too.</p>{/if}
          {:else if verdict.kind !== 'good'}
            <p class="mt-1 text-xs text-muted">The mic gain is already at its limit. Raise or lower the microphone in your system's sound settings.</p>
          {/if}
          {#if res.auto}<p class="mt-2 text-xs text-muted" data-testid="mic-auto-note">Browser auto-gain is on: the browser adjusts the level itself while you talk, so this result is approximate. Turn it off for an exact reading.</p>{/if}
        {:else}
          <p class="text-sm font-semibold text-warn" role="status" data-testid="mic-verdict">⚠ No speech heard. Check that the right microphone is chosen, then try again and talk during the whole check.</p>
        {/if}
      </div>
    {/if}
  </div>
</section>
