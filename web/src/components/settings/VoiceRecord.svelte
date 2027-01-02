<script lang="ts">
  // The voice recorder: while it is on, the node saves each transmission's sound before and after the vocoder, and the coded voice.
  import { onMount } from 'svelte';
  import { api } from '../../lib/api';
  import { toastError } from '../../lib/toast.svelte';
  import type { VoiceRec } from '../../lib/types';
  import Confirm from '../Confirm.svelte';

  let rec = $state<VoiceRec | null>(null);
  let busy = $state(false), asking = $state(false), root = $state<HTMLElement>();
  async function run(f: () => Promise<VoiceRec | void>) {
    if (busy) return;
    busy = true;
    try { rec = (await f()) ?? rec; } catch (e) { toastError(e); } finally { busy = false; }
  }
  onMount(() => {
    const load = () => { if (!busy) api.voiceRec().then((r) => { if (!busy) rec = r; }).catch(() => { /* the next one */ }); };
    load();
    // Not while the browser tab or the settings page is out of sight.
    const t = setInterval(() => { if (!document.hidden && (!rec || root?.offsetParent)) load(); }, 3000);
    return () => clearInterval(t);
  });
</script>

{#if rec}
  <div class="space-y-2 border-t border-line pt-3" data-testid="voice-rec" bind:this={root}>
    <h4 class="text-sm font-semibold">Record voice</h4>
    <p class="text-xs text-muted">Saves the sound before and after the vocoder, and the coded voice, to find out why a transmission sounds bad. Press Record, transmit, press Stop, then Download. It stops by itself after 30 minutes. Recordings of other stations' calls are included.</p>
    <div class="flex flex-wrap items-center gap-2 text-sm">
      <button type="button" class="btn btn-sm {rec.on ? 'btn-primary' : ''}" disabled={busy} data-testid="voice-rec-toggle"
        onclick={() => run(rec?.on ? api.voiceRecStop : api.voiceRecStart)}>{rec.on ? 'Stop recording' : 'Record'}</button>
      <button type="button" class="btn btn-sm" disabled={busy || !rec.calls || (!rec.on && !!rec.pending)} data-testid="voice-rec-download" onclick={() => run(async () => { await api.voiceRecDownload(); })}>Download</button>
      <button type="button" class="btn btn-sm" disabled={busy || !rec.calls} data-testid="voice-rec-delete" onclick={() => (asking = true)}>Delete</button>
      <span class="text-muted" role="status" data-testid="voice-rec-status">{#if rec.note}{rec.note}{:else if rec.calls}{rec.calls} {rec.calls === 1 ? 'recording' : 'recordings'}, {(rec.bytes / 1048576).toFixed(1)} MB{:else if rec.on}Waiting for a transmission{:else}No recordings{/if}{#if rec.pending && !rec.on}. Preparing the sound after the vocoder{/if}</span>
    </div>
  </div>
  <Confirm bind:open={asking} title="Delete the recordings?" message="All voice recordings are deleted from the node." confirmLabel="Delete" onconfirm={() => run(api.voiceRecDelete)} />
{/if}
