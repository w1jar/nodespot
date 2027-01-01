<script lang="ts">
  // The most used audio controls: the microphone (which one, the level, a test) and Listen (the speaker, the volume, mute). The contents of the
  // Listen bar's panel. Side by side where there is room, else stacked.
  import { onDestroy, onMount } from 'svelte';
  import { deviceChoices, devicesHidden, gainsText, handVerdict, silent, VOLUME_MAX } from '../lib/audioprefs';
  import { audio, canPickSpeaker, devices, leveling, loadDevices, loadLeveling, setListenHD, setManualGains, setMicDevice, setMuted, setOutDevice, setVolume, watchDevices } from '../lib/audioprefs.svelte';
  import { releasePointerFocus } from '../lib/focusmode';
  import { applyOutput, applyVolume } from '../lib/listen.svelte';
  import { gainText, takeVerdict } from '../lib/micCheck';
  import { applyCheck, askMic, check, gainNow, loadHttps, ptt, secureNow, startMicCheck, stopMicCheck, talkKind } from '../lib/ptt.svelte';
  import { settings } from '../lib/settings.svelte';
  import HDListenSwitch from './HDListenSwitch.svelte';
  import LevelControls from './LevelControls.svelte';
  import LevelSlider from './settings/LevelSlider.svelte';
  import Volume2 from '@lucide/svelte/icons/volume-2';
  import VolumeX from '@lucide/svelte/icons/volume-x';

  let { idp }: { idp: string } = $props();

  const secure = secureNow();
  if (!secure) void loadHttps();
  const secureUrl = $derived(ptt.https?.enabled && ptt.https.running && ptt.https.url ? ptt.https.url : '');

  onMount(watchDevices);
  onMount(() => { void loadLeveling(); });
  onDestroy(() => stopMicCheck(false));
  // The browser names the devices once the microphone was used.
  $effect(() => { if (ptt.keyed || check.result) void loadDevices(); });

  // The level the node aims for in the mode you would talk on.
  const target = $derived(Math.round(leveling.targets[talkKind() || 'digital']));
  /** Where the target is on the meter: the scale of micLevel() in lib/ptt.ts. */
  const tick = $derived(Math.min(1, Math.max(0, (target + 50) / 40)));

  const level = $derived(Math.round((ptt.slot >= 0 ? ptt.level : check.level) * 100));
  const verdict = $derived(audio.manual ? null : takeVerdict(check.result, target, leveling.agcOn));
  const hand = $derived(audio.manual ? handVerdict(check.result, leveling.targets, audio.gains) : null);
  const said = $derived(verdict ?? hand);
  const canApply = $derived(!!verdict && verdict.kind !== 'good' && verdict.gainDb !== gainNow());

  const mics = $derived(deviceChoices(devices.all, 'audioinput', { id: audio.micId, name: audio.micName }));
  const speakers = $derived(deviceChoices(devices.all, 'audiooutput', { id: audio.outId, name: audio.outName }));
  const nameOf = (list: { id: string; name: string }[], id: string) => list.find((d) => d.id === id)?.name ?? '';
  function pickMic(id: string) { stopMicCheck(false); setMicDevice(id, nameOf(mics, id)); }
  function pickSpeaker(id: string) { setOutDevice(id, nameOf(speakers, id)); void applyOutput(); }
  function volume(v: number) { setVolume(v); applyVolume(); }
  function mute() { setMuted(!audio.muted); applyVolume(); }
  const LINK = 'text-accent underline underline-offset-2';
</script>

<div class="@container text-sm" data-testid="audio-panel" {@attach releasePointerFocus}>
  <div class="grid gap-x-8 gap-y-4 @xl:grid-cols-2">
    <section class="min-w-0 space-y-3" aria-labelledby="{idp}-mic-title">
      <h3 id="{idp}-mic-title" class="text-sm font-semibold">This browser's microphone</h3>
      {#if !settings.webPtt}
        <p class="text-muted" data-testid="audio-ptt-off">Push-to-talk from the browser is off. <a class={LINK} href="#/settings/sound/mic" data-testid="audio-ptt-on">Turn it on</a></p>
      {:else if !secure}
        <p class="text-muted" data-testid="audio-insecure">The microphone works only on the secure page. <a class={LINK} href={secureUrl || '#/settings/network/web'} data-testid="audio-secure">{secureUrl ? 'Open the secure page' : 'Set up the secure page'}</a></p>
      {:else}
        <div>
          <label class="sr-only" for="{idp}-mic">Microphone device</label>
          <select id="{idp}-mic" class="input" value={audio.micId} disabled={ptt.slot >= 0} onchange={(e) => pickMic(e.currentTarget.value)} data-testid="audio-mic">
            {#each mics as d (d.id)}<option value={d.id}>{d.name}</option>{/each}
          </select>
          {#if devicesHidden(devices.all)}
            <button type="button" class="btn btn-sm mt-1.5" onclick={() => void askMic()} data-testid="audio-allow">Allow the microphone to choose devices</button>
          {/if}
          <p class="mt-1.5 text-xs text-muted">Only for talking from this browser. Your radio is not affected.</p>
        </div>
        <LevelControls {idp} />
        <div class="space-y-1">
          <div class="relative h-3 overflow-hidden rounded bg-black/10 dark:bg-white/10" role="meter" aria-label="Microphone level" aria-valuemin={0} aria-valuemax={100} aria-valuenow={level} data-testid="audio-meter">
            <div class="h-full bg-accent" style="width: {level}%"></div>
            {#if leveling.known}<div class="absolute inset-y-0 w-0.5 -translate-x-1/2 bg-fg/70" style="left: {tick * 100}%" title="The node's level target: {target} dBFS" data-testid="audio-target"></div>{/if}
          </div>
          <p class="min-h-4 text-xs leading-4 text-warn" role="status" data-testid="audio-hot">{ptt.hot ? 'Too loud: peaks are being limited' : ''}</p>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          {#if check.running}
            <button type="button" class="btn btn-accent-outline" onclick={() => stopMicCheck(false)} data-testid="audio-test">Stop</button>
            <span class="tabular-nums" role="status" data-testid="audio-test-left">Talk now… {check.left} s</span>
          {:else}
            <button type="button" class="btn" disabled={ptt.slot >= 0} onclick={() => void startMicCheck()} data-testid="audio-test">Test mic</button>
            {#if check.result && !check.error}
              <span class="min-w-0 {said?.kind === 'good' ? 'text-ok' : said?.kind === 'set' ? '' : 'text-warn'}" role="status" data-testid="audio-verdict">{said ? said.text : 'No speech heard. Check the microphone and try again.'}</span>
              {#if canApply && verdict}<button type="button" class="btn btn-sm btn-accent-outline" onclick={() => applyCheck(verdict)} data-testid="audio-apply">Apply: {gainText(verdict.gainDb)}</button>{/if}
              {#if hand?.change}<button type="button" class="btn btn-sm btn-accent-outline" aria-label="Apply both gains: {gainsText(hand.gains)}" onclick={() => setManualGains(hand.gains)} data-testid="audio-apply">Apply both</button>{/if}
            {/if}
          {/if}
        </div>
        {#if check.error}<p class="text-warn" role="alert" data-testid="audio-test-error">{check.error}</p>{/if}
      {/if}
    </section>

    <section class="min-w-0 space-y-3 border-t border-line pt-3 @xl:border-t-0 @xl:pt-0" aria-labelledby="{idp}-listen-title">
      <h3 id="{idp}-listen-title" class="text-sm font-semibold">Listen in this browser</h3>
      {#if canPickSpeaker()}
        <div>
          <label class="sr-only" for="{idp}-speaker">Speaker device</label>
          <select id="{idp}-speaker" class="input" value={audio.outId} onchange={(e) => pickSpeaker(e.currentTarget.value)} data-testid="audio-speaker">
            {#each speakers as d (d.id)}<option value={d.id}>{d.name}</option>{/each}
          </select>
        </div>
      {/if}
      <LevelSlider id="{idp}-volume" label="Volume" testid="audio-volume" sliderTestid="audio-volume-slider" min={0} max={VOLUME_MAX} step={5}
        value={audio.volume} valueText={silent(audio) ? 'Muted' : `${audio.volume}%`} ends={['Quieter', 'Louder']} oninput={volume} />
      <button type="button" class="btn {audio.muted ? '!border-warn !text-warn' : ''}" aria-pressed={audio.muted} onclick={mute} data-testid="audio-mute">
        {#if audio.muted}<VolumeX size={16} aria-hidden="true" />{:else}<Volume2 size={16} aria-hidden="true" />{/if}Mute
      </button>
      <HDListenSwitch />
    </section>
  </div>
  <p class="mt-3 border-t border-line pt-2"><a class="inline-block py-1 {LINK}" href="#/settings/sound/levels" data-testid="audio-all">All sound settings</a></p>
</div>
