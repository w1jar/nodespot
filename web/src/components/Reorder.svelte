<script lang="ts" generics="T">
  // A list that can be put in a new order: each item has a drag handle (mouse or touch, Pointer Events) and the handle also moves it with the
  // arrow keys. One component for the favorites of a mode (a column) and the Pinned row (a grid on a phone, a wrapping row on a computer): the
  // drop place comes from the measured boxes of the items (lib/reorder.ts), not from the vertical order. While dragging, the item is lifted and
  // follows the pointer, the others slide aside and a dashed placeholder marks the place it will take. `items` is bound: it holds the new order
  // after each move (the parent saves it, or drops it on Cancel). Only the handle has touch-action: none, so the page still scrolls elsewhere.
  import { tick } from 'svelte';
  import type { Snippet } from 'svelte';
  import GripVertical from '@lucide/svelte/icons/grip-vertical';
  import { keyTarget, moveAnnouncement, moveItem, shifts, targetIndex, type Box } from '../lib/reorder';

  let { items = $bindable(), itemKey, name, label, containerClass = '', cellClass = '', children }: {
    items: T[];
    /** A stable key of an item (its id). */
    itemKey: (t: T) => string | number;
    /** What a screen reader calls an item. */
    name: (t: T) => string;
    /** The accessible name of the list. */
    label: string;
    containerClass?: string;
    cellClass?: string;
    /** The content of an item, beside its handle. */
    children: Snippet<[T]>;
  } = $props();

  interface Drag { key: string | number; from: number; to: number; dx: number; dy: number; boxes: Box[]; sx: number; sy: number; scroll: number }
  let drag = $state<Drag | null>(null);
  let announce = $state('');
  let box: HTMLElement | undefined = $state();

  function measure(): Box[] {
    const cells = [...(box?.querySelectorAll<HTMLElement>(':scope > [data-reorder-cell]') ?? [])];
    return cells.map((c) => ({ x: c.offsetLeft, y: c.offsetTop, w: c.offsetWidth, h: c.offsetHeight }));
  }
  function say(i: number, list: T[]) { announce = moveAnnouncement(name(list[i]), i, list.length); }

  function down(e: PointerEvent, i: number) {
    if (drag || (e.pointerType === 'mouse' && e.button !== 0)) return;
    const boxes = measure();
    if (boxes.length !== items.length) return;
    e.preventDefault(); // no text selection or image drag while dragging with the mouse
    (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
    drag = { key: itemKey(items[i]), from: i, to: i, dx: 0, dy: 0, boxes, sx: e.clientX, sy: e.clientY, scroll: window.scrollY };
    announce = `Picked up ${name(items[i])}`;
  }
  function move(e: PointerEvent) {
    const d = drag;
    if (!d || !box) return;
    const r = box.getBoundingClientRect();
    const p = { x: e.clientX - r.left - box.clientLeft, y: e.clientY - r.top - box.clientTop };
    const to = targetIndex(p, d.boxes);
    drag = { ...d, to: to < 0 ? d.from : to, dx: e.clientX - d.sx, dy: e.clientY - d.sy + (window.scrollY - d.scroll) };
    // Near the top or bottom edge of the window the page scrolls on while the pointer moves.
    if (e.clientY < 60) window.scrollBy(0, -14);
    else if (e.clientY > window.innerHeight - 60) window.scrollBy(0, 14);
  }
  function up(e: PointerEvent) {
    const d = drag;
    if (!d) return;
    drag = null;
    const el = e.currentTarget as HTMLElement;
    if (el.hasPointerCapture(e.pointerId)) el.releasePointerCapture(e.pointerId);
    if (d.to !== d.from) {
      items = moveItem(items, d.from, d.to);
      say(d.to, items);
    } else announce = `${name(items[d.from])} dropped, position ${d.from + 1} of ${items.length}`;
  }
  function cancel() { if (drag) { announce = 'Move cancelled'; drag = null; } }

  async function key(e: KeyboardEvent, i: number) {
    if (e.key === 'Escape' && drag) { e.preventDefault(); cancel(); return; }
    const j = keyTarget(e.key, i, items.length);
    if (!e.key.startsWith('Arrow')) return;
    e.preventDefault();
    if (j === null || drag) return;
    const k = itemKey(items[i]);
    items = moveItem(items, i, j);
    say(j, items);
    await tick();
    box?.querySelector<HTMLElement>(`[data-reorder-key="${CSS.escape(String(k))}"] [data-reorder-handle]`)?.focus();
  }

  const sh = $derived(drag ? shifts(drag.boxes, drag.from, drag.to) : []);
  function style(i: number): string {
    if (!drag) return '';
    if (i === drag.from) return `transform: translate(${drag.dx}px, ${drag.dy}px) scale(1.03); transition: none;`;
    const s = sh[i];
    return s && (s.dx || s.dy) ? `transform: translate(${s.dx}px, ${s.dy}px); transition: transform 150ms ease;` : 'transition: transform 150ms ease;';
  }
</script>

<div bind:this={box} class="relative {containerClass}" role="list" aria-label={label} data-testid="reorder-list">
  {#each items as it, i (itemKey(it))}
    <div role="listitem" data-reorder-cell data-reorder-key={itemKey(it)} class="flex select-none items-stretch {cellClass} {drag?.from === i ? 'relative z-20 bg-surface shadow-lg ring-2 ring-accent' : ''}" style={style(i)}>
      <button type="button" data-reorder-handle data-testid="reorder-handle" class="flex min-h-10 w-9 shrink-0 cursor-grab touch-none items-center justify-center rounded text-muted hover:text-fg focus-visible:ring-2 focus-visible:ring-accent {drag?.from === i ? 'cursor-grabbing' : ''}"
        aria-label="Move {name(it)}, position {i + 1} of {items.length}. Drag, or use the arrow keys." title="Drag to move"
        onpointerdown={(e) => down(e, i)} onpointermove={move} onpointerup={up} onpointercancel={cancel} onlostpointercapture={cancel} onkeydown={(e) => key(e, i)}>
        <GripVertical size={16} aria-hidden="true" />
      </button>
      <div class="flex min-w-0 flex-1 items-center">{@render children(it)}</div>
    </div>
  {/each}
  {#if drag}
    {@const b = drag.boxes[drag.to]}
    <div class="pointer-events-none absolute rounded border-2 border-dashed border-accent/60 bg-accent/5" style="left: {b.x}px; top: {b.y}px; width: {b.w}px; height: {b.h}px;" data-testid="reorder-placeholder" aria-hidden="true"></div>
  {/if}
</div>
<div class="sr-only" role="status" aria-live="polite" aria-atomic="true">{announce}</div>
