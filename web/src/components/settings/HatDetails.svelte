<script lang="ts">
  // The auto-leveler's details on the Levels page, folded under the box for the calls passed through: whether it remembers each station's level
  // (and forgetting them) and where your own calls stand (own; a P25 hat does not measure them). The switch is saved on its
  // own, over the station as stored now, and applies from the next call.
  import { HAT_MEMORY_HELP, HAT_MEMORY_LABEL, memoryText, ownText } from '../../lib/hatlevel';
  import { api } from '../../lib/api';
  import { levelerMemoryBody } from '../../lib/mmdvm';
  import { stationBody } from '../../lib/station';
  import { refreshNode } from '../../lib/store.svelte';
  import { toast, toastError } from '../../lib/toast.svelte';
  import type { HatLevel } from '../../lib/types';
  import SwitchRow from './SwitchRow.svelte';

  let { hat, own = true, onchange }: { hat: HatLevel; own?: boolean; onchange?: () => void } = $props();
  let busy = $state(false);
  async function toggleMemory(on: boolean, box: HTMLInputElement) {
    busy = true;
    try {
      await api.saveStation(stationBody(levelerMemoryBody(await api.station(), on), false));
      await refreshNode(); onchange?.(); toast(on ? 'Remembering stations' : 'Not remembering stations');
    } catch (e) { toastError(e); box.checked = hat.memoryOn ?? true; } finally { busy = false; }
  }
  async function forget() {
    busy = true;
    try { await api.hatForget(); await refreshNode(); onchange?.(); toast('Station memory cleared'); } catch (e) { toastError(e); } finally { busy = false; }
  }
</script>

<div class="space-y-3" data-testid="hat-details">
  <SwitchRow label={HAT_MEMORY_LABEL} checked={hat.memoryOn ?? true} disabled={busy || !hat.levelerOn} help={HAT_MEMORY_HELP} testid="hat-memory-toggle" onchange={toggleMemory}>
    <div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted">
      <span data-testid="hat-memory-count">{memoryText(hat.memoryStations)}</span>
      <button type="button" class="btn btn-sm btn-accent-outline" disabled={busy || !hat.memoryStations} onclick={forget} data-testid="hat-memory-clear">Forget</button>
    </div>
  </SwitchRow>
  {#if own}<p class="text-xs text-muted tabular-nums" data-testid="hat-own">{ownText(hat)}</p>{/if}
</div>
