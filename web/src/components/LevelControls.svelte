<script lang="ts">
  // "Auto level" for push-to-talk from the browser, and with it off the two mic gains set by hand: one for the digital modes, one for the analog
  // ones. Shared by the audio panel (Dashboard and map) and the Browser mic card. The gains save as the slider moves and can be changed while on
  // the air; the switch cannot.
  import { KINDS, MANUAL_MAX, MANUAL_MIN } from '../lib/audioprefs';
  import { audio, leveling, setManualGain } from '../lib/audioprefs.svelte';
  import { gainText } from '../lib/micCheck';
  import { check, ptt, setAutoLevel, stopMicCheck, talkKind } from '../lib/ptt.svelte';
  import LevelSlider from './settings/LevelSlider.svelte';
  import SwitchRow from './settings/SwitchRow.svelte';

  let { idp }: { idp: string } = $props();
  const using = $derived(talkKind());
  const untouched = $derived(!audio.gains.digital && !audio.gains.analog && !check.result && !check.running);

  function toggle(on: boolean, box: HTMLInputElement) {
    stopMicCheck(false); // the mic is open with the old auto-gain
    if (!setAutoLevel(on)) box.checked = !on;
  }
</script>

<div class="space-y-3">
  <SwitchRow label="Auto level" checked={!audio.manual} disabled={ptt.slot >= 0} testid="level-auto" onchange={toggle}
    help={audio.manual ? 'You set the gain of your voice, and the node leaves it as it is.' : leveling.agcOn ? 'The browser and the node keep your voice at the right level.' : "The node's leveling is off (Settings, Sound, Levels), so only the browser levels your voice."} />
  {#if audio.manual}
    <div class="space-y-3" role="group" aria-label="Mic gain" data-testid="level-gains">
      {#if untouched}<p class="text-xs text-muted" data-testid="level-hint">Run the mic test to set both gains.</p>{/if}
      {#each KINDS as k (k.kind)}
        <LevelSlider id="{idp}-gain-{k.kind}" label={k.label} testid="level-{k.kind}" sliderTestid="level-{k.kind}-slider" min={MANUAL_MIN} max={MANUAL_MAX} step={1}
          value={audio.gains[k.kind]} valueText="{using === k.kind ? 'In use · ' : ''}{gainText(audio.gains[k.kind])}" ends={['Quieter', 'Louder']} oninput={(v) => setManualGain(k.kind, v)} />
      {/each}
    </div>
  {/if}
</div>
