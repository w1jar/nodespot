<script lang="ts">
  // One component of a settings page. The shell keeps it alive, hidden, while it holds changes that are not saved.
  import { setUnit } from '../../lib/settingsdirty.svelte';
  import type { SettingsUnit } from './sections';

  let { unit, part }: {
    unit: SettingsUnit;
    /** The open page's id, or '' while the unit is hidden. */
    part: string;
  } = $props();
  // svelte-ignore state_referenced_locally
  setUnit(unit.key);
  // svelte-ignore state_referenced_locally
  const loading = unit.load();
</script>

<div class="space-y-4" hidden={!part}>
  {#if unit.title}<h3 class="text-base font-semibold">{unit.title}</h3>{/if}
  {#await loading then m}<m.default {part} />{:catch}<p class="text-sm text-danger">Could not load this page. Reload the page.</p>{/await}
</div>
