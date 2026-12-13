<script lang="ts">
  // The Dashboard's tuner: the one place to change what a tile listens to. A bottom sheet on a phone, a dialog (max-w-2xl) on a desktop; one scroll region.
  // It tunes the tile's current mode only (the mode row on the Dashboard switches modes): only the tuning controls of the mode (ModePanel, flat: connect row,
  // lists, codec; the tile shows the status). Connecting makes the mode active on the tile's slot, and the tuner closes.
  import { app } from '../lib/store.svelte';
  import { modeTitle } from '../lib/modes';
  import { isSplit, modeOnSlot, tsName } from '../lib/hatsplit';
  import Dialog from './Dialog.svelte';
  import ModePanel from './ModePanel.svelte';
  import { added } from '../lib/modeset.svelte';
  import { tuneBar } from '../lib/tunebar.svelte';

  let { open = $bindable(false), mode = '', slot = 0 }: {
    open: boolean; /** The mode the tuner opens on (the tile's); '' takes the mode running on the slot. */ mode?: string;
    /** Split timeslots: the tile's slot (connects go there); Duplex: the timeslot it starts on; 0 otherwise. */ slot?: 0 | 1 | 2;
  } = $props();

  // The TS1/TS2 switch in the heading picks the timeslot of the rows and of Connect (ModePanel binds it); each opening starts from the slot the tuner was opened for.
  let tsel = $state<1 | 2 | null>(null);
  $effect(() => { if (open) tsel = null; });
  const split = $derived(isSplit(app.node));
  const current = $derived(split ? (slot ? modeOnSlot(app.node, slot) : '') : (app.node?.active ?? ''));
  const target = $derived(mode || current);
  const title = $derived(target ? `Tune ${split && slot ? `${tsName(slot)} ` : ''}${modeTitle(target, app.modes)}` : 'Tune');
</script>

<Dialog bind:open {title} sheet wide full fullWidth="sm:max-w-[min(960px,92vw)]" testid="tuner" headerCenter={!!(target && tuneBar.shown)}>
  {#snippet header()}
    {#if target && tuneBar.shown}
      <div class="relative inline-flex shrink-0 rounded border border-line" role="group" aria-label="Timeslot" title="The DMR timeslot to list and connect on" data-testid="slot-toggle">
        {#each [1, 2] as n (n)}
          <button type="button" class="min-h-9 min-w-16 px-3 text-sm font-medium first:rounded-l last:rounded-r sm:min-w-24 {tuneBar.slot === n ? 'bg-accent/10 text-accent' : 'text-muted hover:bg-surface'}" aria-pressed={tuneBar.slot === n} data-slot={n} disabled={tuneBar.busy} onclick={() => (tsel = n as 1 | 2)}>
            TS{n}
          </button>
        {/each}
      </div>
    {/if}
  {/snippet}
  {#if target}
    {#key target + slot}<ModePanel mode={target} slot={slot} bind:tsel onconnected={() => (open = false)} />{/key}
  {:else}
    <p class="text-sm text-muted" data-testid="tuner-empty">{added.names.length ? 'Nothing runs here. Pick a mode in the mode row on the Dashboard.' : 'No modes yet. Close this and use Add mode in the mode row on the Dashboard.'}</p>
  {/if}
</Dialog>
