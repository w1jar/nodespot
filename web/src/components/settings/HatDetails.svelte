<script lang="ts">
  // The auto-leveler's details on the Audio tab, folded under the box for DMR, YSF and NXDN: whether it remembers each station's level
  // (and forgetting them) and where your own calls stand (calibration). The switch is saved on its
  // own, over the station as stored now, and applies from the next call.
  import { HAT_MEMORY_HELP, HAT_MEMORY_LABEL, memoryText, ownText } from '../../lib/hatlevel';
  import { api } from '../../lib/api';
  import { levelerMemoryBody } from '../../lib/mmdvm';
  import { stationBody } from '../../lib/station';
  import { refreshNode } from '../../lib/store.svelte';
  import { toast, toastError } from '../../lib/toast.svelte';
  import type { HatLevel } from '../../lib/types';

  let { hat, onchange }: { hat: HatLevel; onchange?: () => void } = $props();
  let busy = $state(false);
  async function toggleMemory(ev: Event) {
    const box = ev.currentTarget as HTMLInputElement, on = box.checked;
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
  <div class="space-y-1">
    <label class="flex items-center gap-2 text-sm"><input type="checkbox" class="size-4 accent-[var(--accent)]" checked={hat.memoryOn ?? true} disabled={busy || !hat.levelerOn} onchange={toggleMemory} data-testid="hat-memory-toggle" />{HAT_MEMORY_LABEL}</label>
    <div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted">
      <span data-testid="hat-memory-count">{memoryText(hat.memoryStations)}</span>
      <button type="button" class="rounded border border-line px-2 py-0.5 text-text disabled:opacity-50" disabled={busy || !hat.memoryStations} onclick={forget} data-testid="hat-memory-clear">Forget</button>
    </div>
    <p class="text-xs text-muted">{HAT_MEMORY_HELP}</p>
  </div>
  <p class="text-xs text-muted tabular-nums" data-testid="hat-own">{ownText(hat)}</p>
</div>
