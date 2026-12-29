<script lang="ts">
  // "Auto level" for push-to-talk from the browser, and with it off the mic gain set by hand for the network in use. Shared by the audio panel
  // (Dashboard and map) and the Browser mic card. It saves as the slider moves and can be changed while on the air; the switch cannot.
  import { untrack } from 'svelte';
  import { netKey, netLabel, MANUAL_MAX, MANUAL_MIN } from '../lib/audioprefs';
  import { audio, manualGain, setManualGain } from '../lib/audioprefs.svelte';
  import { gainText } from '../lib/micCheck';
  import { check, ptt, setAutoLevel, stopMicCheck, talkMode } from '../lib/ptt.svelte';
  import { app } from '../lib/store.svelte';
  import LevelSlider from './settings/LevelSlider.svelte';
  import SwitchRow from './settings/SwitchRow.svelte';

  let { idp, agcOn = true }: { idp: string; /** The node levels each transmission (Settings, Sound, Levels). */ agcOn?: boolean } = $props();
  const net = $derived(netKey(talkMode()));
  const gain = $derived(manualGain(net));

  // A mic check's result belongs to the network it was taken for: on another one, Apply would set the wrong gain.
  let judged = untrack(() => net);
  $effect(() => { if (net !== judged) { judged = net; check.result = null; } });

  function toggle(on: boolean, box: HTMLInputElement) {
    stopMicCheck(false); // the mic is open with the old auto-gain
    if (!setAutoLevel(on)) box.checked = !on;
  }
</script>

<div class="space-y-3">
  <SwitchRow label="Auto level" checked={!audio.manual} disabled={ptt.slot >= 0} testid="level-auto" onchange={toggle}
    help={audio.manual ? 'You set the level. Each network keeps its own gain.' : agcOn ? 'The browser and the node keep your voice at the right level.' : "The node's leveling is off (Settings, Sound, Levels), so only the browser levels your voice."} />
  {#if audio.manual}
    {#if net}
      <LevelSlider id="{idp}-manual-gain" label="Mic gain on {netLabel(talkMode(), app.modes)}" testid="level-gain" sliderTestid="level-gain-slider" min={MANUAL_MIN} max={MANUAL_MAX} step={1}
        value={gain} valueText={gainText(gain)} ends={['Quieter', 'Louder']} oninput={(v) => setManualGain(net, v)} />
    {:else}
      <p class="text-xs text-muted" data-testid="level-nomode">Start a mode to set its gain.</p>
    {/if}
  {/if}
</div>
