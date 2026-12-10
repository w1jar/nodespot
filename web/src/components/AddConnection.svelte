<script lang="ts">
  // "Add DMR+ connection" in the Dashboard's mode row (Edit): pick a preset (FreeSTAR, DMR+ IPSC2, Custom) and name it. The new connection is a mode of
  // its own with its own server, password, options and favorites; the preset only fills in what it knows.
  import { api } from '../lib/api';
  import { refreshModes } from '../lib/store.svelte';
  import { toast, toastError } from '../lib/toast.svelte';
  import type { ConnectionPreset } from '../lib/types';
  import Plus from '@lucide/svelte/icons/plus';

  let { onadded }: { onadded?: (id: string) => void } = $props();
  let open = $state(false), busy = $state(false);
  let presets = $state<ConnectionPreset[]>([]);
  let preset = $state('custom'), name = $state('');
  const chosen = $derived(presets.find((p) => p.id === preset));

  async function show() {
    open = true;
    if (!presets.length) {
      try { presets = await api.connectionPresets(); if (!presets.some((p) => p.id === preset)) preset = presets[0]?.id ?? 'custom'; } catch (e) { toastError(e); }
    }
  }
  async function add(ev: Event) {
    ev.preventDefault();
    if (busy) return;
    busy = true;
    try {
      const c = await api.addConnection(preset, name.trim());
      await refreshModes();
      toast(`${c.name} added`);
      open = false;
      name = '';
      onadded?.(c.id);
    } catch (e) { toastError(e); } finally { busy = false; }
  }
</script>

{#if !open}
  <button type="button" class="btn !min-h-10 gap-1 !px-2.5 text-xs text-muted" data-testid="add-connection" title="Add another DMR+ login: its own server, password, options and favorites" onclick={show}><Plus size={13} aria-hidden="true" />Add DMR+ connection</button>
{:else}
  <form class="flex w-full flex-wrap items-end gap-2 rounded border border-line p-2" onsubmit={add} data-testid="add-connection-form">
    <div><label class="label" for="ac-preset">Start from</label>
      <select id="ac-preset" class="input" bind:value={preset} disabled={busy}>{#each presets as p (p.id)}<option value={p.id}>{p.name}</option>{/each}</select></div>
    <div class="min-w-0 flex-1"><label class="label" for="ac-name">Name</label>
      <input id="ac-name" class="input" maxlength="32" placeholder={chosen?.name ?? 'Custom'} bind:value={name} disabled={busy} autocomplete="off" /></div>
    <button class="btn btn-primary" type="submit" disabled={busy}>{busy ? 'Adding…' : 'Add'}</button>
    <button class="btn" type="button" disabled={busy} onclick={() => (open = false)}>Cancel</button>
  </form>
{/if}
