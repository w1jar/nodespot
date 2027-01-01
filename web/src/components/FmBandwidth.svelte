<script lang="ts">
  // The FM bandwidth of a radio module: the channel width and how wide the audio of an Opus call is.
  import type { Station } from '../lib/types';
  import { FM_BANDWIDTHS, FM_BANDWIDTH_HELP, fmBandwidth, setFmBandwidth } from '../lib/radio';
  let { st = $bindable(), id, k4h818 = false }: { st: Station; id: string; k4h818?: boolean } = $props();
</script>

<div class="set-row">
  <label class="label" for={id}>FM bandwidth</label>
  <select {id} class="input" value={fmBandwidth(st.radio, k4h818)} onchange={(e) => setFmBandwidth(st.radio, e.currentTarget.value)} data-testid="fm-bandwidth">
    {#each FM_BANDWIDTHS.filter((b) => !k4h818 || b.value !== 'narrow') as b (b.value)}<option value={b.value}>{b.label}</option>{/each}
  </select>
  <p class="mt-1 text-xs text-muted">{FM_BANDWIDTH_HELP}</p>
</div>
