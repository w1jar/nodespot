<script lang="ts">
  // A caller's name as a real button that opens the details sheet. Not a button (plain text) when there is nothing to look up.
  import type { Snippet } from 'svelte';
  import { callerAria, hasCaller } from '../lib/nowcalling';
  import type { Caller } from '../lib/nowcalling';
  import { openCaller } from '../lib/callsheet.svelte';
  let { get, class: cls = '', children }: { get: () => Caller; class?: string; children: Snippet } = $props();
  const c = $derived(get());
</script>

{#if hasCaller(c)}
  <button type="button" class="inline rounded text-left underline decoration-dotted underline-offset-2 hover:bg-surface-2 focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-current {cls}" aria-label={callerAria(c)} onclick={() => openCaller(get)}>{@render children()}</button>
{:else}{@render children()}{/if}
