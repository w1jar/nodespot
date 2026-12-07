<script lang="ts">
  // Split: which slot gets the mode that was tapped (a mode not running on a slot). Picking replaces that slot's mode; the other slot keeps running.
  import { app } from '../lib/store.svelte';
  import { slotOptionText, slotPickTitle, type SlotOption, type SlotNumber } from '../lib/hatsplit';
  import { modeTitle } from '../lib/modes';
  import Dialog from './Dialog.svelte';

  let { open = $bindable(false), mode, options, onpick }: { open: boolean; mode: string; options: SlotOption[]; onpick: (slot: SlotNumber) => void } = $props();
  const title = (m: string) => modeTitle(m, app.modes);
</script>
<Dialog bind:open title="{slotPickTitle(title(mode))}:">
  <div class="space-y-2" data-testid="slot-pick">
    {#each options as o (o.slot)}
      <button type="button" class="btn w-full justify-start" data-slot={o.slot} onclick={() => { open = false; onpick(o.slot); }}>{slotOptionText(o, title)}</button>
    {/each}
  </div>
  {#snippet footer()}
    <button class="btn" onclick={() => (open = false)}>Cancel</button>
  {/snippet}
</Dialog>
