<script lang="ts">
  // The form behind "DMR+ connection" in the Add mode picker: pick a preset (FreeSTAR, DMR+ IPSC2, Custom) and name it. The new connection is a mode of
  // its own with its own server, password, options and favorites; the preset only fills in what it knows. The caller opens it (`open`).
  import { api } from '../lib/api';
  import { refreshModes } from '../lib/store.svelte';
  import { setModeAdded } from '../lib/modeset.svelte';
  import { toast, toastError } from '../lib/toast.svelte';
  import type { ConnectionPreset } from '../lib/types';

  let { open = $bindable(false), onadded }: { open: boolean; onadded?: (id: string) => void } = $props();
  let busy = $state(false);
  let presets = $state<ConnectionPreset[]>([]);
  let preset = $state('custom'), name = $state('');
  const chosen = $derived(presets.find((p) => p.id === preset));

  $effect(() => {
    if (!open || presets.length) return;
    api.connectionPresets().then((p) => { presets = p; if (!p.some((x) => x.id === preset)) preset = p[0]?.id ?? 'custom'; }).catch(toastError);
  });
  async function add(ev: Event) {
    ev.preventDefault();
    if (busy) return;
    busy = true;
    try {
      const c = await api.addConnection(preset, name.trim());
      await refreshModes();
      await setModeAdded(c.id, true);
      toast(`${c.name} added`);
      open = false;
      name = '';
      onadded?.(c.id);
    } catch (e) { toastError(e); } finally { busy = false; }
  }
</script>

{#if open}
  <form class="flex w-full flex-col gap-2 rounded border border-line p-2 sm:flex-row sm:flex-wrap sm:items-end" onsubmit={add} data-testid="add-connection-form">
    <div class="max-sm:w-full"><label class="label" for="ac-preset">New DMR+ connection, start from</label>
      <select id="ac-preset" class="input max-sm:w-full" bind:value={preset} disabled={busy}>{#each presets as p (p.id)}<option value={p.id}>{p.name}</option>{/each}</select></div>
    <div class="min-w-0 sm:flex-1"><label class="label" for="ac-name">Name</label>
      <input id="ac-name" class="input" maxlength="32" placeholder={chosen?.name ?? 'Custom'} bind:value={name} disabled={busy} autocomplete="off" /></div>
    <div class="flex gap-2"><button class="btn btn-primary" type="submit" disabled={busy}>{busy ? 'Adding…' : 'Add'}</button>
      <button class="btn" type="button" disabled={busy} onclick={() => (open = false)}>Cancel</button></div>
  </form>
{/if}
