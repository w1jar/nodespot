<script lang="ts">
  // The caller in a Dashboard tile, laid out as the map's Now calling card: the flag beside the callsign and the line under it. At the right the
  // mark of the tile Listen plays, and the call's timer or how long ago the last call was: centered on both lines, as the Log QSO button beside it,
  // or, on a narrow tile, which has no such button, on the callsign as on the map's card.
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
  <div class="end"><span class="mark">{@render heard?.()}</span>{#if time}<span class="time" data-testid={timeTestid}>{time}</span>{/if}</div>
  <div class="who"><div class="text">{#if line}{@render line()}{:else}{#if name}<b>{name}</b>{#if place}<span class="mx-[0.35em]" aria-hidden="true">·</span>{/if}{/if}{#if place}<span title={full || place}>{place}</span>{/if}{/if}</div></div>
</div>

<style>
  /* The callsign's capitals start just under the top of the flag, and the baseline of the line under it is as far above the bottom (--in), so the tails do not
     hang below the flag (text-box, else a line one cap high). Without a flag its box stays, with no width. The text clips only sideways, so tails and the button's highlight show. */
  .tc { --f: min(52px, 15cqw); --in: calc(var(--f) * 0.06); container-type: inline-size; flex: 1 1 0; min-width: 0; display: grid; grid-template: auto 1fr / auto minmax(0, 1fr) auto; }
  .tc > :global(*) { min-width: 0; }
  .tc:not(.live) { color: var(--muted); }
  .flag { grid-area: 1 / 1 / span 2; height: var(--f); }
  .flagged .flag { width: calc(var(--f) * 4 / 3); margin-right: 12px; }
  .tc:not(.live) .flag { opacity: 0.6; } /* as the map's last call */
  /* A long callsign (--n characters) gets smaller, to fit between the flag and what is at the right (--end). The padding is room for the caller button's highlight. */
  .tc { --end: 96px; --room: calc(100cqw - 12px - var(--end)); --fs: min(1.875rem, calc(var(--room) / 0.61 / var(--n))); }
  .flagged { --room: calc(100cqw - var(--f) * 4 / 3 - 24px - var(--end)); }
  .sign { grid-area: 1 / 2; align-self: start; font: 700 var(--fs)/1cap var(--font-mono); padding: 0 0.25em; margin: var(--in) -0.25em 0; }
  .tc.live { --end: calc(26px + var(--tn) * 0.61 * 1.125rem); }
  /* The mark's place is kept while Listen is off. */
  .end { grid-area: 1 / 3 / span 2; align-self: center; display: flex; align-items: center; gap: 8px; margin-left: 12px; }
  .mark { flex: none; width: 18px; }
  .mark > :global(*) { display: block; }
  .time { font: 400 0.9375rem/1 var(--font-sans); font-variant-numeric: tabular-nums; white-space: nowrap; }
  .live .time { font: 500 1.125rem/1 var(--font-mono); color: var(--muted); }
  .who { grid-area: 2 / 2 / auto / -1; /* runs on below the time */ align-self: end; margin-bottom: var(--in); font-size: 1rem; line-height: 1cap; }
  .who b { font-weight: 600; }
  .sign, .text { white-space: nowrap; overflow-x: clip; text-overflow: ellipsis; }
  @supports (text-box: trim-both cap alphabetic) { .sign, .text { line-height: 1.2; text-box: trim-both cap alphabetic; } }
  /* A narrow tile (no Log QSO: @[26rem]/talker in SlotCards). No height of its own, so it never moves the callsign's line. */
  @container talker (width < 26rem) {
    .end { grid-area: 1 / 3; height: 0; margin-top: var(--in); }
    .time, .live .time { line-height: 1cap; }
    @supports (text-box: trim-both cap alphabetic) { .time, .live .time { line-height: 1.2; text-box: trim-both cap alphabetic; } }
  }
</style>
