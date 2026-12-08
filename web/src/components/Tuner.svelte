<script lang="ts">
  // The Dashboard's tuner: the one place to change what a tile listens to. A bottom sheet on a phone, a dialog (max-w-2xl) on a desktop; one scroll region.
  // Head: the mode chips (every mode as on the Connections page; Split: the mode on the other slot is disabled), then Add connection and the hidden modes.
  // Body: the mode card of the old Modes page (ModePanel) for the chosen mode. Picking a chip only browses that mode; the card connects, which makes the
  // mode active on the tile's slot, and the tuner closes.
  import { api } from '../lib/api';
  import { app } from '../lib/store.svelte';
  import { settings } from '../lib/settings.svelte';
  import { toast, toastError } from '../lib/toast.svelte';
  import { hiddenModes, modeTitle, orderModes, toggleHidden } from '../lib/modes';
  import { isSplit, modeOnSlot, tsName } from '../lib/hatsplit';
  import { connectionHref, MODE_DOT as DOT, modeChipClass, modeChipState, switchOptions } from '../lib/dashboard';
  import Dialog from './Dialog.svelte';
  import ModePanel from './ModePanel.svelte';
  import AddConnection from './AddConnection.svelte';
  import Menu from './Menu.svelte';
  import SettingsIcon from '@lucide/svelte/icons/settings';
  import EyeOff from '@lucide/svelte/icons/eye-off';

  let { open = $bindable(false), mode = '', slot = 0 }: {
    open: boolean; /** The mode the tuner opens on (the tile's); '' opens the first mode. */ mode?: string;
    /** Split timeslots: the tile's slot (connects go there); Duplex: the timeslot it starts on; 0 otherwise. */ slot?: 0 | 1 | 2;
  } = $props();

  const split = $derived(isSplit(app.node));
  const hatSlot = $derived((split ? slot : 0) as 0 | 1 | 2);
  const current = $derived(split ? (slot ? modeOnSlot(app.node, slot) : '') : (app.node?.active ?? ''));
  const other = $derived(split && slot ? modeOnSlot(app.node, slot === 1 ? 2 : 1) : '');
  const opts = $derived(switchOptions(app.modes, settings.hiddenModes, current, other, settings.modeOrder));
  const hiddenList = $derived(hiddenModes(orderModes(app.modes, settings.modeOrder), settings.hiddenModes ?? [], [current, other].filter(Boolean)));
  let browse = $state(''), hideBusy = $state(false);
  // Each opening starts on the tile's mode.
  $effect(() => { if (open) browse = mode || current || (opts.lines.find((o) => !o.other)?.m.name ?? ''); });
  const title = $derived(split && slot ? `Tune ${tsName(slot)}` : 'Tune');

  async function setHidden(name: string, hide: boolean) {
    if (hideBusy) return;
    hideBusy = true;
    try {
      const s = await api.setHiddenModes(toggleHidden(settings.hiddenModes ?? [], name, hide));
      settings.hiddenModes = s.hiddenModes ?? [];
      toast(`${modeTitle(name, app.modes)} ${hide ? 'hidden' : 'shown'}`);
    } catch (e) { toastError(e); } finally { hideBusy = false; }
  }
</script>

<Dialog bind:open {title} sheet wide full testid="tuner">
  {#snippet header()}
    {#if browse}<a class="btn btn-icon min-h-11 min-w-11 border-transparent text-muted hover:text-fg" href={connectionHref(browse)} data-testid="tuner-settings" aria-label="{modeTitle(browse, app.modes)} settings" title="{modeTitle(browse, app.modes)} settings" onclick={() => (open = false)}><SettingsIcon size={18} aria-hidden="true" /></a>{/if}
  {/snippet}
  {#snippet sub()}
    <div class="flex flex-wrap gap-1.5 px-3 py-2" role="tablist" aria-label="Mode" data-testid="tuner-modes">
      {#each opts.lines as o (o.m.name)}
        {@const c = modeChipState(o.m, split, app.node)}
        {@const sel = browse === o.m.name}
        <button type="button" role="tab" class={modeChipClass(sel)} aria-selected={sel} disabled={o.other} data-testid="tuner-mode" data-mode={o.m.name} data-current={o.current}
          title={o.other ? `${modeTitle(o.m.name, app.modes)} runs on the other timeslot` : ''} onclick={() => (browse = o.m.name)}>
          <span class="size-2 shrink-0 rounded-full {DOT[c.tone]}" aria-hidden="true"></span>{modeTitle(o.m.name, app.modes)}{#if o.other}<span class="text-xs font-normal">· {tsName(slot === 1 ? 2 : 1)}</span>{/if}<span class="sr-only">{o.current ? ' (on this tile)' : ` (${c.text})`}</span>
        </button>
      {/each}
      <AddConnection onadded={(id) => (browse = id)} />
      {#if hiddenList.length}
        <Menu label="{hiddenList.length} hidden {hiddenList.length === 1 ? 'mode' : 'modes'}" align="auto" btnClass="btn min-h-11 gap-1 px-3 text-xs text-muted" items={hiddenMenu}>
          {#snippet trigger()}<EyeOff size={13} aria-hidden="true" /><span data-testid="hidden-chip">+{hiddenList.length} hidden</span>{/snippet}
        </Menu>
        {#snippet hiddenMenu(close: () => void)}
          <div class="px-2 py-1 text-[11px] font-semibold uppercase tracking-wide text-muted">Hidden modes</div>
          {#each hiddenList as h (h.name)}
            <div class="flex items-center gap-2 rounded px-2 py-1 text-sm" data-testid="hidden-item" data-mode={h.name}>
              <span class="min-w-0 flex-1 truncate">{h.title || modeTitle(h.name)}</span>
              <button type="button" role="menuitem" class="btn min-h-10 px-3 btn-accent-outline" disabled={hideBusy} onclick={() => { if (hiddenList.length === 1) close(); void setHidden(h.name, false); }}>Show</button>
            </div>
          {/each}
        {/snippet}
      {/if}
    </div>
  {/snippet}
  {#if browse}
    {#key browse + slot}<ModePanel mode={browse} slot={slot} onconnected={() => (open = false)} />{/key}
  {:else}
    <p class="text-sm text-muted">No connection is set up yet.</p>
  {/if}
</Dialog>
