<script lang="ts">
  // One level slider on the Levels page, the same for a sound chip and a hat: the label with its value on the right, the range, the words
  // at its ends, then one line under it: the reason it is disabled or fixed (warn), else the help (muted). It saves when let go (onchange).
  import type { Snippet } from 'svelte';

  let {
    id, label, valueText, min, max, step = 1, value = $bindable(), disabled = false, ends, note = '', help = '', valuetext, testid, sliderTestid, oninput, onchange, children,
  }: {
    id: string; label: string; valueText: string; min: number; max: number; step?: number; value: number; disabled?: boolean;
    /** The words under the ends of the range (two or three). */
    ends: readonly string[];
    /** Why the slider is off or fixed: shown in place of the help. */
    note?: string; help?: string; valuetext?: string; testid?: string; sliderTestid?: string;
    oninput?: (v: number) => void; onchange?: (v: number) => void;
    /** Extra content under the help (a button). */
    children?: Snippet;
  } = $props();
</script>

<div class="space-y-1.5" data-testid={testid}>
  <div class="flex flex-wrap items-baseline justify-between gap-x-3">
    <label class="label !mb-0 !text-sm !text-fg" for={id}>{label}</label>
    <span class="text-xs text-muted tabular-nums" data-testid={testid ? `${testid}-value` : undefined}>{valueText}</span>
  </div>
  <input {id} class="w-full accent-[var(--accent)]" type="range" {min} {max} {step} bind:value {disabled} aria-valuetext={valuetext ?? valueText}
    oninput={(e) => oninput?.(+e.currentTarget.value)} onchange={(e) => onchange?.(+e.currentTarget.value)} data-testid={sliderTestid} />
  <div class="flex justify-between text-xs text-muted" aria-hidden="true">{#each ends as w (w)}<span>{w}</span>{/each}</div>
  {#if note}<p class="text-xs text-warn" role="status" data-testid={testid ? `${testid}-note` : undefined}>{note}</p>{/if}
  {#if help}<p class="text-xs text-muted">{help}</p>{/if}
  {@render children?.()}
</div>
