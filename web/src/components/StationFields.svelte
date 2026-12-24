<script lang="ts">
  // The station form shared by the first-run setup and Settings: callsign (can be hidden), radio channel and tone, ID on or off.
  import type { Station } from '../lib/types';
  import { CTCSS } from '../lib/station';
  let { st = $bindable(), radio = true, callsign = true, idToggle = true, idPrefix = 'st' }: { st: Station; radio?: boolean; callsign?: boolean; idToggle?: boolean; idPrefix?: string } = $props();
  const id = (k: string) => `${idPrefix}-${k}`;
  let idOn = $state(st.id.enabled !== false);
  $effect(() => { if (idToggle) st.id.enabled = idOn; });
</script>

<div class="set-rows">
  {#if callsign}
    <div class="set-row">
      <label class="label" for={id('call')}>Station callsign</label>
      <input id={id('call')} class="input font-mono uppercase" bind:value={st.callsign} autocomplete="off" placeholder="N0CALL" required />
    </div>
  {/if}
  {#if radio}
      <div class="set-row">
        <label class="label" for={id('freq')}>Frequency (MHz)</label>
        <input id={id('freq')} class="input tabular-nums" type="number" step="0.0005" min="100" max="500" bind:value={st.radio.frequencyMHz} placeholder="146.5200" />
      </div>
      <div class="set-row">
        <label class="label" for={id('tone')}>CTCSS / DCS</label>
        <input id={id('tone')} class="input font-mono" list={id('tones')} bind:value={st.radio.tone} placeholder="none" autocomplete="off" />
        <datalist id={id('tones')}>{#each CTCSS as t}<option value={t}></option>{/each}</datalist>
        <p class="mt-1 text-xs text-muted">A tone such as 100.0 or a DCS code such as D023N. Empty for none.</p>
      </div>
      <div class="set-row">
        <label class="label" for={id('sq')}>Squelch (0 to 8)</label>
        <input id={id('sq')} class="input tabular-nums" type="number" min="0" max="8" bind:value={st.radio.squelch} placeholder="4" />
      </div>
    <label class="set-switch"><input type="checkbox" bind:checked={st.radio.narrow} /><span>Narrow channel<span class="block text-xs text-muted">12.5 kHz in place of 25 kHz.</span></span></label>
  {/if}
  {#if idToggle}<label class="set-switch"><input type="checkbox" bind:checked={idOn} /><span>Identify the station<span class="block text-xs text-muted">The licensee is responsible for IDing.</span></span></label>{/if}
</div>
