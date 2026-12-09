<script lang="ts">
  // Export the finished QSOs of a range (always UTC, whatever the log page shows) as ADIF or CSV. The count shows before the download; exporting marks them exported.
  import { api } from '../lib/api';
  import { toast, toastError } from '../lib/toast.svelte';
  import { PRESETS, presetQuery } from '../lib/qso';
  import type { Preset } from '../lib/qso';
  import { qsoState } from '../lib/qso.svelte';
  import Dialog from './Dialog.svelte';

  let { open = $bindable(false), onshownoband = () => {} }: { open: boolean; onshownoband?: () => void } = $props();
  let preset = $state<Preset>('since'), format = $state<'adif' | 'csv'>('adif'), from = $state(''), to = $state('');
  let count = $state<number | null>(null), noBand = $state(0), anyway = $state(false), busy = $state(false);
  const query = $derived(presetQuery(preset, new Date(), from, to));
  let seq = 0;
  $effect(() => {
    if (!open) return;
    const qy = query, n = ++seq;
    count = null; noBand = 0; anyway = false;
    api.qsos({ ...qy, limit: 1 }).then((p) => { if (n === seq) count = p.total; }).catch(() => { if (n === seq) count = null; });
    api.qsos({ ...qy, noband: true, limit: 1 }).then((p) => { if (n === seq) noBand = p.total; }).catch(() => { if (n === seq) noBand = 0; });
  });
  const pick = (p: Preset) => { preset = p; if (p !== 'custom') { from = ''; to = ''; } };
  async function download() {
    busy = true;
    try {
      const r = await api.exportQso({ ...query, skipNoBand: noBand > 0 && !anyway }, format);
      const url = URL.createObjectURL(r.blob), a = document.createElement('a');
      a.href = url; a.download = r.name; document.body.append(a); a.click(); a.remove(); setTimeout(() => URL.revokeObjectURL(url), 1000);
      toast(`Exported ${r.count} ${r.count === 1 ? 'QSO' : 'QSOs'}`);
      qsoState.rev++; open = false;
    } catch (e) { toastError(e); } finally { busy = false; }
  }
</script>
<Dialog bind:open title="Export QSOs">
  <div class="space-y-3 text-sm">
    <fieldset><legend class="label">Range (UTC days, not your local time)</legend>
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
    <p data-testid="qso-export-count">{count === null ? 'Counting…' : `${Math.max(0, count - (anyway ? 0 : noBand))} ${count - (anyway ? 0 : noBand) === 1 ? 'QSO' : 'QSOs'} will be exported.`}</p>
    {#if noBand > 0}
      <div class="rounded-md border border-warn/50 bg-warn/10 p-2" role="alert" data-testid="qso-export-noband">
        <p class="text-warn">{noBand} {noBand === 1 ? 'QSO has' : 'QSOs have'} no band; QRZ will drop {noBand === 1 ? 'it' : 'them'}. They are left out unless you export anyway.</p>
        <div class="mt-1 flex flex-wrap items-center gap-x-4 gap-y-1">
          <button type="button" class="underline" onclick={() => { open = false; onshownoband(); }}>Show them in the log</button>
          <label class="flex items-center gap-1.5"><input type="checkbox" bind:checked={anyway} />Export anyway</label>
        </div>
      </div>
    {/if}
    <p class="text-xs text-muted">QSOs still in progress are skipped; end them first. Exported QSOs are marked, so “Since last export” gives only new or edited ones next time.</p>
  </div>
  {#snippet footer()}
    <button class="btn" onclick={() => (open = false)}>Cancel</button>
    <button class="btn btn-primary" onclick={download} disabled={busy || count === null || count - (anyway ? 0 : noBand) <= 0}>{busy ? 'Exporting…' : 'Download'}</button>
  {/snippet}
</Dialog>
