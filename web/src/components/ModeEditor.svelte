<script lang="ts">
  // The "Modes" popup (the Dashboard row's Edit button): the added modes as a vertical list, one per row: a drag handle (re-order, saved at once), the status
  // dot and name, a gear (the mode's settings popup, opened on top of this one; closing it returns here) and an X (remove). Footer: "Add mode" and Close.
  // Everything saves as it is made. The remove dialog and the add picker are dialogs on top of this one too.
  import { api } from '../lib/api';
  import { tick } from 'svelte';
  import { app, refreshModes } from '../lib/store.svelte';
  import { settings } from '../lib/settings.svelte';
  import { toast, toastError } from '../lib/toast.svelte';
  import { isSplit, stopSlot } from '../lib/hatsplit';
  import { focusAfterRemove } from '../lib/focusafter';
  import { modeTitle, orderModes } from '../lib/modes';
  import { MODE_DOT, mergeShownOrder, modeChipState, type switchOptions } from '../lib/dashboard';
  import { openModeSettings } from '../lib/modesettings.svelte';
  import { setModeAdded } from '../lib/modeset.svelte';
  import { stopActive } from '../lib/slotactions.svelte';
  import type { NodeJSON } from '../lib/types';
  import AddMode from './AddMode.svelte';
  import Dialog from './Dialog.svelte';
  import Reorder from './Reorder.svelte';
  import SettingsIcon from '@lucide/svelte/icons/settings';
  import X from '@lucide/svelte/icons/x';

  let { open = $bindable(false), lines, split, node, isRunning }: {
    open: boolean; lines: ReturnType<typeof switchOptions>['lines']; split: boolean; node: NodeJSON | null | undefined; isRunning: (name: string) => boolean;
  } = $props();

  let busy = $state(false);
  // Nothing left to edit: close the popup (the row then only offers "Add mode").
  $effect(() => { if (open && !lines.length) open = false; });

  // Remove: asks first. "Remove" takes the mode off the row (settings, favorites and schedules stay); "Remove and clear settings" also resets the mode's
  // saved settings (DELETE /api/modes/<mode>); for a DMR+ connection the second option is "Delete connection": it deletes the connection (its settings,
  // favorites; schedules are switched off). A running mode is stopped first (the tile's power button call: in Split the slot it runs on).
  let removing = $state<string | null>(null), removeOpen = $state(false);
  const removeInfo = $derived(app.modes.find((m) => m.name === removing));
  const removeTitle = $derived(removing ? modeTitle(removing, app.modes) : '');
  const removeRunning = $derived(!!removing && isRunning(removing));
  function askRemove(name: string) {
    removing = name;
    removeOpen = true;
  }
  /** Returns the background mode that became active (one radio), or ''. */
  async function stopMode(name: string, onSlot?: number): Promise<string> {
    if (!isRunning(name)) return '';
    if (isSplit(node)) {
      const slot = stopSlot(node, name, onSlot);
      if (slot) await api.select('', { slot });
      return '';
    }
    return stopActive();
  }
  async function doRemove(clear: boolean) {
    const name = removing;
    if (!name || busy) return;
    busy = true;
    const title = removeTitle, conn = !!removeInfo?.conn;
    const next = focusAfterRemove(lines.map((o) => o.m.name), name);
    try {
      const now = await stopMode(name, removeInfo?.onSlot);
      if (clear && conn) await api.deleteConnection(name);
      else {
        if (clear) await api.deleteMode(name);
        await setModeAdded(name, false);
      }
      await refreshModes();
      removeOpen = false;
      toast((clear && conn ? `${title} deleted` : clear ? `${title} removed, settings cleared` : `${title} removed`) + (now ? `, ${modeTitle(now, app.modes)} is active` : ''));
      await tick();
      await tick();
      // The dialogs closing hand the focus back to the removed row's X, which is gone: put it on the next row's gear, else on the dashboard's Add mode.
      const target = next ? document.querySelector<HTMLElement>(`[data-testid="mode-gear"][data-mode="${CSS.escape(next)}"]`) : document.querySelector<HTMLElement>('[data-testid="add-mode"]:not(dialog *)');
      target?.focus();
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

<Dialog bind:open title="Modes" sheet testid="modes-dialog">
  <Reorder bind:items={() => lines, setOrder} itemKey={(o) => o.m.name} name={(o) => modeTitle(o.m.name, app.modes)} label="Modes, in order" containerClass="flex flex-col gap-1.5" cellClass="rounded border border-transparent bg-surface-2 pr-1">
    {#snippet children({ m })}
      {@const title = modeTitle(m.name, app.modes)}
      {@const c = modeChipState(m, split, node)}
      <div class="flex min-h-11 min-w-0 flex-1 items-center gap-2 px-1 text-sm font-semibold text-fg" data-testid="mode-row" data-mode={m.name}>
        <span class="size-2 shrink-0 rounded-full {MODE_DOT[c.tone]}" aria-hidden="true"></span><span class="truncate">{title}</span>{#if m.experimental}<span class="badge" data-testid="experimental-badge">Experimental</span>{/if}
      </div>
      <button type="button" class="grid size-11 shrink-0 place-items-center rounded text-muted hover:bg-fg/5 hover:text-fg" aria-label="{title} settings" title="{title} settings" data-testid="mode-gear" data-mode={m.name} onclick={() => openModeSettings(m.name)}><SettingsIcon size={16} aria-hidden="true" /></button>
      <button type="button" class="grid size-11 shrink-0 place-items-center rounded text-muted hover:bg-danger/10 hover:text-danger" disabled={busy} data-testid="mode-remove" aria-label="Remove {title}" title="Remove {title}" onclick={() => askRemove(m.name)}><X size={16} aria-hidden="true" /></button>
    {/snippet}
  </Reorder>
  {#snippet footer()}
    <div class="mr-auto max-sm:has-[form]:w-full"><AddMode /></div>
    <button type="button" class="btn min-h-11 px-4" data-testid="modes-close" onclick={() => (open = false)}>Close</button>
  {/snippet}
</Dialog>

<Dialog bind:open={removeOpen} title="Remove {removeTitle}?" testid="remove-mode-dialog">
  <div class="space-y-2 text-sm">
    {#if removeRunning}<p class="rounded border border-warn/60 bg-warn/5 px-2 py-1 text-warn" role="status" data-testid="remove-running">{removeTitle} is running. Removing it stops it.</p>{/if}
    <p><b>Remove</b> takes {removeTitle} off the row and out of the favorite and schedule pickers. Its settings, favorites and schedules stay; add it again any time with Add mode.</p>
    {#if removeInfo?.conn}
      <p><b>Delete connection</b> deletes this DMR+ connection: its settings, passwords, remembered target and favorites go with it. Its schedules are switched off, not deleted. This cannot be undone.</p>
    {:else}
      <p><b>Remove and clear settings</b> also resets {removeTitle} to its defaults: saved settings, passwords and the remembered target are removed. This cannot be undone.</p>
    {/if}
  </div>
  {#snippet footer()}
    <button type="button" class="btn" disabled={busy} data-testid="remove-cancel" onclick={() => (removeOpen = false)}>Cancel</button>
    <button type="button" class="btn btn-primary" disabled={busy} data-testid="remove-keep" onclick={() => doRemove(false)}>Remove</button>
    <button type="button" class="btn btn-bad-outline" disabled={busy} data-testid="remove-clear" onclick={() => doRemove(true)}>{removeInfo?.conn ? 'Delete connection' : 'Remove and clear settings'}</button>
  {/snippet}
</Dialog>
