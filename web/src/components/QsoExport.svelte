<script lang="ts">
  // Export the finished QSOs of a UTC range as ADIF or CSV. The count shows before the download; exporting marks them exported.
  import { api } from '../lib/api';
  import { toast, toastError } from '../lib/toast.svelte';
  import { PRESETS, presetQuery } from '../lib/qso';
  import type { Preset } from '../lib/qso';
  import { qsoState } from '../lib/qso.svelte';
  import Dialog from './Dialog.svelte';

  let { open = $bindable(false) }: { open: boolean } = $props();
  let preset = $state<Preset>('since'), format = $state<'adif' | 'csv'>('adif'), from = $state(''), to = $state('');
  let count = $state<number | null>(null), busy = $state(false);
  const query = $derived(presetQuery(preset, new Date(), from, to));
  let seq = 0;
  $effect(() => {
    if (!open) return;
    const qy = query, n = ++seq;
    count = null;
    api.qsos({ ...qy, limit: 1 }).then((p) => { if (n === seq) count = p.total; }).catch(() => { if (n === seq) count = null; });
  });
  const pick = (p: Preset) => { preset = p; if (p !== 'custom') { from = ''; to = ''; } };
  async function download() {
    busy = true;
    try {
      const r = await api.exportQso(query, format);
      const url = URL.createObjectURL(r.blob), a = document.createElement('a');
      a.href = url; a.download = r.name; document.body.append(a); a.click(); a.remove(); setTimeout(() => URL.revokeObjectURL(url), 1000);
      toast(`Exported ${r.count} ${r.count === 1 ? 'QSO' : 'QSOs'}`);
      qsoState.rev++; open = false;
    } catch (e) { toastError(e); } finally { busy = false; }
  }
</script>
<Dialog bind:open title="Export QSOs">
  <div class="space-y-3 text-sm">
    <fieldset><legend class="label">Range (UTC)</legend>
      <div class="flex flex-wrap gap-1" role="group" aria-label="Range">
        {#each PRESETS as p (p.id)}<button type="button" class="btn btn-sm {preset === p.id ? 'btn-primary' : ''}" aria-pressed={preset === p.id} onclick={() => pick(p.id)}>{p.label}</button>{/each}
      </div>
      <div class="mt-2 grid grid-cols-2 gap-2">
        <div><label class="label" for="qexf">From (UTC)</label><input id="qexf" type="date" class="input" bind:value={from} oninput={() => (preset = 'custom')} /></div>
        <div><label class="label" for="qext">To (UTC)</label><input id="qext" type="date" class="input" bind:value={to} oninput={() => (preset = 'custom')} /></div>
      </div>
    </fieldset>
    <fieldset><legend class="label">Format</legend>
      <div class="flex gap-1" role="group" aria-label="Format">
        <button type="button" class="btn btn-sm {format === 'adif' ? 'btn-primary' : ''}" aria-pressed={format === 'adif'} onclick={() => (format = 'adif')}>ADIF (.adi)</button>
        <button type="button" class="btn btn-sm {format === 'csv' ? 'btn-primary' : ''}" aria-pressed={format === 'csv'} onclick={() => (format = 'csv')}>CSV</button>
      </div>
    </fieldset>
    <p data-testid="qso-export-count">{count === null ? 'Counting…' : `${count} ${count === 1 ? 'QSO' : 'QSOs'} will be exported.`}</p>
    <p class="text-xs text-muted">QSOs still in progress are skipped; end them first. Exported QSOs are marked, so “Since last export” gives only new or edited ones next time.</p>
  </div>
  {#snippet footer()}
    <button class="btn" onclick={() => (open = false)}>Cancel</button>
    <button class="btn btn-primary" onclick={download} disabled={busy || count === 0}>{busy ? 'Exporting…' : 'Download'}</button>
  {/snippet}
</Dialog>
