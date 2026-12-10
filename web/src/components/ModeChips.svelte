<script lang="ts">
  // The Dashboard's mode row: one chip per added mode (a running mode that was not added shows too). A tap switches the radio to that mode at once and
  // reconnects its last target (Split: asks which timeslot first, in the slot picker SlotCards shows). A mode that runs already does nothing; one that is
  // not set up opens its settings. "Edit" is the setup mode of the row: the status dots become gears, a tap opens the mode's settings popup (it does not
  // switch), the chips can be dragged into a new order and removed (the X: the mode only leaves the row, or its settings are cleared as well), and
  // "Add mode" puts one back or starts a DMR+ connection. No modes yet: no Edit button, just "Add mode".
  import { api } from '../lib/api';
  import { app, refreshModes } from '../lib/store.svelte';
  import { settings } from '../lib/settings.svelte';
  import { toast, toastError } from '../lib/toast.svelte';
  import { modeTitle, orderModes } from '../lib/modes';
  import { hostSlot, isSplit, modeOnSlot } from '../lib/hatsplit';
  import { MODE_DOT, chipAction, chipLabel, mergeShownOrder, modeChipClass, modeChipState, switchOptions } from '../lib/dashboard';
  import { chipSwitch, slotUi } from '../lib/slotactions.svelte';
  import { openModeSettings } from '../lib/modesettings.svelte';
  import { added, setModeAdded } from '../lib/modeset.svelte';
  import AddMode from './AddMode.svelte';
  import Dialog from './Dialog.svelte';
  import Reorder from './Reorder.svelte';
  import SettingsIcon from '@lucide/svelte/icons/settings';
  import X from '@lucide/svelte/icons/x';

  const node = $derived(app.node);
  const split = $derived(isSplit(node));
  const cur = $derived(split ? modeOnSlot(node, 1) : (node?.active ?? ''));
  const other = $derived(split ? modeOnSlot(node, 2) : '');
  const lines = $derived(switchOptions(app.modes, added.names, cur, other, settings.modeOrder).lines);
  const isRunning = (name: string) => (split ? hostSlot(node, name) > 0 : node?.active === name);

  let editing = $state(false), busy = $state(false);
  // Nothing left to edit: leave Edit mode.
  $effect(() => { if (!lines.length) editing = false; });

  // Remove: asks first. "Remove" takes the mode off the row (settings, favorites and schedules stay); "Remove and clear settings" also resets the mode's
  // saved settings (DELETE /api/modes/<mode>), and for a DMR+ connection deletes the connection (its settings, favorites; schedules are switched off).
  // A running mode is not removed: stop it first.
  let removing = $state<string | null>(null), removeOpen = $state(false);
  const removeInfo = $derived(app.modes.find((m) => m.name === removing));
  const removeTitle = $derived(removing ? modeTitle(removing, app.modes) : '');
  function askRemove(name: string) {
    if (isRunning(name)) { toast(`Stop ${modeTitle(name, app.modes)} first`, 'info'); return; }
    removing = name;
    removeOpen = true;
  }
  async function doRemove(clear: boolean) {
    const name = removing;
    if (!name || busy) return;
    busy = true;
    const title = removeTitle, conn = !!removeInfo?.conn;
    try {
      if (clear && conn) await api.deleteConnection(name);
      else {
        if (clear) await api.deleteMode(name);
        await setModeAdded(name, false);
      }
      await refreshModes();
      removeOpen = false;
      toast(clear ? `${title} removed, settings cleared` : `${title} removed`);
    } catch (e) { toastError(e); } finally { busy = false; }
  }
  // Re-order: Reorder hands back the shown modes in their new order; the modes that are not shown keep their places in the saved list.
  // It is saved at once (one request per drop or key press; the server tells every client).
  async function setOrder(next: typeof lines) {
    const prev = settings.modeOrder ?? [];
    const all = orderModes(app.modes, prev).map((m) => m.name);
    settings.modeOrder = mergeShownOrder(all, next.map((o) => o.m.name));
    try {
      const s = await api.setModeOrder(settings.modeOrder);
      settings.modeOrder = s.modeOrder ?? [];
    } catch (e) { settings.modeOrder = prev; toastError(e); }
  }
</script>

{#if lines.length}
  <div class="space-y-1.5" data-testid="mode-chips-wrap">
    <div class="flex flex-wrap items-start gap-1.5">
      <div class="flex min-w-0 flex-wrap gap-1.5 max-sm:w-full sm:flex-1" role="group" aria-label="Modes" data-testid="mode-chips">
        {#if editing}
          <Reorder bind:items={() => lines, setOrder} itemKey={(o) => o.m.name} name={(o) => modeTitle(o.m.name, app.modes)} label="Modes, in order" containerClass="flex w-full flex-wrap gap-1.5" cellClass="rounded border border-transparent bg-surface-2 pr-1">
            {#snippet children({ m })}
              {@const title = modeTitle(m.name, app.modes)}
              <button type="button" class="flex min-h-11 min-w-0 items-center gap-1.5 rounded px-2 text-sm font-semibold text-fg hover:bg-fg/5" aria-label="{title} settings" title="{title} settings" data-testid="mode-chip" data-mode={m.name} onclick={() => openModeSettings(m.name)}>
                <SettingsIcon size={15} class="shrink-0 text-muted" aria-hidden="true" /><span class="truncate">{title}</span>
              </button>
              <button type="button" class="grid size-11 shrink-0 place-items-center rounded text-muted hover:bg-danger/10 hover:text-danger" disabled={busy} data-testid="mode-remove" aria-label="Remove {title}" title="Remove {title}" onclick={() => askRemove(m.name)}><X size={16} aria-hidden="true" /></button>
            {/snippet}
          </Reorder>
        {:else}
          {#each lines as { m } (m.name)}
            {@const slot = split ? hostSlot(node, m.name) : 0}
            {@const running = isRunning(m.name)}
            {@const c = modeChipState(m, split, node)}
            {@const title = modeTitle(m.name, app.modes)}
            {@const label = chipLabel(title, m, { running, slot })}
            {#if chipAction(m, { split, running }).kind === 'setup'}
              <button type="button" class={modeChipClass(false)} aria-label={label} data-testid="mode-chip" data-mode={m.name} onclick={() => openModeSettings(m.name)}>
                <span class="size-2 shrink-0 rounded-full {MODE_DOT[c.tone]}" aria-hidden="true"></span>{title}
              </button>
            {:else}
              <button type="button" class={modeChipClass(running)} disabled={!!slotUi.busy} aria-pressed={running} aria-current={running ? 'true' : undefined} aria-label={label} data-testid="mode-chip" data-mode={m.name} onclick={() => chipSwitch(m.name)}>
                <span class="size-2 shrink-0 rounded-full {MODE_DOT[c.tone]}" aria-hidden="true"></span>{title}{#if running && split}<span class="text-xs font-normal">· TS{slot}</span>{/if}
              </button>
            {/if}
          {/each}
        {/if}
      </div>
      <button type="button" class="btn ml-auto min-h-11 gap-1.5 px-3 {editing ? 'btn-accent-outline' : ''}" aria-pressed={editing} data-testid="modes-edit" title={editing ? 'Leave edit mode' : 'Mode settings, order, add and remove modes'} onclick={() => (editing = !editing)}>
        {#if !editing}<SettingsIcon size={15} aria-hidden="true" />{/if}{editing ? 'Done' : 'Edit'}
      </button>
    </div>
    {#if editing}
      <p class="text-xs text-muted" data-testid="modes-edit-help">Tap a mode to change its settings, drag to reorder, X removes it from the row.</p>
      <div class="flex flex-wrap items-center gap-1.5"><AddMode /></div>
    {/if}
  </div>
{:else if app.modes.length}
  <div class="flex flex-wrap items-center gap-x-3 gap-y-1.5" data-testid="mode-chips-wrap">
    <p class="text-sm text-muted" data-testid="modes-empty">No modes yet. Add one to get started.</p>
    <AddMode primary />
  </div>
{/if}

<Dialog bind:open={removeOpen} title="Remove {removeTitle}?" testid="remove-mode-dialog">
  <div class="space-y-2 text-sm">
    <p><b>Remove</b> takes {removeTitle} off the row and out of the favorite and schedule pickers. Its settings, favorites and schedules stay; add it again any time with Add mode.</p>
    {#if removeInfo?.conn}
      <p><b>Remove and clear settings</b> deletes this DMR+ connection: its settings, passwords, remembered target and favorites go with it. Its schedules are switched off, not deleted. This cannot be undone.</p>
    {:else}
      <p><b>Remove and clear settings</b> also resets {removeTitle} to its defaults: saved settings, passwords and the remembered target are removed. This cannot be undone.</p>
    {/if}
  </div>
  {#snippet footer()}
    <button type="button" class="btn" disabled={busy} data-testid="remove-cancel" onclick={() => (removeOpen = false)}>Cancel</button>
    <button type="button" class="btn btn-primary" disabled={busy} data-testid="remove-keep" onclick={() => doRemove(false)}>Remove</button>
    <button type="button" class="btn btn-bad-outline" disabled={busy} data-testid="remove-clear" onclick={() => doRemove(true)}>Remove and clear settings</button>
  {/snippet}
</Dialog>
