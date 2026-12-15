<script lang="ts">
  // The Now Calling strip: a full-width bar under the header. Talking (red) and idle with a last-heard call (normal colors) share one two-line layout: source line, main line, and the timer or the age on the right.
  // A call (or half) with a caller to look up is one button that opens the details sheet; otherwise the source line links to the mode's sheet on the Dashboard.
  // On a per-slot mode each half has its own link and caller. Plain display props only.
  import Clock from '@lucide/svelte/icons/clock';
  import { callerAria, hasCaller } from '../lib/nowcalling';
  import type { Caller } from '../lib/nowcalling';
  import { openCaller } from '../lib/callsheet.svelte';
  import HearButton from './HearButton.svelte';
  type Line = { source: string; main: string; secs: string; /** The clicked caller, as a getter that follows the call; absent: not clickable. */ caller?: () => Caller; href?: string };
  let { hear = [], mode, label, source = '', main = '', secs = '', idle = '', note = '', calls = [], halves = [], href = '', caller = undefined }: {
    mode: 'talking' | 'idle'; label: string;
    /** Talking: the source line ("AllStar", "DMR · TG 91"), the main line and the elapsed "mm:ss". Idle with a last-heard call: the source, main line and age (as `secs`); `idle` is the one-line text for no call. */
    source?: string; main?: string; secs?: string; idle?: string; /** Talking: a short note under the main line. */ note?: string;
    /** Talking, two calls at once (one per slot): both are shown side by side (stacked on a narrow screen) instead of source, main and secs. */
    calls?: Line[];
    /** A per-slot mode: two fixed halves, TS1 then TS2 (stacked rows on a narrow screen), whatever is talking; a half with no call is null. Mode and the other props are ignored. */
    halves?: { slot: number; call: Line | null; /** Idle half: the slot's last-heard call (`secs` is its age); null when none. */ last?: Line | null; /** The Dashboard sheet of this slot's mode; empty: not a link. */ href?: string; /** Split timeslots, a slot that runs no mode: shown instead of the idle text ("Nothing runs on TS2."). */ none?: string }[];
    /** The tiles that can be listened to: a Listen button at the start of each half, or of the single strip, replacing the dot (or the clock). */ hear?: number[];
    /** The Dashboard sheet of the call's mode; empty: not a link. */ href?: string;
    /** Talking, one call: its caller. */ caller?: () => Caller;
  } = $props();
  // The idle one-line strip is one link, unless it holds a button (a button inside a link is not allowed): then only the text links.
  const whole = $derived(mode === 'idle' && halves.length !== 2 && !!href && !hear.length && !main);
</script>

{#snippet src(text: string, to: string | undefined, cls: string)}
  {#if to}<a href={to} class="block truncate hover:underline focus-visible:underline {cls}">{text}</a>{:else}<span class="block truncate {cls}">{text}</span>{/if}
{/snippet}

{#snippet cell(source: string, main: string, secs: string, to: string | undefined, get: (() => Caller) | undefined, tx: boolean, note = '')}
  {@const hit = !!get && hasCaller(get())}
  {@const mc = tx ? 'text-[15px] font-bold leading-tight' : 'text-[15px] font-bold leading-tight text-fg'}
  {@const sc = `text-[11px] font-semibold uppercase tracking-wide ${tx ? 'opacity-90' : 'text-muted'}`}
  {@const tc = `min-w-12 shrink-0 whitespace-nowrap text-right text-sm font-semibold tabular-nums ${tx ? 'font-mono' : ''}`}
  {#if hit}
    <button type="button" class="nc-hit flex min-w-0 flex-1 items-center gap-2 self-stretch rounded px-2 text-left {tx ? 'hover:bg-white/10' : 'hover:bg-fg/5'}" aria-label={callerAria(get!())} onclick={() => openCaller(get!)}>
      <span class="min-w-0 flex-1"><span class="block truncate {sc}">{source}</span><span class="block truncate {mc}">{main}</span>{#if note}<span class="block truncate text-[11px] font-semibold opacity-90" data-testid="nc-note">{note}</span>{/if}</span>
      <span class={tc} data-testid={tx ? undefined : 'nc-last'}>{secs}</span>
    </button>
  {:else}
    <span class="flex min-w-0 flex-1 items-center gap-2 px-2">
      <span class="min-w-0 flex-1">{@render src(source, to, sc)}<span class="block truncate {mc}">{main}</span>{#if note}<span class="block truncate text-[11px] font-semibold opacity-90" data-testid="nc-note">{note}</span>{/if}</span>
      <span class={tc} data-testid={tx ? undefined : 'nc-last'}>{secs}</span>
    </span>
  {/if}
{/snippet}

<svelte:element this={whole ? 'a' : 'div'} href={whole ? href : undefined} role={whole ? undefined : 'status'} aria-label={label} data-testid="nc-strip"
  class="nc-strip block w-full text-left border-t {halves.length === 2 ? 'border-line bg-surface' : mode === 'talking' ? 'nc-tx border-transparent' : 'border-line bg-surface text-muted'} {whole ? 'hover:text-fg' : ''}">
  {#if halves.length === 2}
  <span class="mx-auto grid h-[112px] max-w-[1100px] px-3 sm:px-4 grid-cols-[minmax(0,1fr)] grid-rows-2 sm:h-[64px] sm:grid-cols-[repeat(2,minmax(0,1fr))] sm:grid-rows-1" data-testid="nc-halves">
    {#each halves as h (h.slot)}
      {#if h.call}
      <span class="nc-tx flex min-w-0 items-center gap-2 px-2" data-testid="nc-half" data-slot={h.slot} data-live="true">
        {#if hear.includes(h.slot)}<span class="-ml-1.5 -mr-1.5 flex shrink-0"><HearButton slot={h.slot} /></span>{:else}<span class="nc-dot shrink-0" aria-hidden="true"></span>{/if}
        {@render cell(h.call.source, h.call.main, h.call.secs, h.href, h.call.caller, true)}
      </span>
      {:else if h.last}
      <span class="flex min-w-0 items-center gap-2 px-2" data-testid="nc-half" data-slot={h.slot}>
        {#if hear.includes(h.slot)}<span class="-ml-1.5 -mr-1.5 flex shrink-0"><HearButton slot={h.slot} /></span>{:else}<span class="w-2.5 shrink-0" aria-hidden="true"></span>{/if}
        {@render cell(h.last.source, h.last.main, h.last.secs, h.href, h.last.caller, false)}
      </span>
      {:else}
      <span class="flex min-w-0 items-center gap-2 px-2" data-testid="nc-half" data-slot={h.slot}>
        {#if hear.includes(h.slot)}<span class="-ml-1.5 -mr-1.5 flex shrink-0"><HearButton slot={h.slot} /></span>{/if}
        <svelte:element this={h.href ? 'a' : 'span'} href={h.href || undefined} class="min-w-0 flex-1 {h.href ? 'text-muted hover:text-fg' : 'text-muted'}">
          <span class="block truncate text-[11px] font-semibold uppercase tracking-wide">TS{h.slot}</span>
          <span class="block truncate text-[15px] leading-tight">{h.none || 'Nobody is talking'}</span>
        </svelte:element>
        <span class="min-w-12 shrink-0"></span>
      </span>
      {/if}
    {/each}
  </span>
  {:else}
  <span class="mx-auto flex max-w-[1100px] items-center gap-3 px-3 sm:px-4 {calls.length > 1 ? 'min-h-[104px] sm:min-h-[64px]' : note ? 'min-h-[64px]' : 'h-[52px]'} {mode === 'talking' || main ? 'py-1.5' : ''}">
    {#if mode === 'talking'}
      {#if hear.length}<span class="-ml-2 -mr-2.5 flex shrink-0"><HearButton slot={hear[0]} /></span>{:else}<span class="nc-dot shrink-0" aria-hidden="true"></span>{/if}
      {#if calls.length > 1}
        <span class="flex min-w-0 flex-1 flex-col gap-1 sm:flex-row sm:gap-4" data-testid="nc-calls">
          {#each calls as c, i (i)}
            <span class="flex min-w-0 flex-1 items-center" data-testid="nc-call">{@render cell(c.source, c.main, c.secs, c.href ?? href, c.caller, true)}</span>
          {/each}
        </span>
      {:else}
      {@render cell(`Now calling · ${source}`, main, secs, href, caller, true, note)}
      {/if}
    {:else if main}
      {#if hear.length}<span class="-ml-2 -mr-2.5 flex shrink-0"><HearButton slot={hear[0]} /></span>{:else}<span class="w-2.5 shrink-0" aria-hidden="true"></span>{/if}
      {@render cell(`Last heard · ${source}`, main, secs, href, caller, false)}
    {:else}
      {#if hear.length}<span class="-ml-2 -mr-2.5 flex shrink-0"><HearButton slot={hear[0]} /></span>{:else}<Clock size={15} class="shrink-0" aria-hidden="true" />{/if}
      {#if href && hear.length}<a href={href} class="min-w-0 flex-1 truncate text-[13px] hover:text-fg hover:underline">{idle}</a>{:else}<span class="min-w-0 flex-1 truncate text-[13px]">{idle}</span>{/if}
    {/if}
  </span>
  {/if}
</svelte:element>

<style>
  .nc-tx { background: var(--row-tx); color: var(--row-fg); }
  .nc-strip a:focus-visible, .nc-hit:focus-visible { outline: 1.5px solid currentColor; outline-offset: 2px; }
  .nc-strip:focus-visible { outline: 1.5px solid var(--accent); outline-offset: -3px; }
  .nc-tx:focus-visible, .nc-tx .nc-hit:focus-visible { outline-color: #fff; }
  .nc-tx :global([data-testid='bar-hear']) { color: var(--row-fg); outline-color: currentColor; }
  .nc-dot { width: 10px; height: 10px; border-radius: 9999px; background: #fff; }
  @media (prefers-reduced-motion: no-preference) {
    .nc-dot { animation: nc-pulse 1.4s ease-in-out infinite; }
  }
  @keyframes nc-pulse { 0%, 100% { opacity: 1; transform: scale(1); } 50% { opacity: .45; transform: scale(.7); } }
</style>
