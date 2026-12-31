<script lang="ts">
  // Sound > Browser mic and PTT: push-to-talk from the browser, and how this browser's microphone sounds.
  import { onMount } from 'svelte';
  import { api } from '../../lib/api';
  import { loadLeveling } from '../../lib/audioprefs.svelte';
  import { applySettings, settings } from '../../lib/settings.svelte';
  import { toastError } from '../../lib/toast.svelte';
  import { askMic, holds } from '../../lib/ptt.svelte';
  import BrowserMic from './BrowserMic.svelte';
  import SwitchRow from './SwitchRow.svelte';

  let pttBusy = $state(false);
  /** Saved on the node; every open page gets it as a settings event. */
  async function setPtt(on: boolean, box: HTMLInputElement) {
    if (on) void askMic(); // first, before any await: it must run inside the click (Safari)
    pttBusy = true;
    try { settings.webPtt = (await api.setPttSetting(on)).enabled; } catch (e) { toastError(e); box.checked = !on; } finally { pttBusy = false; }
  }

  let keysBusy = $state(false);
  /** Hold to Talk and Space: saved on the node; every open page gets it as a settings event. */
  async function setKeys(k: { holdToTalk?: boolean; spaceHolds?: boolean }, box: HTMLInputElement) {
    keysBusy = true;
    try { applySettings(await api.setTalkKeys(k)); } catch (e) { toastError(e); box.checked = !box.checked; } finally { keysBusy = false; }
  }

  // The node's leveling targets and whether it levels each transmission, for the verdict of the mic check. Without them the check uses its defaults.
  onMount(() => { void loadLeveling(); });
</script>

<section class="card space-y-3 p-4" aria-label="Push-to-talk from the browser" data-testid="ptt-card">
  <h2 class="text-base font-semibold">Push-to-talk from the browser</h2>
  <div class="set-rows">
  <SwitchRow label="Push-to-talk from the browser" checked={settings.webPtt === true} disabled={pttBusy} testid="ptt-switch" onchange={setPtt}>
    <p class="text-xs text-muted">Talk to the network from any page: turn Listen on, then use the talk button in the bar at the bottom, or Space. It never keys the local radio. It needs the secure page, since a browser allows the microphone only there: <a class="text-accent underline" href="#/settings/network/web">Secure page (HTTPS)</a>.</p>
  </SwitchRow>
  {#if settings.webPtt}
    <SwitchRow label="Hold to Talk" checked={holds().button} disabled={keysBusy} testid="ptt-hold" onchange={(on, box) => setKeys({ holdToTalk: on }, box)}
      help="Off: click or tap the talk button to start and again to stop. On: hold it while you talk. For every browser and phone that uses this node." />
    <SwitchRow label="SPACE always holds" checked={holds().space} disabled={keysBusy || holds().button} testid="ptt-space" onchange={(on, box) => setKeys({ spaceHolds: on }, box)}
      help={holds().button ? 'Hold to Talk is on, so Space is held too.' : 'On: hold Space to talk and let go to stop. Off: press Space to start and again to stop.'} />
  {/if}
  </div>
</section>

<BrowserMic />
