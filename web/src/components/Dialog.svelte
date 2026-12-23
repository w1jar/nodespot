<script lang="ts">
  import type { Snippet } from 'svelte';
  import { clickOutside } from '../lib/outsideclick';
  import X from '@lucide/svelte/icons/x';
  let { open = $bindable(false), title, children, footer, header, headerCenter = false, wide = false, xl = false, sheet = false, full = false, fullWidth = 'sm:max-w-[min(1100px,92vw)]', locked = false, onlockedkey, sub, testid }: {
    open: boolean; title: string; children: Snippet; footer?: Snippet; /** Extra content in the title row, before the close button. */ header?: Snippet;
    /** With `header`: put it in the middle of the title row (title left, close right) instead of before the close button. */ headerCenter?: boolean; wide?: boolean; xl?: boolean;
    /** A bottom sheet on a phone (full width, at the bottom, like the caller details sheet); a centered dialog from the sm breakpoint up. */ sheet?: boolean;
    /** With `sheet`: nearly the full height on a phone (the tuner), the body scrolls under a fixed head. */ full?: boolean;
    /** With `full`: the width class from the sm breakpoint up (default the main width). */ fullWidth?: string;
    /** Only the footer buttons close it: no Escape, no backdrop click, no close button (the QSO window). */ locked?: boolean;
    /** With `locked`: called when Escape is pressed (the QSO window asks to dismiss). */ onlockedkey?: () => void;
    /** A strip above the content that scrolls with it (the tuner's mode chips); the title row stays fixed. */ sub?: Snippet; testid?: string;
  } = $props();
  const uid = $props.id();
  let el: HTMLDialogElement | undefined = $state();
  $effect(() => {
    if (!el) return;
    if (open && !el.open) el.showModal();
    if (!open && el.open) el.close();
  });
</script>

<dialog bind:this={el} onclose={() => (open = false)} oncancel={(e) => { if (locked) e.preventDefault(); }}
  onkeydown={(e) => { if (locked && e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); if (!e.repeat) onlockedkey?.(); } }}
  onclick={(e) => { if (!locked && clickOutside(e, (t) => t === el)) open = false; }}
  aria-labelledby="dlg-title-{uid}" data-testid={testid}
  class="m-auto w-[calc(100%-1.5rem)] {full ? fullWidth : xl ? 'max-w-4xl' : wide ? 'max-w-2xl' : 'max-w-md'} rounded-xl border border-line bg-surface p-0 text-fg shadow-2xl backdrop:bg-black/60 {sheet ? 'max-sm:rounded-t-md max-sm:mb-0 max-sm:mt-auto max-sm:w-full max-sm:max-w-none max-sm:rounded-b-none max-sm:border-x-0 max-sm:border-b-0' : ''} {full ? 'overflow-hidden max-sm:h-[94dvh] sm:max-h-[90dvh]' : 'overflow-x-hidden'}">
  {#if open}
  <div class={full ? 'flex h-full max-h-[inherit] flex-col sm:max-h-[90dvh]' : ''}>
    <div class="{headerCenter && header ? 'grid grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)]' : 'flex'} items-center gap-2 border-b border-line px-4 {sheet ? 'py-2' : 'py-3'}">
      <h2 id="dlg-title-{uid}" class="min-w-0 {headerCenter && header ? '' : 'flex-1'} truncate text-base font-semibold">{title}</h2>
      {#if header}{@render header()}{/if}
      {#if !locked}<button class="btn btn-icon border-transparent {headerCenter && header ? 'justify-self-end' : ''} {sheet ? 'min-h-11 min-w-11' : 'btn-sm'}" aria-label="Close" onclick={() => (open = false)}><X size={sheet ? 18 : 16} /></button>{/if}
    </div>
    <div class="{full ? 'min-h-0 flex-1 overscroll-contain' : sheet ? 'max-h-[80dvh]' : 'max-h-[70dvh]'} overflow-y-auto overflow-x-hidden">
      {#if sub}<div class="border-b border-line">{@render sub()}</div>{/if}
      <div class="min-w-0 p-4">{@render children()}</div>
    </div>
    {#if footer}<div class="flex flex-wrap justify-end gap-2 border-t border-line px-4 py-3">{@render footer()}</div>{/if}
  </div>
  {/if}
</dialog>
