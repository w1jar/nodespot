<script lang="ts">
  // The Dashboard's tuner: the one place to change what a tile listens to. A full-height sheet on a phone, a dialog on a wider screen.
  // Head: the mode chips (★ Pinned, then every mode as on the Connections page; Split: the mode on the other slot is disabled), Add connection.
  // Picking a chip only browses that mode; the body (ModePanel) connects, which makes the mode active on the tile's slot, and the tuner closes.
  // ★ Pinned lists the pinned favorites of every mode as tiles: one tap switches the mode and connects.
  import { app } from '../lib/store.svelte';
  import { navigate } from '../lib/router.svelte';
  import { settings } from '../lib/settings.svelte';
  import { favoriteActive, modeChip, modeTitle, pinnedFavorites } from '../lib/modes';
  import { hostSlot, isSplit, modeOnSlot, tsName } from '../lib/hatsplit';
  import { connectionHref, switchOptions } from '../lib/dashboard';
  import { doTap, slotUi, tap } from '../lib/slotactions.svelte';
  import Dialog from './Dialog.svelte';
  import ModePanel from './ModePanel.svelte';
  import AddConnection from './AddConnection.svelte';
  import SettingsIcon from '@lucide/svelte/icons/settings';
  import Star from '@lucide/svelte/icons/star';
  import type { Favorite } from '../lib/types';

  let { open = $bindable(false), mode = '', slot = 0 }: {
    open: boolean; /** The mode the tuner opens on (the tile's); '' opens ★ Pinned, or the first mode. */ mode?: string;
    /** Split timeslots: the tile's slot (connects go there); Duplex: the timeslot it starts on; 0 otherwise. */ slot?: 0 | 1 | 2;
  } = $props();

  const PINS = '★';
  const split = $derived(isSplit(app.node));
  const hatSlot = $derived((split ? slot : 0) as 0 | 1 | 2);
  const current = $derived(split ? (slot ? modeOnSlot(app.node, slot) : '') : (app.node?.active ?? ''));
  const other = $derived(split && slot ? modeOnSlot(app.node, slot === 1 ? 2 : 1) : '');
  const opts = $derived(switchOptions(app.modes, settings.hiddenModes, current, other));
  const pins = $derived(pinnedFavorites(app.favorites));
  let browse = $state('');
  // Each opening starts on the tile's mode.
  $effect(() => { if (open) browse = mode || current || (pins.length ? PINS : (opts.lines.find((o) => !o.other)?.m.name ?? '')); });
  // The chosen chip is kept in view (BrandMeister may sit past the screen edge): when it is cut or hidden, the row scrolls to put it first, at
  // the row's padding, so no chip is left cut at the start. The row itself does not move when the chip is already in full view.
  let chips = $state<HTMLElement>();
  $effect(() => {
    void browse;
    if (!open || !chips) return;
    requestAnimationFrame(() => {
      const row = chips, el = row?.querySelector<HTMLElement>('[aria-selected="true"]');
      if (!row || !el) return;
      const rb = row.getBoundingClientRect(), eb = el.getBoundingClientRect();
      if (eb.left < rb.left + 12 || eb.right > rb.right - 24) row.scrollTo({ left: row.scrollLeft + eb.left - rb.left - 12 });
    });
  });
  const title = $derived(split && slot ? `Tune ${tsName(slot)}` : 'Tune');
  const DOT = { ok: 'bg-ok', err: 'bg-danger', warn: 'bg-warn', off: 'bg-muted/50', unset: 'bg-muted/25' } as const;

  const pinBlocked = (f: Favorite) => !!other && f.mode === other;
  async function pinTap(f: Favorite) {
    if (split && hatSlot) await doTap(f, hatSlot);
    else await tap(f);
    if (!slotUi.pickOpen) open = false;
  }
  const pinOn = (f: Favorite): boolean => {
    const n = app.node;
    if (!n) return false;
    if (!split) return favoriteActive(f, n.active, n.mode?.target);
    return hostSlot(n, f.mode) > 0 && favoriteActive(f, f.mode, app.modes.find((m) => m.name === f.mode)?.status?.target);
  };
</script>

<Dialog bind:open {title} sheet wide full testid="tuner">
  {#snippet header()}
    {#if browse && browse !== PINS}<a class="btn btn-icon min-h-11 min-w-11 border-transparent text-muted hover:text-fg" href={connectionHref(browse)} data-testid="tuner-settings" aria-label="{modeTitle(browse, app.modes)} settings" title="{modeTitle(browse, app.modes)} settings" onclick={() => (open = false)}><SettingsIcon size={18} aria-hidden="true" /></a>{/if}
  {/snippet}
  {#snippet sub()}
    <div bind:this={chips} class="strip-fade-both no-scrollbar flex snap-x scroll-px-3 gap-1.5 overflow-x-auto px-3 py-2" role="tablist" aria-label="Mode" data-testid="tuner-modes">
      {#if pins.length}
        <button type="button" role="tab" class="flex min-h-11 shrink-0 snap-start items-center gap-1.5 rounded-full px-3.5 text-sm font-semibold {browse === PINS ? 'bg-accent text-bg' : 'bg-surface-2 text-fg hover:bg-surface-2/70'}" aria-selected={browse === PINS} data-testid="tuner-mode" data-mode="pinned" onclick={() => (browse = PINS)}><Star size={14} class={browse === PINS ? 'fill-bg' : 'fill-accent text-accent'} aria-hidden="true" />Pinned</button>
      {/if}
      {#each opts.lines as o (o.m.name)}
        {@const c = split ? modeChip(o.m, o.m.active ? o.m.name : '', o.m.status?.state) : modeChip(o.m, app.node?.active ?? '', app.node?.mode?.state)}
        {@const sel = browse === o.m.name}
        <button type="button" role="tab" class="flex min-h-11 shrink-0 snap-start items-center gap-1.5 rounded-full px-3.5 text-sm font-semibold disabled:opacity-40 {sel ? 'bg-accent text-bg' : 'bg-surface-2 text-fg hover:bg-surface-2/70'}" aria-selected={sel} disabled={o.other} data-testid="tuner-mode" data-mode={o.m.name} data-current={o.current}
          title={o.other ? `${modeTitle(o.m.name, app.modes)} runs on the other timeslot` : ''} onclick={() => (browse = o.m.name)}>
          <span class="size-2 shrink-0 rounded-full {sel && c.tone !== 'ok' ? 'bg-bg/50' : DOT[c.tone]}" aria-hidden="true"></span>{modeTitle(o.m.name, app.modes)}{#if o.other}<span class="text-xs font-normal">· {tsName(slot === 1 ? 2 : 1)}</span>{/if}<span class="sr-only">{o.current ? ' (on this tile)' : ` (${c.text})`}</span>
        </button>
      {/each}
      <span class="w-4 shrink-0" aria-hidden="true"></span>
    </div>
  {/snippet}
  {#if browse === PINS}
    <section aria-label="Pinned favorites" data-testid="tuner-pins">
      <p class="mb-3 text-sm text-muted">Pinned favorites of every mode. A tap switches {split && slot ? tsName(slot) : 'the radio'} to that mode and connects.</p>
      <ul class="grid grid-cols-2 gap-2 sm:grid-cols-3">
        {#each pins as f (f.id)}
          {@const on = pinOn(f)}
          <li>
            <button type="button" class="flex min-h-[4.5rem] w-full flex-col justify-center rounded-xl px-3 py-2 text-left disabled:opacity-40 {on ? 'bg-accent/15 ring-1 ring-accent' : 'bg-surface-2 hover:bg-surface-2/60'}" disabled={!!slotUi.busy || pinBlocked(f)} aria-current={on ? 'true' : undefined} data-testid="tuner-pin"
              title={pinBlocked(f) ? `${modeTitle(f.mode, app.modes)} runs on the other timeslot` : `Connect ${modeTitle(f.mode, app.modes)} to ${f.target}`} onclick={() => pinTap(f)}>
              <span class="block truncate text-[15px] font-semibold {on ? 'text-accent' : ''}">{f.label || f.target}</span>
              <span class="mt-0.5 block truncate text-xs text-muted">{modeTitle(f.mode, app.modes)}{f.label && f.label !== f.target ? ` · ${f.target}` : ''}</span>
            </button>
          </li>
        {/each}
      </ul>
      <p class="mt-3 text-xs text-muted">Pin or unpin a favorite from its ⋯ menu in its mode.</p>
    </section>
  {:else if browse}
    {#key browse + slot}<ModePanel mode={browse} slot={slot} onconnected={() => (open = false)} />{/key}
  {:else}
    <p class="text-sm text-muted">No connection is set up yet.</p>
  {/if}
  <div class="mt-6 flex flex-wrap items-center gap-x-4 gap-y-2 border-t border-line/60 pt-3">
    <AddConnection onadded={(id) => { open = false; navigate(`/connections?mode=${encodeURIComponent(id)}`); }} />
    {#if opts.hidden}<a class="inline-flex min-h-11 items-center text-sm text-muted underline hover:no-underline" href="#/connections" data-testid="switch-hidden" onclick={() => (open = false)}>{opts.hidden} hidden {opts.hidden === 1 ? 'mode' : 'modes'}</a>{/if}
    <a class="ml-auto inline-flex min-h-11 items-center text-sm text-muted underline hover:no-underline" href="#/connections" onclick={() => (open = false)}>All connections</a>
  </div>
</Dialog>
