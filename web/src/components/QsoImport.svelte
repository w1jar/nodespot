<script lang="ts">
  // Import an ADIF file (.adi) into the log. Duplicates are skipped, so the same file can be imported twice.
  import { api } from '../lib/api';
  import { toast, toastError } from '../lib/toast.svelte';
  import { importSummary } from '../lib/qso';
  import { qsoState } from '../lib/qso.svelte';
  import type { QsoImportResult } from '../lib/types';
  import { forgetPastQsos } from '../lib/pastqsos.svelte';
  import Dialog from './Dialog.svelte';

  let { open = $bindable(false) }: { open: boolean } = $props();
  let file = $state<File | null>(null), busy = $state(false), result = $state<QsoImportResult | null>(null);
  $effect(() => { if (open) { file = null; result = null; busy = false; } });
  async function run() {
    if (!file) return;
    busy = true;
    try {
      result = await api.importQso(file);
      if (result.imported > 0) { qsoState.rev++; forgetPastQsos(); }
      toast(importSummary(result));
    } catch (e) { toastError(e); } finally { busy = false; }
  }
</script>
<Dialog bind:open title="Import QSOs" testid="qso-import">
  <div class="space-y-3 text-sm">
    {#if !result}
      <div>
        <label class="label" for="qimpf">ADIF file (.adi)</label>
        <input id="qimpf" type="file" class="input" accept=".adi,.adif,text/plain" onchange={(e) => (file = e.currentTarget.files?.[0] ?? null)} />
      </div>
      <p class="text-xs text-muted">Also reads files from other logging programs. QSOs already in the log (same call, start minute and mode, and band when both have one) are skipped, so importing a file twice is safe. Imported QSOs count as exported.</p>
    {:else}
      <p data-testid="qso-import-result">{importSummary(result)}.</p>
      {#if result.errors.length > 0}
        <div class="rounded-md border border-warn/50 bg-warn/10 p-2" data-testid="qso-import-errors">
          <p class="text-warn">{result.skipped} {result.skipped === 1 ? 'record was' : 'records were'} skipped{result.errors.length < result.skipped ? ` (the first ${result.errors.length} are listed)` : ''}:</p>
          <ul class="mt-1 max-h-40 list-disc space-y-0.5 overflow-y-auto pl-5 text-xs">
            {#each result.errors as e (e.record)}<li>Record {e.record}: {e.reason}</li>{/each}
          </ul>
        </div>
      {/if}
    {/if}
  </div>
  {#snippet footer()}
    {#if !result}
      <button class="btn" onclick={() => (open = false)}>Cancel</button>
      <button class="btn btn-primary" onclick={run} disabled={busy || !file}>{busy ? 'Importing…' : 'Import'}</button>
    {:else}
      <button class="btn btn-primary" onclick={() => (open = false)}>Close</button>
    {/if}
  {/snippet}
</Dialog>
