<script lang="ts">
  // The Dashboard's mode row: one chip per added mode (a running mode that was not added shows too). A tap switches the radio to that mode at once and
  // reconnects its last target (Split: asks which timeslot first, in the slot picker SlotCards shows). A mode that runs already does nothing; one that is
  // not set up opens its settings. The pencil cell at the end of the row opens the "Modes" popup (ModeEditor: settings, order, remove, add).
  // No modes yet: no pencil, just "Add mode".
  import { app } from '../lib/store.svelte';
  import { settings } from '../lib/settings.svelte';
  import { modeTitle } from '../lib/modes';
  import { bmShared } from '../lib/bmstate.svelte';
  import { tgifShared } from '../lib/tgifstate.svelte';
  import { added } from '../lib/modeset.svelte';
  import { hostSlot, isSplit, modeOnSlot } from '../lib/hatsplit';
  import { BG_DOT, BG_TALK_DOT, IDLE_DOT, MODE_DOT, chipIdle, SETUP_TEXT, chipAction, chipLabel, modeChipClass, modeChipState, chipBackground, chipTx, switchOptions } from '../lib/dashboard';
  import { chipSwitch, slotUi } from '../lib/slotactions.svelte';
  import { openModeSettings } from '../lib/modesettings.svelte';
  import AddMode from './AddMode.svelte';
  import ModeEditor from './ModeEditor.svelte';
  import SettingsIcon from '@lucide/svelte/icons/settings';
  import Pencil from '@lucide/svelte/icons/pencil';

  const node = $derived(app.node);
  const split = $derived(isSplit(node));
  const cur = $derived(split ? modeOnSlot(node, 1) : (node?.active ?? ''));
  const other = $derived(split ? modeOnSlot(node, 2) : '');
  const lines = $derived(switchOptions(app.modes, added.names, cur, other, settings.modeOrder).lines);
  const isRunning = (name: string) => (split ? hostSlot(node, name) > 0 : node?.active === name);

  let editOpen = $state(false);
  // Phones: an even grid (3 columns), names are cut with an ellipsis; from the sm breakpoint up the chips keep their natural width in a wrapping row.
  const cell = 'max-sm:min-w-0 max-sm:justify-center max-sm:px-1.5 max-sm:text-xs';
</script>

{#if lines.length}
  <div class="grid grid-cols-3 gap-1.5 sm:flex sm:flex-wrap" role="group" aria-label="Modes" data-testid="mode-chips-wrap">
    <div class="contents" data-testid="mode-chips">
      {#each lines as { m } (m.name)}
        {@const slot = split ? hostSlot(node, m.name) : 0}
        {@const running = isRunning(m.name)}
        {@const c = modeChipState(m, split, node)}
        {@const title = modeTitle(m.name, app.modes)}
        {@const label = chipLabel(title, m, { running, slot, node })}
        {@const bg = chipBackground(m, running, node)}
        {@const tx = chipTx(m, running, split, node, app.nowcalling)}
        {@const idle = !tx && bg !== 'talking' && c.tone !== 'err' && chipIdle(m, { running, split, node, bm: bmShared.st, tgif: tgifShared.st })}
        {#if chipAction(m, { split, running }).kind === 'setup'}
          <button type="button" class="{modeChipClass(false)} {cell}" aria-label={label} data-testid="mode-chip" data-mode={m.name} onclick={() => openModeSettings(m.name)}>
            <SettingsIcon size={13} class="shrink-0 text-muted" aria-hidden="true" /><span class="flex min-w-0 flex-col leading-tight"><span class="truncate">{title}</span><span class="text-[10px] font-normal text-muted" data-testid="chip-setup">{SETUP_TEXT}</span></span>
          </button>
        {:else}
          <button type="button" class="{modeChipClass(running)} {cell}" disabled={!!slotUi.busy} aria-pressed={running} aria-current={running ? 'true' : undefined} aria-label={label} title={bg ? label : undefined} data-bg={bg || undefined} data-testid="mode-chip" data-mode={m.name} onclick={() => chipSwitch(m.name)}>
            <span class="size-2 shrink-0 rounded-full {tx || (bg === 'talking' && c.tone !== 'err') ? BG_TALK_DOT : idle ? IDLE_DOT : bg && c.tone !== 'err' ? BG_DOT : MODE_DOT[c.tone]}" data-testid={bg ? 'mode-chip-bg' : undefined} data-talking={tx || bg === 'talking' || undefined} aria-hidden="true"></span><span class="truncate">{title}</span>{#if running && split}<span class="shrink-0 text-xs font-normal">· TS{slot}</span>{/if}
          </button>
        {/if}
      {/each}
    </div>
    <button type="button" class="flex min-h-11 items-center justify-center gap-1.5 whitespace-nowrap rounded px-3 text-xs font-semibold text-accent ring-1 ring-inset ring-accent/50 hover:bg-accent/10 sm:ml-auto sm:text-sm" aria-haspopup="dialog" data-testid="modes-edit" onclick={() => (editOpen = true)}>
      <Pencil size={16} aria-hidden="true" />Edit modes
    </button>
  </div>
{:else if app.modes.length}
  <div class="flex flex-wrap items-center gap-x-3 gap-y-1.5" data-testid="mode-chips-wrap">
    <p class="text-sm text-muted" data-testid="modes-empty">No modes yet. Add one to get started.</p>
    <AddMode primary />
  </div>
{/if}

<ModeEditor bind:open={editOpen} {lines} {split} {node} {isRunning} />
