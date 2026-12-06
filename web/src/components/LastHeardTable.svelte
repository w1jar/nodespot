<script lang="ts">
  // The Last heard table of the Dashboard: Callsign, Mode, Target, Time (right).
  // A callsign with something to look up (a callsign or an ID) is a button that opens the caller details sheet for that row (that call, that slot).
  import { clock } from '../lib/store.svelte';
  import { agoText, callerAria, hasCaller } from '../lib/nowcalling';
  import { openCaller } from '../lib/callsheet.svelte';
  import { networkTag } from '../lib/hatsplit';
  import type { HeardItem } from '../lib/lastheard';

  /** tag: Split timeslots, so each row also carries its network (the mode) as a small tag. */
  let { rows, testid = undefined, tag = false }: { rows: HeardItem[]; testid?: string; tag?: boolean } = $props();
  const when = (at: number) => (at ? agoText((clock.now - at) / 1000) : '');
</script>

<div class="overflow-x-auto" data-testid={testid}>
  <table class="w-full text-left text-xs sm:text-sm">
    <thead class="text-muted">
      <tr>
        <th class="py-1 pr-3 font-medium">Callsign</th>
        <th class="hidden py-1 pr-3 font-medium sm:table-cell">Mode</th>
        <th class="py-1 pr-3 font-medium">Target</th>
        <th class="py-1 text-right font-medium">Time</th>
      </tr>
    </thead>
    <tbody class="divide-y divide-line">
      {#each rows as r, i (r.key + i)}
        <tr title={r.title}>
          <td class="whitespace-nowrap pr-3 font-mono">
            {#if hasCaller(r.caller)}
              <button type="button" class="-ml-2 inline-flex min-h-11 items-center rounded px-2 font-mono text-accent underline decoration-dotted underline-offset-2 hover:bg-surface-2" aria-label={callerAria(r.caller)} onclick={() => openCaller(() => r.caller)}>{r.call}</button>
            {:else}<span class="inline-flex min-h-11 items-center">{r.call}</span>{/if}{#if networkTag(tag, r.mode)}<span class="badge ml-1 font-sans" data-testid="heard-network" title="Network">{networkTag(tag, r.mode)}</span>{/if}{#if r.via}<span class="badge ml-1 font-sans" data-testid="heard-via" title="Heard on the radio, not from the network">{r.via}</span>{/if}{#if r.noAudio}<span class="badge ml-1 font-sans" data-testid="heard-noaudio" title="The call had no speech and was not sent to the radio">no audio</span>{/if}{#if r.count && r.count > 1}<span class="ml-1 font-sans text-xs text-muted" data-testid="heard-count" title="{r.count} transmissions">×{r.count}</span>{/if}
            {#if r.person}<span class="-mt-2.5 mb-1 block max-w-[14rem] truncate font-sans text-xs text-muted sm:max-w-xs" title={r.person} data-testid="heard-person">{r.person}</span>{/if}
          </td>
          <td class="hidden pr-3 sm:table-cell">{r.mode}</td>
          <td class="pr-3 font-mono">{r.target}</td>
          <td class="whitespace-nowrap text-right text-muted">{when(r.at)}</td>
        </tr>
      {/each}
    </tbody>
  </table>
</div>
