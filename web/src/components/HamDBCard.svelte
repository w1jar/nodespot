<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../lib/api';
  import { toastError } from '../lib/toast.svelte';
  import type { HamDBStatus } from '../lib/types';
  import Toggle from './Toggle.svelte';

  // One row next to the radioid.net user list: the switch, a summary and the hint. On by default.
  let st = $state<HamDBStatus | null>(null), err = $state(''), busy = $state(false);
  const summary = $derived(!st ? '' : !st.enabled ? 'Off' : `${st.cached.toLocaleString()} cached · ${st.today} of ${st.dailyMax} requests today${st.pausedUntil ? ' · paused' : ''}`);
  const HINT = 'For YSF, P25, NXDN and M17 callers the radioid.net list does not know, asks hamdb.org for the name and place. This sends the callsigns it hears to hamdb.org (one at a time, at most 500 a day, answers kept on this node for 30 days; a call you look up yourself in the QSO log is not counted against that limit).';

  async function load() { try { st = await api.hamdb(); err = ''; } catch (e) { err = e instanceof Error ? e.message : String(e); } }
  onMount(load);
  async function toggle(on: boolean) {
    busy = true;
    try { st = await api.setHamDB(on); } catch (e) { toastError(e); } finally { busy = false; }
  }
</script>

<div class="card space-y-2 p-4" role="group" aria-label="Look up callsigns on hamdb.org" data-testid="dv-hamdb">
  <div class="flex items-center gap-3">
    <h3 class="min-w-0 flex-1 text-base font-semibold">Look up callsigns on hamdb.org</h3>
    {#if st}<Toggle tap checked={st.enabled} disabled={busy} label={st.enabled ? 'Stop looking up callsigns on hamdb.org' : 'Look up callsigns on hamdb.org'} onchange={toggle} />{/if}
  </div>
  <p class="text-xs text-muted" data-testid="dv-hamdb-summary">{st ? summary : err || 'Loading…'}</p>
  <p class="text-xs text-muted">{HINT}</p>
</div>
