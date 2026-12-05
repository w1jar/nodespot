<script lang="ts">
  // One on/off setting on the Audio tab, the same for a sound chip and a hat (the leveler, its memory, the AGC): a switch with its label,
  // then the reason it is off (warn) and the help (muted).
  import type { Snippet } from 'svelte';

  let { label, checked, disabled = false, note = '', help = '', testid, onchange, children }: {
    label: string; checked: boolean; disabled?: boolean; note?: string; help?: string; testid?: string;
    onchange: (on: boolean, box: HTMLInputElement) => void; children?: Snippet;
  } = $props();
</script>

<div class="space-y-1">
  <label class="flex cursor-pointer items-center gap-2 text-sm"><input type="checkbox" role="switch" class="size-4 accent-[var(--accent)]" {checked} {disabled} onchange={(e) => onchange(e.currentTarget.checked, e.currentTarget)} data-testid={testid} />{label}</label>
  {#if note}<p class="text-xs text-warn" data-testid={testid ? `${testid}-note` : undefined}>{note}</p>{/if}
  {@render children?.()}
  {#if help}<p class="text-xs text-muted">{help}</p>{/if}
</div>
