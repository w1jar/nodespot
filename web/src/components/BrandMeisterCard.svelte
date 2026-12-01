<script lang="ts">
  // The BrandMeister SelfCare card, its own card after the Favorites on the Modes page (Homebrew connection, administrators only): the hotspot's static
  // talkgroups per slot, managed through BrandMeister API v2. It is collapsed until opened (the choice is kept per browser); while collapsed it does not
  // poll. The state is shared with the Static toggles on the mode card (bmstate), so the page asks the node once. The node keeps the API key and the 60 second
  // cache. The key is set in the BrandMeister settings under Advanced (BrandMeisterKey); without one this card is read only and links there.
  // While open it asks the node every 15 seconds while the tab is visible (the node answers from its cache, so BrandMeister is still asked at most once
  // a minute), at once on opening, after a change, when the key is saved or removed and when the tab becomes visible.
  // It does not list the dynamic talkgroups: BrandMeister's profile lags behind changes by several seconds, so what it lists would often be wrong.
  // "Drop dynamics" (with a key) clears them on a slot whether or not any is shown.
  import { api, ApiError } from '../lib/api';
  import { toast } from '../lib/toast.svelte';
  import { asText } from '../lib/modes';
  import { groupBySlot, parseGroup, refreshedText, slotLabel } from '../lib/bm';
  import { bmKey, revealBmKey } from '../lib/bmkey.svelte';
  import { bmShared, setBM, trackBM } from '../lib/bmstate.svelte';
  import { tgName } from '../lib/hostlists';
  import { loadTGList, tgItems } from '../lib/tglists.svelte';
  import ChevronDown from '@lucide/svelte/icons/chevron-down';
  import ChevronRight from '@lucide/svelte/icons/chevron-right';
  import type { BMState } from '../lib/types';

  const OPEN_KEY = 'nodespot-bm-selfcare-open';
  function readOpen(): boolean { try { return localStorage.getItem(OPEN_KEY) === '1'; } catch { return false; } }
  let open = $state(readOpen());
  function toggle() {
    open = !open;
    try { localStorage.setItem(OPEN_KEY, open ? '1' : '0'); } catch { /* ignore */ }
  }

  let localErr = $state(''), busy = $state(false);
  let adds = $state<Record<number, string>>({}), addErr = $state<Record<number, string>>({});
  const st = $derived(bmShared.st);
  const err = $derived(localErr || bmShared.err);
  const groups = $derived(st ? groupBySlot(st) : []);
  // The talkgroup names of the downloaded BrandMeister list, shown next to the numbers (nothing while it is missing).
  $effect(() => { if (open) loadTGList('bm'); });
  const tgs = $derived(tgItems('bm'));
  const nm = (tg: number) => tgName(tgs, tg);
  const msg = (e: unknown) => (e instanceof ApiError ? e.message : 'Cannot reach the server');

  // Polling: only while open (and mounted). The key saved or removed in the settings reads again.
  $effect(() => {
    if (!open) return;
    bmKey.version;
    return trackBM();
  });

  // Every change answers with the fresh state, so the card updates at once.
  async function run(fn: () => Promise<BMState>, ok?: string) {
    if (busy) return;
    busy = true;
    try { setBM(await fn()); localErr = ''; if (ok) toast(ok); } catch (e) { localErr = msg(e); } finally { busy = false; }
  }
  async function add(slot: number) {
    const p = parseGroup(asText(adds[slot]));
    addErr[slot] = p.error;
    if (p.error) return;
    await run(() => api.bmAddStatic(slot, p.group), `TG ${p.group} added on ${slotLabel(slot)}`);
    if (!localErr) adds[slot] = '';
  }
</script>

<section class="rounded-md border border-line" aria-label="BrandMeister SelfCare" data-testid="bm-card" data-open={open}>
  <h3 class="text-sm font-semibold">
    <button type="button" class="flex min-h-10 w-full items-center gap-2 px-3 text-left" aria-expanded={open} aria-controls="bm-card-body" data-testid="bm-toggle" onclick={toggle}>
      {#if open}<ChevronDown size={16} aria-hidden="true" />{:else}<ChevronRight size={16} aria-hidden="true" />{/if}
      <span>BrandMeister SelfCare</span>
    </button>
  </h3>
  {#if open}
  <div id="bm-card-body" class="px-3 pb-3">
  {#if st}
    <dl class="mt-1 flex flex-wrap gap-x-4 gap-y-0.5 text-xs text-muted" data-testid="bm-header">
      <div>Device <span class="font-mono text-fg" data-testid="bm-device">{st.deviceId ?? 'unknown'}</span></div>
      <div>Status <span class="text-fg" data-testid="bm-status">{st.info?.status || 'unknown'}</span></div>
      <div>Master <span class="text-fg" data-testid="bm-master">{st.info?.master || 'unknown'}</span></div>
      <div>Refreshed <span class="text-fg" data-testid="bm-refreshed">{refreshedText(st.fetchedAt)}</span></div>
    </dl>
  {/if}
  {#if err}<p class="mt-2 text-sm text-danger" role="alert" data-testid="bm-error">{err}</p>{:else if st?.error}<p class="mt-2 text-sm text-warn" role="status" data-testid="bm-error">{st.error}</p>{/if}

  {#if st}
    <div class="mt-3 grid gap-3 sm:grid-cols-2">
      {#each groups as g (g.slot)}
        <div class="rounded border border-line p-2" data-testid="bm-slot-{g.slot}">
          <h4 class="text-xs font-semibold uppercase tracking-wide text-muted">{g.label}</h4>
          <ul class="mt-1 space-y-1" aria-label="Static talkgroups, {g.label}">
            {#each g.statics as s (s.talkgroup)}
              <li class="flex items-center gap-2 text-sm"><span class="font-mono">TG {s.talkgroup}</span>{#if nm(s.talkgroup)}<span class="min-w-0 truncate text-xs text-muted" data-testid="bm-tg-name">{nm(s.talkgroup)}</span>{/if}
                {#if st.keySet}<button type="button" class="btn btn-sm btn-bad-outline ml-auto" disabled={busy} aria-label="Remove TG {s.talkgroup} from {g.label}" onclick={() => run(() => api.bmRemoveStatic(g.slot, s.talkgroup), `TG ${s.talkgroup} removed`)}>Remove</button>{/if}
              </li>
            {:else}<li class="text-xs text-muted">No static talkgroups</li>{/each}
          </ul>
          {#if st.keySet}
            <form class="mt-2 flex gap-2" onsubmit={(e) => { e.preventDefault(); add(g.slot); }}>
              <!-- A text input on purpose: a number input hands over a number and once crashed on .trim (see ModeFields). -->
              <input class="input min-w-0 flex-1" type="text" inputmode="numeric" autocomplete="off" placeholder="Talkgroup" aria-label="Add a talkgroup to {g.label}" value={asText(adds[g.slot])} oninput={(e) => (adds[g.slot] = e.currentTarget.value)} />
              <button class="btn btn-sm" type="submit" disabled={busy}>Add</button>
            </form>
            {#if addErr[g.slot]}<p class="mt-1 text-xs text-danger" role="alert">{addErr[g.slot]}</p>{/if}
          {/if}
          {#if st.keySet}
            <button type="button" class="btn btn-sm mt-2" disabled={busy} onclick={() => run(() => api.bmDropDynamic(g.slot), 'Dynamic groups dropped')}>Drop dynamics</button>
          {/if}
          {#if g.auto.length}
            <!-- The auto-static group is cleared through dropDynamicGroups on the simplex slot; sending TG 4000 from the radio clears it too. -->
            <p class="mt-2 flex items-center gap-2 text-sm" data-testid="bm-auto-{g.slot}">
              <span>Auto-static: <span class="font-mono">{g.auto.map((s) => `TG ${s.talkgroup}${nm(s.talkgroup) ? ' ' + nm(s.talkgroup) : ''}`).join(', ')}</span></span>
              {#if st.keySet}<button type="button" class="btn btn-sm ml-auto" disabled={busy} onclick={() => run(() => api.bmDropDynamic(g.slot), 'Auto-static cleared')}>Clear</button>{/if}
            </p>
          {/if}
        </div>
      {/each}
    </div>
  {:else if !err}<p class="mt-2 text-sm text-muted">Loading…</p>{/if}

  {#if st}
    <p class="mt-3 border-t border-line pt-3 text-sm text-muted" data-testid="bm-key">
      {#if st.keySet}<span data-testid="bm-key-set">API key set</span>
      {:else}<span data-testid="bm-key-help">Read only. Set a BrandMeister API key to add or remove static talkgroups.</span>
        <button type="button" class="underline hover:no-underline" onclick={revealBmKey}>Set API key</button>{/if}
    </p>
  {/if}
  </div>
  {/if}
</section>
