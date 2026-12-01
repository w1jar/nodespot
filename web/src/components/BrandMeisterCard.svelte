<script lang="ts">
  // The BrandMeister card, its own card after the Favorites on the Modes page (Homebrew connection, administrators only): the hotspot's talkgroups per slot,
  // managed through BrandMeister API v2. The node keeps the API key and the 60 second cache. The key is set in the BrandMeister settings under Advanced
  // (BrandMeisterKey); without one this card is read only and links there. It asks the node every 15 seconds while it is on screen and the tab is visible; the node answers from its cache,
  // so BrandMeister is still asked at most once a minute and the card shows new data within 60 to 75 seconds (no timer here uses the node's clock).
  // It also loads at once on mount, after a change, when the key is saved or removed and when the tab becomes visible, and about 6 seconds after
  // the operator switches talkgroups or disconnects (the node has dropped its cache and re-read the profile by then).
  import { api, ApiError } from '../lib/api';
  import { toast } from '../lib/toast.svelte';
  import { asText } from '../lib/modes';
  import { bmTargetKey, expiryText, groupBySlot, parseGroup, refreshedText, slotLabel } from '../lib/bm';
  import { bmKey, revealBmKey } from '../lib/bmkey.svelte';
  import { app } from '../lib/store.svelte';
  import { tgName } from '../lib/hostlists';
  import { loadTGList, tgItems } from '../lib/tglists.svelte';
  import type { BMState } from '../lib/types';

  let st = $state<BMState | null>(null), err = $state(''), busy = $state(false);
  let adds = $state<Record<number, string>>({}), addErr = $state<Record<number, string>>({});
  const groups = $derived(st ? groupBySlot(st) : []);
  // The talkgroup names of the downloaded BrandMeister list, shown next to the numbers (nothing while it is missing).
  $effect(() => loadTGList('bm'));
  const tgs = $derived(tgItems('bm'));
  const nm = (tg: number) => tgName(tgs, tg);
  const msg = (e: unknown) => (e instanceof ApiError ? e.message : 'Cannot reach the server');

  async function load() {
    try { st = await api.bm(); err = ''; } catch (e) { err = msg(e); }
  }
  // Polling: only while mounted and the tab is visible. Coming back to the tab refreshes at once. Every 15 s the node answers from its cache
  // (a copy under 60 s old), so the card moves on within 60 to 75 s without comparing the browser's clock with the node's.
  $effect(() => {
    bmKey.version; // the key was saved or removed in the settings
    load();
    const tick = () => { if (document.visibilityState === 'visible') load(); };
    const t = setInterval(tick, 15000);
    document.addEventListener('visibilitychange', tick);
    return () => { clearInterval(t); document.removeEventListener('visibilitychange', tick); };
  });

  // A talkgroup switch or a disconnect in the BrandMeister mode: load once, 6 s later (the node re-reads the profile 5 s after a switch).
  // A new change restarts the wait; the value at mount does not count.
  let seen: string | undefined, after: ReturnType<typeof setTimeout> | undefined;
  $effect(() => {
    const k = bmTargetKey(app.node?.active, app.node?.mode?.target);
    if (seen !== undefined && k !== seen) { clearTimeout(after); after = setTimeout(load, 6000); }
    seen = k;
  });
  $effect(() => () => clearTimeout(after));

  // Every change answers with the fresh state, so the card updates at once.
  async function run(fn: () => Promise<BMState>, ok?: string) {
    if (busy) return;
    busy = true;
    try { st = await fn(); err = ''; if (ok) toast(ok); } catch (e) { err = msg(e); } finally { busy = false; }
  }
  async function add(slot: number) {
    const p = parseGroup(asText(adds[slot]));
    addErr[slot] = p.error;
    if (p.error) return;
    await run(() => api.bmAddStatic(slot, p.group), `TG ${p.group} added on ${slotLabel(slot)}`);
    if (!err) adds[slot] = '';
  }
</script>

<section class="rounded-md border border-line p-3" aria-label="BrandMeister" data-testid="bm-card">
  <h3 class="text-sm font-semibold">BrandMeister talkgroups</h3>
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
          {#if g.dynamics.length}
            <ul class="mt-2 space-y-0.5 text-sm" aria-label="Dynamic talkgroups, {g.label}">
              {#each g.dynamics as s (s.talkgroup)}<li><span class="font-mono">TG {s.talkgroup}</span>{#if nm(s.talkgroup)}{' '}<span class="text-xs text-muted">{nm(s.talkgroup)}</span>{/if} <span class="text-xs text-muted">{expiryText(s)}</span></li>{/each}
            </ul>
          {/if}
          {#if st.keySet}
            <button type="button" class="btn btn-sm mt-2" disabled={busy || !g.dynamics.length} onclick={() => run(() => api.bmDropDynamic(g.slot), 'Dynamic groups dropped')}>Drop dynamics</button>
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
</section>
