<script lang="ts">
  // The mode chips of the Dashboard's station row (desktop, from lg; the row wraps them and the schedule): one chip per visible mode as in the tuner's head. A tap switches the radio to that mode at once and
  // reconnects its last target (Split: asks which timeslot first, in the slot picker SlotCards shows). A mode that runs already does nothing; one that is not set up links to its settings.
  import { app } from '../lib/store.svelte';
  import { settings } from '../lib/settings.svelte';
  import { modeTitle } from '../lib/modes';
  import { hostSlot, isSplit, modeOnSlot } from '../lib/hatsplit';
  import { MODE_DOT, chipAction, chipLabel, modeChipClass, modeChipState, switchOptions } from '../lib/dashboard';
  import { chipSwitch, slotUi } from '../lib/slotactions.svelte';

  const node = $derived(app.node);
  const split = $derived(isSplit(node));
  const lines = $derived(switchOptions(app.modes, settings.hiddenModes, split ? modeOnSlot(node, 1) : (node?.active ?? ''), split ? modeOnSlot(node, 2) : '').lines);
</script>

{#if lines.length}
  <div class="hidden lg:contents" role="group" aria-label="Modes" data-testid="mode-chips">
    {#each lines as { m } (m.name)}
      {@const slot = split ? hostSlot(node, m.name) : 0}
      {@const running = split ? slot > 0 : node?.active === m.name}
      {@const c = modeChipState(m, split, node)}
      {@const title = modeTitle(m.name, app.modes)}
      {@const label = chipLabel(title, m, { running, slot })}
      {#if chipAction(m, { split, running }).kind === 'setup'}
        <a class={modeChipClass(false)} href={'#/connections?mode=' + encodeURIComponent(m.name)} aria-label={label} data-testid="mode-chip" data-mode={m.name}>
          <span class="size-2 shrink-0 rounded-full {MODE_DOT[c.tone]}" aria-hidden="true"></span>{title}
        </a>
      {:else}
        <button type="button" class={modeChipClass(running)} disabled={!!slotUi.busy} aria-pressed={running} aria-current={running ? 'true' : undefined} aria-label={label} data-testid="mode-chip" data-mode={m.name} onclick={() => chipSwitch(m.name)}>
          <span class="size-2 shrink-0 rounded-full {MODE_DOT[c.tone]}" aria-hidden="true"></span>{title}{#if running && split}<span class="text-xs font-normal">· TS{slot}</span>{/if}
        </button>
      {/if}
    {/each}
  </div>
{/if}
