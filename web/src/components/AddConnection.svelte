<script lang="ts">
  // The form behind "DMR+ connection", "FreeSTAR connection" and "IPSC3 connection" in the Add mode picker (kind): pick a preset of that kind
  // and name it. The new connection is a mode of its own with its own server, password, options and favorites; the preset only fills in what it
  // knows. An IPSC3 server that already has a connection can't be picked (the node refuses a second one too). The caller opens it (`open`).
  import { api } from '../lib/api';
  import { app, refreshModes } from '../lib/store.svelte';
  import { setModeAdded } from '../lib/modeset.svelte';
  import { toast, toastError } from '../lib/toast.svelte';
  import { masterLabel, pickPreset, presetsOfKind, takenMasters, type ConnKind } from '../lib/connpresets';
  import type { ConnectionPreset } from '../lib/types';

  let { open = $bindable(false), kind = 'dmrplus', onadded }: { open: boolean; kind?: ConnKind; onadded?: (id: string) => void } = $props();
  let busy = $state(false);
  let all = $state<ConnectionPreset[]>([]);
  let preset = $state(''), name = $state('');
  const presets = $derived(presetsOfKind(all, kind));
  const taken = $derived(kind === 'ipsc3' ? takenMasters(app.modes) : new Map<string, string>());
  const chosen = $derived(presets.find((p) => p.id === preset));
  const heading = $derived(kind === 'ipsc3' ? 'New IPSC3 connection, server' : kind === 'freestar' ? 'New FreeSTAR connection' : 'New DMR+ connection, start from');

  $effect(() => {
    if (!open || all.length) return;
    api.connectionPresets().then((p) => { all = p; }).catch(toastError);
  });
  // The form starts on a preset of its kind that can be picked (the default one for DMR+).
  $effect(() => {
    if (!open) return;
    const want = pickPreset(presets, taken, presets.some((p) => p.id === preset) ? preset : kind === 'dmrplus' ? 'custom' : '');
    if (want !== preset) preset = want;
  });
  async function add(ev: Event) {
    ev.preventDefault();
    if (busy || !preset) return;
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
  <form class="flex w-full flex-col gap-2 rounded border border-line p-2 sm:flex-row sm:flex-wrap sm:items-end" onsubmit={add} data-testid="add-connection-form" data-kind={kind}>
    {#if kind === 'freestar' && presets.length <= 1}
      <p class="label w-full">{heading}</p>
    {:else}
      <div class="max-sm:w-full"><label class="label" for="ac-preset">{heading}</label>
        <select id="ac-preset" class="input max-sm:w-full" bind:value={preset} disabled={busy}>
          {#each presets as p (p.id)}
            <option value={p.id} disabled={taken.has(p.id)}>{kind === 'ipsc3' ? masterLabel(p) : p.name}{taken.has(p.id) ? ` (already added: ${taken.get(p.id)})` : ''}</option>
          {/each}
        </select></div>
    {/if}
    {#if kind === 'ipsc3' && all.length && !preset}
      <p class="text-sm text-muted" data-testid="add-connection-none">Every IPSC3 server already has a connection.</p>
    {/if}
    <div class="min-w-0 sm:flex-1"><label class="label" for="ac-name">Name</label>
      <input id="ac-name" class="input" maxlength="32" placeholder={chosen?.name ?? 'Custom'} bind:value={name} disabled={busy} autocomplete="off" /></div>
    <div class="flex gap-2"><button class="btn btn-primary" type="submit" disabled={busy || !preset}>{busy ? 'Adding…' : 'Add'}</button>
      <button class="btn" type="button" disabled={busy} onclick={() => (open = false)}>Cancel</button></div>
  </form>
{/if}
