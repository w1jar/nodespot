<script lang="ts">
  // "+ Add mode" in the Dashboard's mode row: a picker of the modes that are not in the row, plus "DMR+ connection", "FreeSTAR connection" and
  // "IPSC3 connection" (a new DMR+ login, which runs the AddConnection form with that kind of preset). The mode that was added opens its settings popup.
  import { app } from '../lib/store.svelte';
  import { settings } from '../lib/settings.svelte';
  import { added, setModeAdded } from '../lib/modeset.svelte';
  import { modeTitle, notAddedModes } from '../lib/modes';
  import { isSplit, modeOnSlot } from '../lib/hatsplit';
  import { firstRun, openModeSettings } from '../lib/modesettings.svelte';
  import { toast, toastError } from '../lib/toast.svelte';
  import { CONN_KINDS, type ConnKind } from '../lib/connpresets';
  import AddConnection from './AddConnection.svelte';
  import Dialog from './Dialog.svelte';
  import Plus from '@lucide/svelte/icons/plus';

  let { primary = false }: { /** The row is empty: a prominent button. */ primary?: boolean } = $props();
  let pick = $state(false), conn = $state(false), busy = $state(false), kind = $state<ConnKind>('dmrplus');
  const node = $derived(app.node);
  const running = $derived(isSplit(node) ? [modeOnSlot(node, 1), modeOnSlot(node, 2)].filter(Boolean) : [node?.active ?? ''].filter(Boolean));
  const options = $derived(notAddedModes(app.modes, added.names, running, settings.modeOrder));

  async function add(name: string) {
    if (busy) return;
    busy = true;
    try {
      await setModeAdded(name, true);
      toast(`${modeTitle(name, app.modes)} added`);
      pick = false;
      firstRun.mode = app.modes.find((m) => m.name === name)?.configured ? '' : name;
      openModeSettings(name);
    } catch (e) { toastError(e); } finally { busy = false; }
  }
</script>

{#if !conn}
  <button type="button" class="btn min-h-11 gap-1.5 px-3 {primary ? 'btn-accent-outline' : ''}" data-testid="add-mode" aria-haspopup="dialog" onclick={() => (pick = true)}><Plus size={15} aria-hidden="true" />Add mode</button>
{/if}
<Dialog bind:open={pick} title="Add mode" testid="add-mode-dialog">
  <ul class="space-y-1" data-testid="add-mode-list">
    {#each options as m (m.name)}
      <li><button type="button" class="flex min-h-11 w-full items-center justify-between gap-2 rounded px-3 text-left text-sm font-semibold hover:bg-fg/5 disabled:opacity-50" disabled={busy} data-testid="add-mode-item" data-mode={m.name} onclick={() => add(m.name)}>
        <span class="flex min-w-0 items-center gap-2"><span class="truncate">{m.title || modeTitle(m.name, app.modes)}</span>{#if m.experimental}<span class="badge font-normal" data-testid="experimental-badge">Experimental</span>{/if}</span>{#if !m.configured}<span class="text-xs font-normal text-muted">Set up</span>{/if}
      </button></li>
    {/each}
    {#each CONN_KINDS as k (k.kind)}
      <li><button type="button" class="flex min-h-11 w-full items-center gap-2 rounded px-3 text-left text-sm font-semibold text-accent hover:bg-fg/5" data-testid="add-mode-{k.kind}" title={k.title} onclick={() => { pick = false; kind = k.kind; conn = true; }}><Plus size={14} aria-hidden="true" />{k.label}</button></li>
    {/each}
  </ul>
</Dialog>
<AddConnection bind:open={conn} {kind} onadded={(id) => openModeSettings(id)} />
