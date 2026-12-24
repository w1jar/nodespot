<script lang="ts">
  // One on/off setting: the name, the reason it is off (warn) and the help on the left, the switch on the right.
  import type { Snippet } from 'svelte';

  let { label, checked, disabled = false, note = '', help = '', testid, onchange, children }: {
    label: string; checked: boolean; disabled?: boolean; note?: string; help?: string; testid?: string;
    onchange: (on: boolean, box: HTMLInputElement) => void; children?: Snippet;
  } = $props();
</script>

<div>
  <label class="set-switch"><input type="checkbox" role="switch" {checked} {disabled} onchange={(e) => onchange(e.currentTarget.checked, e.currentTarget)} data-testid={testid} /><span>{label}</span></label>
  <div class="space-y-1 pr-14">
    {#if note}<p class="text-xs text-warn" data-testid={testid ? `${testid}-note` : undefined}>{note}</p>{/if}
    {@render children?.()}
    {#if help}<p class="text-xs text-muted">{help}</p>{/if}
  </div>
</div>
