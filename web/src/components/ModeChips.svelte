<script lang="ts">
  // The Dashboard's mode row: one chip per visible mode. A tap switches the radio to that mode at once and reconnects its last target (Split: asks
  // which timeslot first, in the slot picker SlotCards shows). A mode that runs already does nothing; one that is not set up opens its settings.
  // "Edit" is the setup mode of the row: the status dots become gears, a tap opens the mode's settings popup (it does not switch), the chips can be
  // dragged into a new order, hidden (the eye) and shown again (+N hidden), and a DMR+ connection can be added.
  import { api } from '../lib/api';
  import { app } from '../lib/store.svelte';
  import { settings } from '../lib/settings.svelte';
  import { toast, toastError } from '../lib/toast.svelte';
  import { hiddenModes, modeTitle, orderModes, toggleHidden } from '../lib/modes';
  import { hostSlot, isSplit, modeOnSlot } from '../lib/hatsplit';
  import { MODE_DOT, chipAction, chipLabel, mergeShownOrder, modeChipClass, modeChipState, switchOptions } from '../lib/dashboard';
  import { chipSwitch, slotUi } from '../lib/slotactions.svelte';
  import { openModeSettings } from '../lib/modesettings.svelte';
  import AddConnection from './AddConnection.svelte';
  import Menu from './Menu.svelte';
  import Reorder from './Reorder.svelte';
  import SettingsIcon from '@lucide/svelte/icons/settings';
  import Eye from '@lucide/svelte/icons/eye';
  import EyeOff from '@lucide/svelte/icons/eye-off';

  const node = $derived(app.node);
  const split = $derived(isSplit(node));
  const cur = $derived(split ? modeOnSlot(node, 1) : (node?.active ?? ''));
  const other = $derived(split ? modeOnSlot(node, 2) : '');
  const lines = $derived(switchOptions(app.modes, settings.hiddenModes, cur, other, settings.modeOrder).lines);
  const hiddenList = $derived(hiddenModes(orderModes(app.modes, settings.modeOrder), settings.hiddenModes ?? [], [cur, other].filter(Boolean)));
  const isRunning = (name: string) => (split ? hostSlot(node, name) > 0 : node?.active === name);

  let editing = $state(false), busy = $state(false);

  async function setHidden(name: string, hide: boolean) {
    if (busy) return;
    busy = true;
    try {
      const s = await api.setHiddenModes(toggleHidden(settings.hiddenModes ?? [], name, hide));
      settings.hiddenModes = s.hiddenModes ?? [];
      toast(`${modeTitle(name, app.modes)} ${hide ? 'hidden' : 'shown'}`);
    } catch (e) { toastError(e); } finally { busy = false; }
  }
  // Re-order: Reorder hands back the shown modes in their new order; the hidden ones keep their places in the saved list, which names every mode.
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

{#if lines.length || hiddenList.length}
  <div class="space-y-1.5" data-testid="mode-chips-wrap">
    <div class="flex flex-wrap items-start gap-1.5">
      <div class="flex min-w-0 flex-wrap gap-1.5 max-sm:w-full sm:flex-1" role="group" aria-label="Modes" data-testid="mode-chips">
        {#if editing}
          <Reorder bind:items={() => lines, setOrder} itemKey={(o) => o.m.name} name={(o) => modeTitle(o.m.name, app.modes)} label="Modes, in order" containerClass="flex w-full flex-wrap gap-1.5" cellClass="rounded border border-transparent bg-surface-2 pr-1">
            {#snippet children({ m })}
              {@const title = modeTitle(m.name, app.modes)}
              {@const running = isRunning(m.name)}
              <button type="button" class="flex min-h-11 min-w-0 items-center gap-1.5 rounded px-2 text-sm font-semibold text-fg hover:bg-fg/5" aria-label="{title} settings" title="{title} settings" data-testid="mode-chip" data-mode={m.name} onclick={() => openModeSettings(m.name)}>
                <SettingsIcon size={15} class="shrink-0 text-muted" aria-hidden="true" /><span class="truncate">{title}</span>
              </button>
              <button type="button" class="grid size-11 shrink-0 place-items-center rounded text-muted hover:bg-fg/5 hover:text-fg disabled:opacity-40" disabled={busy || running} data-testid="mode-hide" aria-label="Hide {title}" title={running ? `${title} runs, so it stays in the row` : `Hide ${title}`} onclick={() => setHidden(m.name, true)}><EyeOff size={16} aria-hidden="true" /></button>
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
      <button type="button" class="btn ml-auto min-h-11 gap-1.5 px-3 {editing ? 'btn-accent-outline' : ''}" aria-pressed={editing} data-testid="modes-edit" title={editing ? 'Leave edit mode' : 'Mode settings, order and hidden modes'} onclick={() => (editing = !editing)}>
        {#if !editing}<SettingsIcon size={15} aria-hidden="true" />{/if}{editing ? 'Done' : 'Edit'}
      </button>
    </div>
    {#if editing}
      <p class="text-xs text-muted" data-testid="modes-edit-help">Tap a mode to change its settings, drag to reorder.</p>
      <div class="flex flex-wrap items-center gap-1.5">
        {#if hiddenList.length}
          <Menu label="{hiddenList.length} hidden {hiddenList.length === 1 ? 'mode' : 'modes'}" align="auto" btnClass="btn min-h-11 gap-1 px-3 text-xs text-muted" items={hiddenMenu}>
            {#snippet trigger()}<EyeOff size={13} aria-hidden="true" /><span data-testid="hidden-chip">+{hiddenList.length} hidden</span>{/snippet}
          </Menu>
          {#snippet hiddenMenu(close: () => void)}
            <div class="px-2 py-1 text-[11px] font-semibold uppercase tracking-wide text-muted">Hidden modes</div>
            {#each hiddenList as h (h.name)}
              <div class="flex items-center gap-2 rounded px-2 py-1 text-sm" data-testid="hidden-item" data-mode={h.name}>
                <span class="min-w-0 flex-1 truncate">{h.title || modeTitle(h.name)}</span>
                <button type="button" role="menuitem" class="btn min-h-10 gap-1 px-3 btn-accent-outline" disabled={busy} onclick={() => { if (hiddenList.length === 1) close(); void setHidden(h.name, false); }}><Eye size={13} aria-hidden="true" />Show</button>
              </div>
            {/each}
          {/snippet}
        {/if}
        <AddConnection onadded={(id) => openModeSettings(id)} />
      </div>
    {/if}
  </div>
{/if}
