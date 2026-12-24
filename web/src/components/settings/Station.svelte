<script lang="ts">
  import { api } from '../../lib/api';
  import { refreshNode, refreshPtt } from '../../lib/store.svelte';
  import { toast, toastError } from '../../lib/toast.svelte';
  import { stationBody, validateStation } from '../../lib/station';
  import { changedNames, changedPaths, mergeDraft } from '../../lib/draft';
  import type { Station } from '../../lib/types';
  import StationFields from '../StationFields.svelte';
  import DigitalIdFields from '../DigitalIdFields.svelte';
  import SaveBar from './SaveBar.svelte';

  let base = $state.raw<Station | null>(null), st = $state<Station | null>(null), err = $state(''), busy = $state(false);
  async function load() { try { const s = await api.station(); base = { ...s, radio: { ...s.radio }, id: { ...s.id } }; st = structuredClone(base); } catch (e) { toastError(e); } }
  $effect(() => { load(); });
  const LABELS: [string, string][] = [['callsign', 'Station callsign'], ['dmrId', 'DMR ID'], ['nxdnId', 'NXDN ID'], ['essid', 'ESSID']];
  const changed = $derived(base && st ? changedNames(changedPaths(base, st), LABELS) : []);
  async function save(ev: Event) {
    ev.preventDefault();
    if (!st || !base) return;
    err = validateStation(st, false);
    if (err) return;
    busy = true;
    try {
      // Only the changes made here go on top of what is saved now: the radio pages save the same station.
      const s = mergeDraft(base, $state.snapshot(st) as Station, await api.station());
      await api.saveStation(stationBody(s, false)); await refreshNode(); void refreshPtt(); await load(); toast('Station saved');
    } catch (e) { toastError(e); } finally { busy = false; }
  }
</script>

{#if st}
  <form class="space-y-4" onsubmit={save}>
    <section class="card p-4" aria-label="Station">
      <div class="set-rows">
        <StationFields bind:st radio={false} idToggle={false} idPrefix="stn" />
        <DigitalIdFields bind:st idPrefix="stn" essid />
      </div>
    </section>
    <SaveBar {changed} {busy} error={err} ondiscard={() => { if (base) st = structuredClone(base); err = ''; }} />
  </form>
{:else}<p class="text-sm text-muted">Loading…</p>{/if}
