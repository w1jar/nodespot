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
  {#if cc}<div class="flag"><Flag {cc} {country} size="var(--f)" /></div>{/if}
  <p class="sign" data-testid={callTestid}>{#if get}<CallerButton {get}>{@render sign()}</CallerButton>{:else}{@render sign()}{/if}{@render badge?.()}</p>
  {#if time}<div class="time" data-testid={timeTestid}>{time}</div>{/if}
  <div class="who"><div class="min-w-0 flex-1 truncate">{#if line}{@render line()}{:else}{#if name}<b>{name}</b>{#if place}<span class="mx-[0.35em]" aria-hidden="true">·</span>{/if}{/if}{#if place}<span title={full || place}>{place}</span>{/if}{/if}</div>{@render heard?.()}</div>
</div>

<style>
  .tc { --f: min(52px, 15cqw); --time: 0px; container-type: inline-size; flex: 1 1 0; min-width: 0; display: grid; grid-template-columns: auto minmax(0, 1fr) auto; align-items: center; column-gap: 12px; }
  .tc > :global(*) { min-width: 0; }
  .tc:not(.live) { color: var(--muted); }
  .flag { grid-area: 1 / 1 / span 2; width: calc(var(--f) * 4 / 3); height: var(--f); }
  /* A long callsign (--n characters) gets smaller, to fit between the flag and the time. The padding is room for the caller button's highlight. */
  .sign { --room: calc(100cqw - 90px); grid-area: 1 / 1 / auto / span 2; font-size: min(1.875rem, calc(var(--room) / 0.61 / var(--n))); font-weight: 700; line-height: 2.35rem; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; padding: 0 0.25em; margin: 0 -0.25em; }
  .flagged .sign { --room: calc(100cqw - var(--f) * 4 / 3 - 90px); }
  .live .sign { --room: calc(100cqw - 24px - var(--tn) * 0.61 * 1.125rem); }
  .live.flagged .sign { --room: calc(100cqw - var(--f) * 4 / 3 - 24px - var(--tn) * 0.61 * 1.125rem); }
  .flag ~ .sign, .flag ~ .who { grid-column-start: 2; }
  .time { grid-area: 1 / 3; font-size: 0.9375rem; color: var(--muted); font-variant-numeric: tabular-nums; white-space: nowrap; }
  .live .time { font: 500 1.125rem/1 var(--font-mono); }
  .who { grid-area: 2 / 1 / auto / -1; display: flex; align-items: center; gap: 0.5rem; min-height: 1.5rem; font-size: 1rem; line-height: 1.5rem; }
  .who b { font-weight: 600; }
</style>
