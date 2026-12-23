<script lang="ts">
  // TEST ONLY: the D-Star test recorder. Hidden (owner, 2026-12-23): nothing shows it; to use it, put <DStarRecord /> on the D-Star tile in
  // SlotCards.svelte. While it is on, the node saves every call it receives from the reflector
  // (the frames and the software codec's audio of them), for a check of the codec on real calls.
  import { onMount } from 'svelte';
  import { api } from '../lib/api';
  import { toastError } from '../lib/toast.svelte';
  import type { DStarRec } from '../lib/types';
  import Confirm from './Confirm.svelte';

  let rec = $state<DStarRec | null>(null);
  let busy = $state(false), asking = $state(false);
  const size = $derived(rec ? (rec.bytes / 1048576).toFixed(1) : '0');
  async function run(f: () => Promise<DStarRec | void>) {
    if (busy) return;
    busy = true;
    try { rec = (await f()) ?? rec; } catch (e) { toastError(e); } finally { busy = false; }
  }
  onMount(() => {
    const load = () => { if (!busy && !document.hidden) api.dstarRec().then((r) => { if (!busy) rec = r; }).catch(() => { /* the next one */ }); };
    load();
    const t = setInterval(load, 3000);
    return () => clearInterval(t);
  });
</script>

{#if rec}
  <div class="mt-2 flex flex-wrap items-center gap-2 text-sm" data-testid="dstar-rec">
    <button type="button" class="btn btn-sm {rec.on ? 'btn-primary' : ''}" aria-pressed={rec.on} disabled={busy} data-testid="dstar-rec-toggle"
      onclick={() => run(rec?.on ? api.dstarRecStop : api.dstarRecStart)}>{rec.on ? 'Stop recording' : 'Record'}</button>
    {#if rec.calls}
      <button type="button" class="btn btn-sm" disabled={busy} data-testid="dstar-rec-download" onclick={() => run(async () => { await api.dstarRecDownload(); })}>Download</button>
      <button type="button" class="btn btn-sm" disabled={busy} data-testid="dstar-rec-delete" onclick={() => (asking = true)}>Delete</button>
    {/if}
    <span class="text-muted" role="status" data-testid="dstar-rec-status">{#if rec.note}{rec.note}{' '}{/if}{#if rec.calls}{rec.calls} {rec.calls === 1 ? 'call' : 'calls'}, {size} MB{:else if rec.on}Waiting for a call to end{:else if !rec.note}Test: saves received calls{/if}</span>
  </div>
  <Confirm bind:open={asking} title="Delete the recordings?" message="All recorded D-Star calls are deleted from the node." confirmLabel="Delete" onconfirm={() => run(api.dstarRecDelete)} />
{/if}
