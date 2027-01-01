<script lang="ts">
  // The FM bandwidth of a radio module (the channel width; a K4H818 has no choice) and, on a 25 kHz channel, how high the audio of an Opus call goes.
  import type { Station } from '../lib/types';
  import { FM_BANDWIDTHS, TX_AUDIO, TX_AUDIO_HELP, setNarrow, setTxAudio, txAudio } from '../lib/radio';
  let { st = $bindable(), idPrefix, k4h818 = false }: { st: Station; idPrefix: string; k4h818?: boolean } = $props();
</script>

{#if !k4h818}
  <div class="set-row">
    <label class="label" for="{idPrefix}-bw">FM bandwidth</label>
    <select id="{idPrefix}-bw" class="input" value={st.radio.narrow ? 'narrow' : 'wide'} onchange={(e) => setNarrow(st.radio, e.currentTarget.value === 'narrow')} data-testid="fm-bandwidth">
      {#each FM_BANDWIDTHS as b (b.value)}<option value={b.value}>{b.label}</option>{/each}
    </select>
  </div>
{/if}
{#if k4h818 || !st.radio.narrow}
  <div class="set-row">
    <label class="label" for="{idPrefix}-txaudio">TX audio</label>
    <select id="{idPrefix}-txaudio" class="input" value={txAudio(st.radio, k4h818) ? String(txAudio(st.radio, k4h818)) : ''} onchange={(e) => setTxAudio(st.radio, e.currentTarget.value)} data-testid="tx-audio">
      {#each TX_AUDIO as a (a.value)}<option value={a.value}>{a.label}</option>{/each}
    </select>
    <p class="mt-1 text-xs text-muted">{TX_AUDIO_HELP}</p>
  </div>
{/if}
