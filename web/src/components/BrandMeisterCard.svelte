<script lang="ts">
  // The BrandMeister card on the BrandMeister mode's settings page (Homebrew connection only): the hotspot's talkgroups per slot,
  // managed through BrandMeister API v2. The node keeps the API key and the 60 second cache; this card never sees the key again
  // after saving it. It refreshes once a minute while it is on screen and the tab is visible, and at once after a change.
  import { api, ApiError } from '../lib/api';
  import { toast } from '../lib/toast.svelte';
  import { asText } from '../lib/modes';
  import { expiryText, groupBySlot, parseGroup, refreshedText, slotLabel } from '../lib/bm';
  import type { BMState } from '../lib/types';

  let st = $state<BMState | null>(null), err = $state(''), busy = $state(false);
  let adds = $state<Record<number, string>>({}), addErr = $state<Record<number, string>>({});
  let keyText = $state('');
  const groups = $derived(st ? groupBySlot(st) : []);
  const msg = (e: unknown) => (e instanceof ApiError ? e.message : 'Cannot reach the server');

  async function load() {
    try { st = await api.bm(); err = ''; } catch (e) { err = msg(e); }
  }
  // Polling: only while mounted and the tab is visible. Coming back to the tab refreshes at once.
  $effect(() => {
    load();
    const tick = () => { if (document.visibilityState === 'visible') load(); };
    const t = setInterval(tick, 60000);
    document.addEventListener('visibilitychange', tick);
    return () => { clearInterval(t); document.removeEventListener('visibilitychange', tick); };
  });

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
  async function saveKey(ev: Event) {
    ev.preventDefault();
    const k = asText(keyText).trim();
    if (!k) { err = 'Enter the API key.'; return; }
    await run(() => api.bmSetKey(k), 'API key saved');
    if (!err) keyText = '';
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
              <li class="flex items-center gap-2 text-sm"><span class="font-mono">TG {s.talkgroup}</span>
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
              {#each g.dynamics as s (s.talkgroup)}<li><span class="font-mono">TG {s.talkgroup}</span> <span class="text-xs text-muted">{expiryText(s)}</span></li>{/each}
            </ul>
          {/if}
          {#if st.keySet}
            <button type="button" class="btn btn-sm mt-2" disabled={busy || !g.dynamics.length} onclick={() => run(() => api.bmDropDynamic(g.slot), 'Dynamic groups dropped')}>Drop dynamics</button>
          {/if}
          {#if g.auto.length}
            <!-- The auto-static group is cleared through dropDynamicGroups on the simplex slot; sending TG 4000 from the radio clears it too. -->
            <p class="mt-2 flex items-center gap-2 text-sm" data-testid="bm-auto-{g.slot}">
              <span>Auto-static: <span class="font-mono">{g.auto.map((s) => `TG ${s.talkgroup}`).join(', ')}</span></span>
              {#if st.keySet}<button type="button" class="btn btn-sm ml-auto" disabled={busy} onclick={() => run(() => api.bmDropDynamic(g.slot), 'Auto-static cleared')}>Clear</button>{/if}
            </p>
          {/if}
        </div>
      {/each}
    </div>
  {:else if !err}<p class="mt-2 text-sm text-muted">Loading…</p>{/if}

  {#if st}
    <div class="mt-3 border-t border-line pt-3" data-testid="bm-key">
      {#if st.keySet}
        <p class="flex flex-wrap items-center gap-2 text-sm"><span data-testid="bm-key-set">API key set</span>
          <button type="button" class="btn btn-sm btn-bad-outline" disabled={busy} onclick={() => run(() => api.bmClearKey(), 'API key removed')}>Remove</button>
        </p>
      {:else}
        <p class="text-sm text-muted" data-testid="bm-key-help">Add a BrandMeister API key to manage static talkgroups from here. Create one in BrandMeister SelfCare: Profile settings, API keys. The key gives full access to your BrandMeister account; nodespot stores it on this node and uses it only for this hotspot.</p>
        <form class="mt-2 flex gap-2" onsubmit={saveKey}>
          <input class="input min-w-0 flex-1" type="password" autocomplete="new-password" aria-label="BrandMeister API key" bind:value={keyText} />
          <button class="btn btn-primary btn-sm" type="submit" disabled={busy}>Save</button>
        </form>
      {/if}
    </div>
  {/if}
</section>
