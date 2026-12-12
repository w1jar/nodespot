<script lang="ts">
  import { api } from '../../lib/api';
  import { refreshNode, refreshPtt, app } from '../../lib/store.svelte';
  import { toast, toastError } from '../../lib/toast.svelte';
  import { askMic, mic, setTouchHold } from '../../lib/ptt.svelte';
  import { MIC_HREF } from '../../lib/tuning';
  import { stationBody, validateStation } from '../../lib/station';
  import type { Station } from '../../lib/types';
  import StationFields from '../StationFields.svelte';
  import DigitalIdFields from '../DigitalIdFields.svelte';
  import SwitchRow from './SwitchRow.svelte';

  let pttBusy = $state(false);
  async function setPtt(on: boolean, box: HTMLInputElement) {
    if (on) void askMic(); // first, before any await: it must run inside the click (Safari)
    pttBusy = true;
    try { await api.setPttSetting(on); } catch (e) { toastError(e); box.checked = !on; } finally { pttBusy = false; await refreshPtt(); }
  }

  let st = $state<Station | null>(null), err = $state(''), busy = $state(false);
  async function load() { try { const s = await api.station(); st = { ...s, radio: { ...s.radio }, id: { ...s.id } }; } catch (e) { toastError(e); } }
  $effect(() => { load(); });
  async function save(ev: Event) {
    ev.preventDefault();
    if (!st) return;
    err = validateStation(st, false);
    if (err) return;
    busy = true;
    try { await api.saveStation(stationBody(st, false)); await refreshNode(); void refreshPtt(); toast('Station saved'); } catch (e) { toastError(e); } finally { busy = false; }
  }
</script>

<section class="card space-y-3 p-4" aria-label="Station">
  <h2 class="text-base font-semibold">Station</h2>
  {#if st}
    <form class="space-y-3" onsubmit={save}>
      <StationFields bind:st radio={false} idToggle={false} idPrefix="stn" />
      <DigitalIdFields bind:st idPrefix="stn" essid />
      <SwitchRow label="Keep modes running in the background" checked={!st.singleMode} testid="single-mode-switch" onchange={(on) => { if (st) st.singleMode = !on; }}>
        <p class="text-xs text-muted">A mode you switch away from stays connected, muted, so you can see its calls. Off: switching stops the old mode. Split timeslots never keep modes in the background. Press Save to apply.</p>
      </SwitchRow>
      {#if err}<p class="text-sm text-danger" role="alert">{err}</p>{/if}
      <button class="btn btn-primary" type="submit" disabled={busy}>{busy ? 'Saving…' : 'Save'}</button>
    </form>
  {:else}<p class="text-sm text-muted">Loading…</p>{/if}
</section>

<section class="card mt-4 space-y-3 p-4" aria-label="Push-to-talk from the browser" data-testid="ptt-card">
  <h2 class="text-base font-semibold">Push-to-talk from the browser</h2>
  <SwitchRow label="Push-to-talk from the browser" checked={app.pttOn} disabled={pttBusy} testid="ptt-switch" onchange={setPtt}>
    <p class="text-xs text-muted">Talk to the network from the Dashboard: turn Listen on for a tile, then hold the mic button or Space. It never keys the local radio. It needs the secure page, since a browser allows the microphone only there: <a class="text-accent underline" href="#/settings/system/https">Secure page (HTTPS)</a>. To check how your voice sounds, see <a class="text-accent underline" href={MIC_HREF} data-testid="ptt-tune-link">Browser mic</a> on the Audio tab.</p>
  </SwitchRow>
  {#if app.pttOn}
    <SwitchRow label="Hold to talk on touch screens" checked={mic.touchHold} testid="ptt-touch-hold" onchange={(on) => setTouchHold(on)}>
      <p class="text-xs text-muted">Off: tap to start talking and tap again to stop. On: hold the button while you talk. Saved in this browser only.</p>
    </SwitchRow>
  {/if}
</section>
