<script lang="ts">
  // The caller in a Dashboard tile, laid out as the map's Now calling card: the flag beside the callsign and the line under it, the time at the right.
  // The row keeps its height and its places whatever is known about the caller, so nothing moves when a name is found or Listen is turned on.
  import type { Snippet } from 'svelte';
  import type { Caller } from '../lib/nowcalling';
  import CallerButton from './CallerButton.svelte';
  import Flag from './Flag.svelte';
  let { call, get, cc = '', country = '', name = '', place = '', full = '', time = '', live = false, badge, badged = false, line, heard, testid, callTestid, timeTestid }: {
    call: string; /** opens the details sheet */ get?: () => Caller; cc?: string; country?: string; name?: string; place?: string; /** the whole place, on hover */ full?: string;
    time?: string; live?: boolean; /** the past QSOs, after the callsign */ badge?: Snippet; badged?: boolean; /** in place of name and place */ line?: Snippet; /** the mark of the tile Listen plays */ heard?: Snippet;
    testid?: string; callTestid?: string; timeTestid?: string;
  } = $props();
</script>

{#snippet sign()}<span class="font-mono">{call}</span>{/snippet}
<div class="tc" class:live class:flagged={cc} style="--n: {call.length + (badged ? 2.8 : 0)}; --tn: {Math.max(5, time.length)}" data-testid={testid}>
  <div class="flag">{#if cc}<Flag {cc} {country} size="var(--f)" />{/if}</div>
  <p class="sign" data-testid={callTestid}>{#if get}<CallerButton {get}>{@render sign()}</CallerButton>{:else}{@render sign()}{/if}{@render badge?.()}</p>
  {#if time}<div class="time" data-testid={timeTestid}>{time}</div>{/if}
  <div class="who"><div class="text">{#if line}{@render line()}{:else}{#if name}<b>{name}</b>{#if place}<span class="mx-[0.35em]" aria-hidden="true">·</span>{/if}{/if}{#if place}<span title={full || place}>{place}</span>{/if}{/if}</div>{@render heard?.()}</div>
</div>

<style>
  /* The callsign's capitals start just under the top of the flag, and the baseline of the line under it is as far above the bottom (--in), so the tails do not
     hang below the flag (text-box, else a line one cap high). Without a flag its box stays, with no width. The text clips only sideways, so tails and the button's highlight show. */
  .tc { --f: min(52px, 15cqw); --in: calc(var(--f) * 0.06); container-type: inline-size; flex: 1 1 0; min-width: 0; display: grid; grid-template: auto 1fr / auto minmax(0, 1fr) auto; }
  .tc > :global(*) { min-width: 0; }
  .tc:not(.live) { color: var(--muted); }
  .flag { grid-area: 1 / 1 / span 2; height: var(--f); }
  .flagged .flag { width: calc(var(--f) * 4 / 3); margin-right: 12px; }
  /* A long callsign (--n characters) gets smaller, to fit between the flag and the time. The padding is room for the caller button's highlight. */
  .sign { --room: calc(100cqw - 90px); grid-area: 1 / 2; align-self: start; font: 700 min(1.875rem, calc(var(--room) / 0.61 / var(--n)))/1cap var(--font-mono); padding: 0 0.25em; margin: var(--in) -0.25em 0; }
  .flagged .sign { --room: calc(100cqw - var(--f) * 4 / 3 - 90px); }
  .live .sign { --room: calc(100cqw - 24px - var(--tn) * 0.61 * 1.125rem); }
  .live.flagged .sign { --room: calc(100cqw - var(--f) * 4 / 3 - 24px - var(--tn) * 0.61 * 1.125rem); }
  .time { grid-area: 1 / 3; align-self: start; margin-top: var(--in); font-size: 0.9375rem; line-height: 1cap; color: var(--muted); font-variant-numeric: tabular-nums; white-space: nowrap; }
  .live .time { font: 500 1.125rem/1cap var(--font-mono); }
  .who { grid-area: 2 / 2 / auto / -1; align-self: end; margin-bottom: var(--in); display: flex; align-items: center; gap: 0.5rem; font-size: 1rem; line-height: 1cap; }
  .who :global([data-testid=slot-heard]) { margin-block: -0.5rem; }
  .who .text { flex: 1; min-width: 0; }
  .who b { font-weight: 600; }
  .sign, .text { white-space: nowrap; overflow-x: clip; text-overflow: ellipsis; }
  @supports (text-box: trim-both cap alphabetic) { .sign, .time, .live .time, .text { line-height: 1.2; text-box: trim-both cap alphabetic; } }
</style>
