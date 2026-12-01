<script lang="ts">
  // The Static Talkgroups card of DMR+ (administrators), inside the mode's settings. DMR+ has no API: the node keeps the list in the settings and
  // sends it in the login, so each change saves and logs in again (the link drops for a moment). A duplex hat gives each talkgroup its own slot (TS1 or TS2);
  // otherwise there is no picker and every static is on TS2.
  import { api, ApiError } from '../lib/api';
  import { toast } from '../lib/toast.svelte';
  import { refreshModes } from '../lib/store.svelte';
  import { asText } from '../lib/modes';
  import { dmrDuplex, dmrStaticText, parseDmrGroup, sortedStatics } from '../lib/dmr';
  import type { ModeInfo } from '../lib/types';
  import X from '@lucide/svelte/icons/x';

  let { info }: { info: ModeInfo } = $props();
  const duplex = $derived(dmrDuplex(info));
  const list = $derived(sortedStatics(info.statics));
  let text = $state(''), slot = $state<1 | 2>(2), busy = $state(false), err = $state('');

  async function run(fn: () => Promise<unknown>, ok: string) {
    if (busy) return;
    busy = true;
    err = '';
    try { await fn(); await refreshModes(); toast(ok); } catch (e) { err = e instanceof ApiError ? e.message : 'Cannot reach the server'; } finally { busy = false; }
  }
  async function add(ev: Event) {
    ev.preventDefault();
    const p = parseDmrGroup(asText(text));
    err = p.error;
    if (p.error) return;
    const s = duplex ? slot : 2;
    await run(() => api.dmrAddStatic(s, p.group), `TG ${p.group} is static${duplex ? ` on TS${s}` : ''}`);
    if (!err) text = '';
  }
</script>

<section class="space-y-2 rounded-md border border-line p-3" aria-label="Static talkgroups" data-testid="dmr-statics">
  <h3 class="text-sm font-semibold">Static Talkgroups</h3>
  <p class="text-xs text-muted">DMR+ keeps these on the master. Changing the list logs in again, so the link drops for a moment.{#if duplex} A talkgroup must be on the right slot or the master will not take it.{/if}</p>
  {#if list.length}
    <ul class="flex flex-wrap gap-1.5" data-testid="dmr-static-list">
      {#each list as s (`${s.slot}:${s.group}`)}
        <li class="inline-flex items-center gap-1 rounded border border-line bg-surface-2 py-0.5 pl-2 pr-1 font-mono text-sm">
          {dmrStaticText(duplex, s)}
          <button type="button" class="btn btn-sm !min-h-6 !px-1" disabled={busy} aria-label="Remove static TG {s.group}{duplex ? ` from TS${s.slot}` : ''}" onclick={() => run(() => api.dmrRemoveStatic(s.slot, s.group), `TG ${s.group} is no longer static`)}><X size={12} aria-hidden="true" /></button>
        </li>
      {/each}
    </ul>
  {:else}
    <p class="text-sm text-muted" data-testid="dmr-static-empty">No static talkgroups.</p>
  {/if}
  <form class="flex flex-wrap items-center gap-2" onsubmit={add}>
    <label class="sr-only" for="dmr-static-tg">Talkgroup</label>
    <input id="dmr-static-tg" class="input !min-h-9 !w-32 py-1" inputmode="numeric" autocomplete="off" placeholder="Talkgroup" bind:value={text} />
    {#if duplex}
      <label class="sr-only" for="dmr-static-ts">Timeslot</label>
      <select id="dmr-static-ts" class="input !min-h-9 !w-auto py-1" bind:value={slot}><option value={1}>TS1</option><option value={2}>TS2</option></select>
    {/if}
    <button type="submit" class="btn btn-sm" disabled={busy}>Add</button>
  </form>
  {#if err}<p class="text-xs text-danger" role="alert" data-testid="dmr-static-error">{err}</p>{/if}
</section>
