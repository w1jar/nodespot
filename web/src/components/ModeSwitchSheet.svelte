<script lang="ts">
  // The mode switch sheet of a Dashboard card (its "TS1 BrandMeister ▾" header): every mode as on the Connections page's mode row (status dot,
  // chip text, badges), Add connection, and Stop. Split timeslots: picking runs the mode on this card's slot, the other slot keeps running.
  // Otherwise picking makes it the node's mode. A mode that is not set up opens its settings on the Connections page.
  import { app } from '../lib/store.svelte';
  import { navigate } from '../lib/router.svelte';
  import { settings } from '../lib/settings.svelte';
  import { modeTitle } from '../lib/modes';
  import { modeOnSlot, tsName } from '../lib/hatsplit';
  import { switchOptions, connectionHref } from '../lib/dashboard';
  import { slotUi, switchMode } from '../lib/slotactions.svelte';
  import Dialog from './Dialog.svelte';
  import ModeButton from './ModeButton.svelte';
  import AddConnection from './AddConnection.svelte';
  import Power from '@lucide/svelte/icons/power';

  let { open = $bindable(false), slot = 0, current = '' }: { open: boolean; /** Split timeslots: the card's slot; 0 otherwise. */ slot?: 0 | 1 | 2; current?: string } = $props();
  const other = $derived(slot ? modeOnSlot(app.node, slot === 1 ? 2 : 1) : '');
  const opts = $derived(switchOptions(app.modes, settings.hiddenModes, current, other));
  const title = $derived(slot ? `Mode on ${tsName(slot)}` : 'Mode');

  async function pick(name: string) {
    const m = app.modes.find((x) => x.name === name);
    if (m && !m.configured) { open = false; navigate(`/connections?mode=${encodeURIComponent(name)}`); return; }
    if (name === current) { open = false; return; }
    if (await switchMode(slot, name)) open = false;
  }
  async function stop() { if (await switchMode(slot, '')) open = false; }
</script>

<Dialog bind:open {title} sheet testid="mode-switch-sheet">
  <div class="space-y-2" role="group" aria-label="Choose a mode">
    {#each opts.lines as o (o.m.name)}
      <ModeButton m={o.m} wide pressed={o.current} disabled={!!slotUi.busy || o.other} note={o.other ? "· in use" : o.current ? '· current' : ''} testid="switch-mode" onclick={() => pick(o.m.name)} />
    {/each}
    <div class="flex flex-wrap items-center gap-2 pt-1">
      <AddConnection onadded={(id) => { open = false; navigate(`/connections?mode=${encodeURIComponent(id)}`); }} />
      {#if opts.hidden}<a class="text-xs text-muted underline hover:no-underline" href="#/connections" data-testid="switch-hidden" onclick={() => (open = false)}>{opts.hidden} hidden {opts.hidden === 1 ? 'mode' : 'modes'}</a>{/if}
    </div>
  </div>
  {#snippet footer()}
    {#if current}<button type="button" class="btn btn-bad-outline mr-auto" disabled={!!slotUi.busy} data-testid="switch-stop" onclick={stop}><Power size={14} aria-hidden="true" />{slot ? `Stop ${tsName(slot)}` : `Stop ${modeTitle(current, app.modes)}`}</button>{/if}
    {#if current}<a class="btn" href={connectionHref(current)} onclick={() => (open = false)}>Settings</a>{/if}
    <button type="button" class="btn" onclick={() => (open = false)}>Close</button>
  {/snippet}
</Dialog>
