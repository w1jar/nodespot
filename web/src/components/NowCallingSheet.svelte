<script lang="ts">
  // The one caller details sheet (Now Calling, the talker lines, Last heard). It follows the caller that was clicked:
  // if that call ends and somebody else talks, it says "ended" and keeps showing the clicked caller.
  import { app, clock } from '../lib/store.svelte';
  import { startQso } from '../lib/qso.svelte';
  import { callSheet, closeCaller } from '../lib/callsheet.svelte';
  import { clickOutside } from '../lib/outsideclick';
  import { callerLinks, callerRows, callerTitle } from '../lib/nowcalling';
  import X from '@lucide/svelte/icons/x';
  import History from '@lucide/svelte/icons/history';
  import { pastCount } from '../lib/pastqsos.svelte';
  import { pastAria, pastLabel } from '../lib/pastqsos';
  import PastQsos from './PastQsos.svelte';
  import NotebookPen from '@lucide/svelte/icons/notebook-pen';
  import ExternalLink from '@lucide/svelte/icons/external-link';
  const c = $derived(callSheet.get?.() ?? null);
  const open = $derived(!!c);
  const ended = $derived(callSheet.wasLive && !!c && !c.active);
  const rows = $derived(c ? callerRows(c, clock.now, { ended }) : []);
  const links = $derived(c ? callerLinks(c) : []);
  let dlg: HTMLDialogElement | undefined = $state();
  let pastOpen = $state(false), pastCall = $state('');
  $effect(() => {
    if (!dlg) return;
    if (open && !dlg.open) dlg.showModal();
    if (!open && dlg.open) dlg.close();
  });
</script>

<dialog bind:this={dlg} onclose={closeCaller} onclick={(e) => { if (clickOutside(e, (t) => t === dlg)) closeCaller(); }}
  aria-labelledby="nc-title"
  class="nc-sheet m-auto w-[calc(100%-1.5rem)] max-w-md rounded-xl border border-line bg-surface p-0 text-fg shadow-2xl backdrop:bg-black/50 max-sm:mb-0 max-sm:mt-auto max-sm:w-full max-sm:max-w-none max-sm:rounded-b-none">
  {#if c}
    <div class="flex items-center justify-between border-b border-line px-4 py-2">
      <h2 id="nc-title" class="text-base font-semibold">{callerTitle(c)}{#if ended}<span class="badge ml-2 align-middle text-xs font-normal text-muted" data-testid="sheet-ended">Ended</span>{/if}</h2>
      <button class="btn btn-icon border-transparent min-h-11 min-w-11" aria-label="Close" onclick={closeCaller}><X size={18} /></button>
    </div>
    <div class="max-h-[75dvh] space-y-4 overflow-y-auto p-4 text-sm">
      {#if rows.length > 0}
        <dl class="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1.5">
          {#each rows as r, i (r.label + i)}
            <dt class="text-muted">{r.label}</dt>
            <dd class="break-words {r.cls ?? ''}">{r.value}{#if r.note}<span class="ml-1 text-xs text-muted">{r.note}</span>{/if}</dd>
          {/each}
        </dl>
      {/if}
      {#if links.length > 0 || app.user}
        <div class="flex flex-wrap gap-2">
          {#if app.user}<button class="btn btn-primary min-h-11" data-testid="log-qso" onclick={() => { const x = c; closeCaller(); void startQso(x); }}><NotebookPen size={14} />Log QSO</button>{/if}
          {#if app.user && c.call?.trim() && (pastCount(c.call) ?? 0) > 0}{@const n = pastCount(c.call)!}<button class="btn min-h-11" aria-label={pastAria(n, c.call)} data-testid="sheet-past-qsos" onclick={() => { pastCall = c.call!.trim(); pastOpen = true; }}><History size={14} aria-hidden="true" /><span aria-hidden="true">{pastLabel(n)}</span></button>{/if}
          {#each links as l, i (l.label + i)}<a class="btn min-h-11" href={l.href} target="_blank" rel="noopener noreferrer">{l.label}<ExternalLink size={14} /></a>{/each}
        </div>
      {/if}
    </div>
  {/if}
</dialog>
<PastQsos bind:open={pastOpen} call={pastCall} />
