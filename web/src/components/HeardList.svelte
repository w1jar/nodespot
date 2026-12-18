<script lang="ts">
  // The Dashboard's activity: the last stations heard on every mode as a compact timeline, newest first. A row: the callsign (a button that
  // opens the caller details sheet for that call), the name and place under it, the network and target on the right with how long ago.
  import { app, clock } from '../lib/store.svelte';
  import { startQso } from '../lib/qso.svelte';
  import { agoText, callerAria, hasCaller } from '../lib/nowcalling';
  import { openCaller } from '../lib/callsheet.svelte';
  import { networkTag } from '../lib/hatsplit';
  import NotebookPen from '@lucide/svelte/icons/notebook-pen';
  import History from '@lucide/svelte/icons/history';
  import PastQsos from './PastQsos.svelte';
  import { pastCount } from '../lib/pastqsos.svelte';
  import { pastAria } from '../lib/pastqsos';
  import type { HeardItem } from '../lib/lastheard';

  /** tag: Split timeslots, so each row also carries its network (the mode) as a small tag. */
  let { rows, testid = undefined, tag = false }: { rows: HeardItem[]; testid?: string; tag?: boolean } = $props();
  const when = (at: number) => (at ? agoText((clock.now - at) / 1000).replace(/ ago$/, '') : '');
  let pastCall = $state(''), pastOpen = $state(false); // the badge after a call opens its past QSOs
</script>

<ol class="divide-y divide-line/50" data-testid={testid}>
  {#each rows as r, i (r.key + i)}
    <li class="flex min-h-14 items-center gap-3 py-1.5" title={r.title}>
      <div class="min-w-0 flex-1">
        <p class="flex min-w-0 items-center gap-1.5 text-[15px]">
          {#if hasCaller(r.caller)}
            <button type="button" class="-mx-1 min-h-8 truncate rounded px-1 text-left max-sm:underline max-sm:decoration-dotted max-sm:decoration-1 max-sm:decoration-current/40 max-sm:underline-offset-4 font-mono font-semibold hover:bg-surface-2 hover:text-accent focus-visible:text-accent" aria-label={callerAria(r.caller)} onclick={() => openCaller(() => r.caller)}>{r.call}</button>
          {:else}<span class="truncate font-mono font-semibold">{r.call}</span>{/if}
          {#if r.count && r.count > 1}<span class="shrink-0 text-xs text-muted" data-testid="heard-count" title="{r.count} transmissions">×{r.count}</span>{/if}
          {#if app.user && r.call?.trim() && (pastCount(r.call) ?? 0) > 0}{@const n = pastCount(r.call)!}<button type="button" class="relative inline-flex min-h-8 shrink-0 items-center gap-0.5 rounded px-1 font-mono font-semibold leading-none text-muted after:absolute after:inset-x-0 after:-inset-y-1 after:content-[''] hover:bg-surface-2 hover:text-fg" aria-label={pastAria(n, r.call)} data-testid="heard-past-badge" onclick={() => { pastCall = r.call.trim(); pastOpen = true; }}><History size="0.8em" aria-hidden="true" />{n}</button>{/if}
          {#if app.user && hasCaller(r.caller)}<button type="button" class="btn btn-xs shrink-0 gap-1 px-1.5 text-[12px] max-sm:hidden" aria-label="Log QSO with {r.call}" data-testid="heard-log" onclick={() => startQso(r.caller)}><NotebookPen size={12} aria-hidden="true" />Log QSO</button>{/if}
          {#if r.via}<span class="shrink-0 rounded bg-accent/15 px-1 text-[10px] font-semibold uppercase tracking-wide text-accent" data-testid="heard-via" title="Heard on the radio, not from the network">{r.via}</span>{/if}
          {#if r.noAudio}<span class="shrink-0 rounded bg-surface-2 px-1 text-[10px] font-semibold uppercase tracking-wide text-muted" data-testid="heard-noaudio" title="The call had no speech and was not sent to the radio">no audio</span>{/if}
        </p>
        {#if r.person}<p class="truncate text-xs text-muted" title={r.person} data-testid="heard-person">{r.person}</p>{/if}
        {#if r.quality}<p class="truncate text-xs text-muted" data-testid="heard-quality" title="Received quality of the call on the radio">{r.quality}</p>{/if}
      </div>
      <div class="max-w-[45%] shrink-0 text-right">
        <p class="truncate font-mono text-[13px]">{r.target || r.mode}</p>
        <p class="truncate text-xs text-muted">{#if networkTag(tag, r.mode)}<span data-testid="heard-network" title="Network">{networkTag(tag, r.mode)}</span>{' · '}{:else if r.target}{`${r.mode} · `}{/if}<time>{when(r.at)}</time></p>
      </div>
    </li>
  {/each}
</ol>

<PastQsos bind:open={pastOpen} call={pastCall} />
