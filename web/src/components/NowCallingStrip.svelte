<script lang="ts">
  // The Now Calling strip: a full-width button under the header. Plain display props only.
  import ChevronRight from '@lucide/svelte/icons/chevron-right';
  import Clock from '@lucide/svelte/icons/clock';
  let { mode, label, source = '', main = '', secs = '', idle = '', note = '', calls = [], halves = [], onclick }: {
    mode: 'talking' | 'idle'; label: string;
    /** Talking: the source line ("AllStar", "DMR · TG 91"), the main line and the elapsed "mm:ss". Idle: the one-line text. */
    source?: string; main?: string; secs?: string; idle?: string; /** Talking: a short note under the main line. */ note?: string;
    /** Talking, two calls at once (one per slot): both are shown side by side (stacked on a narrow screen) instead of source, main and secs. */
    calls?: { source: string; main: string; secs: string }[];
    /** A per-slot mode: two fixed halves, TS1 then TS2 (stacked rows on a narrow screen), whatever is talking; a half with no call is null. Mode and the other props are ignored. */
    halves?: { slot: number; call: { source: string; main: string; secs: string } | null; /** Idle half: the slot's last-heard line ("Last: N0CALL · ..."); empty when none. */ last?: string }[]; onclick: () => void;
  } = $props();
</script>

<button type="button" {onclick} aria-label={label} aria-haspopup="dialog"
  class="nc-strip block w-full text-left border-t {halves.length === 2 ? 'border-line bg-surface' : mode === 'talking' ? 'nc-tx border-transparent' : 'border-line bg-surface text-muted hover:text-fg'}">
  {#if halves.length === 2}
  <span class="mx-auto grid h-[112px] max-w-[1100px] px-3 sm:px-4 grid-cols-[minmax(0,1fr)] grid-rows-2 sm:h-[64px] sm:grid-cols-[repeat(2,minmax(0,1fr))] sm:grid-rows-1" data-testid="nc-halves">
    {#each halves as h (h.slot)}
      <span class="flex min-w-0 items-center gap-2 px-3 sm:px-4 {h.call ? 'nc-tx' : 'text-muted'}" data-testid="nc-half" data-slot={h.slot} data-live={h.call ? 'true' : undefined}>
        {#if h.call}<span class="nc-dot shrink-0" aria-hidden="true"></span>{/if}
        <span class="min-w-0 flex-1">
          <span class="block truncate text-[11px] font-semibold uppercase tracking-wide {h.call ? 'opacity-90' : ''}">{h.call ? h.call.source : `TS${h.slot}`}</span>
          <span class="block truncate text-[15px] leading-tight {h.call ? 'font-bold' : ''}">{h.call ? h.call.main : h.last || 'Nobody is talking'}</span>
        </span>
        <span class="w-12 shrink-0 text-right font-mono text-sm font-semibold tabular-nums">{h.call ? h.call.secs : ''}</span>
      </span>
    {/each}
  </span>
  {:else}
  <span class="mx-auto flex max-w-[1100px] items-center gap-3 px-3 sm:px-4 {calls.length > 1 ? 'min-h-[104px] sm:min-h-[64px]' : note ? 'min-h-[64px]' : 'h-[52px]'} {mode === 'talking' ? 'py-1.5' : ''}">
    {#if mode === 'talking'}
      <span class="nc-dot shrink-0" aria-hidden="true"></span>
      {#if calls.length > 1}
        <span class="flex min-w-0 flex-1 flex-col gap-1 sm:flex-row sm:gap-4" data-testid="nc-calls">
          {#each calls as c, i (i)}
            <span class="flex min-w-0 flex-1 items-center gap-2" data-testid="nc-call">
              <span class="min-w-0 flex-1">
                <span class="block truncate text-[11px] font-semibold uppercase tracking-wide opacity-90">{c.source}</span>
                <span class="block truncate text-[15px] font-bold leading-tight">{c.main}</span>
              </span>
              <span class="shrink-0 font-mono text-sm font-semibold tabular-nums">{c.secs}</span>
            </span>
          {/each}
        </span>
      {:else}
      <span class="min-w-0 flex-1">
        <span class="block truncate text-[11px] font-semibold uppercase tracking-wide opacity-90">Now calling · {source}</span>
        <span class="block truncate text-[15px] font-bold leading-tight">{main}</span>
        {#if note}<span class="block truncate text-[11px] font-semibold opacity-90" data-testid="nc-note">{note}</span>{/if}
      </span>
      <span class="shrink-0 font-mono text-sm font-semibold tabular-nums">{secs}</span>
      {/if}
      <ChevronRight size={18} class="shrink-0" aria-hidden="true" />
    {:else}
      <Clock size={15} class="shrink-0" aria-hidden="true" />
      <span class="min-w-0 flex-1 truncate text-[13px]">{idle}</span>
      <ChevronRight size={16} class="shrink-0" aria-hidden="true" />
    {/if}
  </span>
  {/if}
</button>

<style>
  .nc-tx { background: var(--row-tx); color: var(--row-fg); }
  .nc-strip:focus-visible { outline: 2px solid var(--accent); outline-offset: -3px; }
  .nc-tx:focus-visible { outline-color: #fff; }
  .nc-dot { width: 10px; height: 10px; border-radius: 9999px; background: #fff; }
  @media (prefers-reduced-motion: no-preference) {
    .nc-dot { animation: nc-pulse 1.4s ease-in-out infinite; }
  }
  @keyframes nc-pulse { 0%, 100% { opacity: 1; transform: scale(1); } 50% { opacity: .45; transform: scale(.7); } }
</style>
