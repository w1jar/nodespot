<script lang="ts">
  // The Parrot (echo test) codec: saved at once, used by the next recording (the node restarts the echo test on a save).
  // On an MMDVM hat there is no choice: the radio hears its own frames as they came, so it only says so.
  // Shown on the Parrot tile, in its Connect panel and in its settings dialog.
  import { api } from '../lib/api';
  import { app, refreshModes } from '../lib/store.svelte';
  import { toast, toastError } from '../lib/toast.svelte';
  import { ECHO_CODECS, echoCodec, echoCodecValues, needsVocoder, parrotPassthrough } from '../lib/modes';
  import { modeSettings } from '../lib/modesettings.svelte';
  import { vocoder } from '../lib/vocoder.svelte';
  import VocoderAction from './VocoderAction.svelte';

  let { id = 'echo-codec' }: { id?: string } = $props();
  const info = $derived(app.modes.find((m) => m.name === 'echotest'));
  let busy = $state(false);
  const codec = $derived(echoCodec(info));
  const passthrough = $derived(parrotPassthrough(app.node?.radio.preset, app.node?.radio.hatMode));
  const ambeNote = $derived(codec !== 'plain' && needsVocoder(info, vocoder.status, app.node?.radio.preset, app.node?.vocoder));
  async function setCodec(ev: Event) {
    const el = ev.currentTarget as HTMLSelectElement, v = el.value;
    if (busy || v === codec) return;
    busy = true;
    try {
      await api.saveMode('echotest', { values: echoCodecValues(info, v) });
      await refreshModes();
      toast(`Parrot codec: ${ECHO_CODECS.find((o) => o.value === v)?.label ?? v}. The next recording uses it.`);
    } catch (e) { el.value = codec; toastError(e); } finally { busy = false; }
  }
</script>

{#if passthrough}
  <p class="flex flex-wrap items-center gap-2" data-testid="echo-passthrough"><span class="label !mb-0">Codec</span><span class="text-sm">{passthrough}</span></p>
{:else if info}
  <div class="space-y-1.5" data-testid="echo-codec">
    <div class="flex flex-wrap items-center gap-2">
      <label class="label !mb-0" for={id}>Codec</label>
      <select {id} class="input !min-h-9 !w-auto min-w-0 max-w-full py-1" value={codec} disabled={busy} onchange={setCodec}>
        {#each ECHO_CODECS as o (o.value)}<option value={o.value}>{o.label}</option>{/each}
      </select>
    </div>
    {#if ambeNote}
      <p class="text-xs text-warn" role="status" data-testid="echo-ambe-note">This codec needs a vocoder. Until there is one, the playback is not coded.</p>
      <div class="flex flex-wrap items-center gap-2"><VocoderAction onleave={() => (modeSettings.open = false)} /></div>
    {/if}
  </div>
{/if}
