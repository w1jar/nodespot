<script lang="ts">
  // The DMR+ Static Talkgroups card, its own card after the Favorites on the Modes page (administrators only), laid out like the BrandMeister card: one side
  // per slot on a duplex hat (TS1 and TS2), one list with no slot label otherwise (every static is on TS2). DMR+ has no API: the node keeps the list in the
  // settings and sends it in the login, so each change saves and logs in again (the link drops for a moment). The card is open until closed (the choice is
  // kept per browser).
  import { api, ApiError } from '../lib/api';
  import { toast } from '../lib/toast.svelte';
  import { refreshModes } from '../lib/store.svelte';
  import { asText } from '../lib/modes';
  import { dmrDuplex, dmrSides, parseDmrGroup } from '../lib/dmr';
  import type { ModeInfo } from '../lib/types';
  import ChevronDown from '@lucide/svelte/icons/chevron-down';
  import ChevronRight from '@lucide/svelte/icons/chevron-right';

  let { info }: { info: ModeInfo } = $props();

  const OPEN_KEY = 'nodespot-dmr-statics-open';
  function readOpen(): boolean { try { return localStorage.getItem(OPEN_KEY) !== '0'; } catch { return true; } }
  let open = $state(readOpen());
  function toggle() {
    open = !open;
    try { localStorage.setItem(OPEN_KEY, open ? '1' : '0'); } catch { /* ignore */ }
  }

  const duplex = $derived(dmrDuplex(info));
  const sides = $derived(dmrSides(info));
  let adds = $state<Record<number, string>>({}), addErr = $state<Record<number, string>>({});
  let busy = $state(false), err = $state('');

  async function run(fn: () => Promise<unknown>, ok: string) {
    if (busy) return;
    busy = true;
    err = '';
    try { await fn(); await refreshModes(); toast(ok); } catch (e) { err = e instanceof ApiError ? e.message : 'Cannot reach the server'; } finally { busy = false; }
  }
  async function add(slot: 1 | 2) {
    const p = parseDmrGroup(asText(adds[slot]));
    addErr[slot] = p.error;
    if (p.error) return;
    await run(() => api.dmrAddStatic(slot, p.group), `TG ${p.group} is static${duplex ? ` on TS${slot}` : ''}`);
    if (!err) adds[slot] = '';
  }
</script>

<section class="rounded-md border border-line" aria-label="DMR+ Static Talkgroups" data-testid="dmr-statics" data-open={open}>
  <h3 class="text-sm font-semibold">
    <button type="button" class="flex min-h-10 w-full items-center gap-2 px-3 text-left" aria-expanded={open} aria-controls="dmr-statics-body" data-testid="dmr-statics-toggle" onclick={toggle}>
      {#if open}<ChevronDown size={16} aria-hidden="true" />{:else}<ChevronRight size={16} aria-hidden="true" />{/if}
      <span>DMR+ Static Talkgroups</span>
    </button>
  </h3>
  {#if open}
  <div id="dmr-statics-body" class="px-3 pb-3">
    <p class="text-xs text-muted">DMR+ keeps these on the master. Changing the list logs in again, so the link drops for a moment.{#if duplex} A talkgroup must be on the right slot or the master will not take it.{/if}</p>
    {#if err}<p class="mt-2 text-sm text-danger" role="alert" data-testid="dmr-static-error">{err}</p>{/if}
    <div class="mt-3 grid gap-3 {duplex ? 'sm:grid-cols-2' : ''}">
      {#each sides as g (g.slot)}
        <div class="rounded border border-line p-2" data-testid="dmr-slot-{g.slot}">
          {#if g.label}<h4 class="text-xs font-semibold uppercase tracking-wide text-muted">{g.label}</h4>{/if}
          <ul class="mt-1 space-y-1" aria-label="Static talkgroups{g.label ? `, ${g.label}` : ''}" data-testid="dmr-static-list">
            {#each g.statics as s (s.group)}
              <li class="flex items-center gap-2 text-sm"><span class="font-mono">TG {s.group}</span>
                <button type="button" class="btn btn-sm btn-bad-outline ml-auto" disabled={busy} aria-label="Remove static TG {s.group}{g.label ? ` from ${g.label}` : ''}" onclick={() => run(() => api.dmrRemoveStatic(s.slot, s.group), `TG ${s.group} is no longer static`)}>Remove</button>
              </li>
            {:else}<li class="text-xs text-muted" data-testid="dmr-static-empty">No static talkgroups</li>{/each}
          </ul>
          <form class="mt-2 flex gap-2" onsubmit={(e) => { e.preventDefault(); add(g.slot); }}>
            <input class="input min-w-0 flex-1" type="text" inputmode="numeric" autocomplete="off" placeholder="Talkgroup" aria-label="Add a talkgroup{g.label ? ` to ${g.label}` : ''}" value={asText(adds[g.slot])} oninput={(e) => (adds[g.slot] = e.currentTarget.value)} />
            <button class="btn btn-sm" type="submit" disabled={busy}>Add</button>
          </form>
          {#if addErr[g.slot]}<p class="mt-1 text-xs text-danger" role="alert" data-testid="dmr-add-error">{addErr[g.slot]}</p>{/if}
        </div>
      {/each}
    </div>
  </div>
  {/if}
</section>
