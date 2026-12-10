<script lang="ts">
  // The Dashboard's tuner: the one place to change what a tile listens to. A bottom sheet on a phone, a dialog (max-w-2xl) on a desktop; one scroll region.
  // It tunes the tile's current mode only (the mode row on the Dashboard switches modes): the mode card (ModePanel) with its status, connect and
  // favorites. Connecting makes the mode active on the tile's slot, and the tuner closes. The gear opens that mode's settings popup.
  import { app } from '../lib/store.svelte';
  import { modeTitle } from '../lib/modes';
  import { isSplit, modeOnSlot, tsName } from '../lib/hatsplit';
  import { openModeSettings } from '../lib/modesettings.svelte';
  import Dialog from './Dialog.svelte';
  import ModePanel from './ModePanel.svelte';
  import { added } from '../lib/modeset.svelte';
  import SettingsIcon from '@lucide/svelte/icons/settings';

  let { open = $bindable(false), mode = '', slot = 0 }: {
    open: boolean; /** The mode the tuner opens on (the tile's); '' takes the mode running on the slot. */ mode?: string;
    /** Split timeslots: the tile's slot (connects go there); Duplex: the timeslot it starts on; 0 otherwise. */ slot?: 0 | 1 | 2;
  } = $props();

  const split = $derived(isSplit(app.node));
  const current = $derived(split ? (slot ? modeOnSlot(app.node, slot) : '') : (app.node?.active ?? ''));
  const target = $derived(mode || current);
  const title = $derived(split && slot ? `Tune ${tsName(slot)}` : 'Tune');
</script>

<Dialog bind:open {title} sheet wide full testid="tuner">
  {#snippet header()}
    {#if target}<button type="button" class="btn btn-icon min-h-11 min-w-11 border-transparent text-muted hover:text-fg" data-testid="tuner-settings" aria-label="{modeTitle(target, app.modes)} settings" title="{modeTitle(target, app.modes)} settings" onclick={() => { open = false; openModeSettings(target); }}><SettingsIcon size={18} aria-hidden="true" /></button>{/if}
  {/snippet}
  {#if target}
    {#key target + slot}<ModePanel mode={target} slot={slot} onconnected={() => (open = false)} />{/key}
  {:else}
    <p class="text-sm text-muted" data-testid="tuner-empty">{added.names.length ? 'Nothing runs here. Pick a mode in the mode row on the Dashboard.' : 'No modes yet. Close this and use Add mode in the mode row on the Dashboard.'}</p>
  {/if}
</Dialog>
