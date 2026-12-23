<script lang="ts">
  import type { Snippet } from 'svelte';
  import { clickOutside } from '../lib/outsideclick';
  /** Small popup menu. `items` receives a close() callback. */
  let { label, trigger, items, disabled = false, btnClass = 'rowbtn', align = 'right', testid }: {
    label: string; trigger: Snippet; items: Snippet<[() => void]>; disabled?: boolean; btnClass?: string; align?: 'left' | 'right' | 'auto'; testid?: string;
  } = $props();
  let open = $state(false);
  // 'auto': opens to the right of the button unless that would run off the screen (a chip at the end of a wrapped row).
  let side = $state<'left' | 'right'>('right');
  // The menu is fixed to the screen at the button's place (a scrolling list or dialog around it cannot clip it) and opens upward when there is more room above than below.
  let pos = $state({ top: 0, bottom: 0, left: 0, right: 0, up: false });
  let menu: HTMLElement | undefined = $state();
  function toggle() {
    if (!open && root) {
      const r = root.getBoundingClientRect();
      if (align === 'auto') side = r.left + 240 <= window.innerWidth ? 'left' : 'right';
      pos = { top: r.bottom + 4, bottom: window.innerHeight - r.top + 4, left: r.left, right: window.innerWidth - r.right, up: false };
    }
    open = !open;
  }
  // Once drawn, flip up when the menu would run off the bottom and there is more room above.
  $effect(() => {
    if (!open || !menu) return;
    const below = window.innerHeight - pos.top - 8, above = window.innerHeight - pos.bottom - 8;
    pos.up = menu.scrollHeight > below && above > below;
  });
  const at = $derived(align === 'auto' ? side : align);
  let root: HTMLElement | undefined = $state();
  const close = () => (open = false);
</script>

<svelte:window onclick={(e) => { if (open && clickOutside(e, (t) => !!root && !root.contains(t))) open = false; }} onkeydown={(e) => { if (open && e.key === 'Escape') open = false; }} onresize={close} />
<svelte:document onscrollcapture={(e) => { if (open && menu && !menu.contains(e.target as Node)) open = false; }} />

<span class="relative inline-flex" bind:this={root}>
  <button type="button" class={btnClass} {disabled} aria-haspopup="menu" aria-expanded={open} aria-label={label} title={label} data-testid={testid} onclick={toggle}>{@render trigger()}</button>
  {#if open}
    <div role="menu" bind:this={menu} class="fixed z-50 w-max min-w-48 max-w-[min(22rem,calc(100vw-2rem))] overflow-y-auto rounded border border-line bg-surface p-1 text-left text-fg shadow-md"
      style="{pos.up ? `bottom:${pos.bottom}px;max-height:${window.innerHeight - pos.bottom - 8}px` : `top:${pos.top}px;max-height:${window.innerHeight - pos.top - 8}px`};{at === 'right' ? `right:${pos.right}px` : `left:${pos.left}px`}">
      {@render items(close)}
    </div>
  {/if}
</span>
