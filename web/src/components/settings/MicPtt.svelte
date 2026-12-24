<script lang="ts">
  // Sound > Browser mic and PTT: push-to-talk from the browser, and how this browser's microphone sounds.
  import { onMount } from 'svelte';
  import { api } from '../../lib/api';
  import { AGC_DEFAULTS } from '../../lib/audio';
  import { refreshPtt, app } from '../../lib/store.svelte';
  import { toastError } from '../../lib/toast.svelte';
  import { askMic, mic, setTouchHold } from '../../lib/ptt.svelte';
  import BrowserMic from './BrowserMic.svelte';
  import SwitchRow from './SwitchRow.svelte';

  let pttBusy = $state(false);
  async function setPtt(on: boolean, box: HTMLInputElement) {
    if (on) void askMic(); // first, before any await: it must run inside the click (Safari)
    pttBusy = true;
    try { await api.setPttSetting(on); } catch (e) { toastError(e); box.checked = !on; } finally { pttBusy = false; await refreshPtt(); }
  }

  // The node's leveling target and whether it levels each transmission, for the verdict of the mic check. Without them the check uses its defaults.
  let targetDb = $state<number | undefined>(undefined), agcOn = $state<boolean>(AGC_DEFAULTS.radioAgc);
  onMount(() => {
    api.radioInput().then((i) => { targetDb = i.levels?.rxTargetDb; }, () => {});
    api.station().then((s) => { agcOn = s.advanced?.radioAgc ?? AGC_DEFAULTS.radioAgc; }, () => {});
  });
</script>

<section class="card space-y-3 p-4" aria-label="Push-to-talk from the browser" data-testid="ptt-card">
  <h2 class="text-base font-semibold">Push-to-talk from the browser</h2>
  <div class="set-rows">
  <SwitchRow label="Push-to-talk from the browser" checked={app.pttOn} disabled={pttBusy} testid="ptt-switch" onchange={setPtt}>
    <p class="text-xs text-muted">Talk to the network from the Dashboard: turn Listen on for a tile, then hold the mic button or Space. It never keys the local radio. It needs the secure page, since a browser allows the microphone only there: <a class="text-accent underline" href="#/settings/network/web">Secure page (HTTPS)</a>.</p>
  </SwitchRow>
  {#if app.pttOn}
    <SwitchRow label="Hold to talk on touch screens" checked={mic.touchHold} testid="ptt-touch-hold" onchange={(on) => setTouchHold(on)}>
      <p class="text-xs text-muted">Off: tap to start talking and tap again to stop. On: hold the button while you talk. Saved in this browser only.</p>
    </SwitchRow>
  {/if}
  </div>
</section>

<BrowserMic {targetDb} {agcOn} />
