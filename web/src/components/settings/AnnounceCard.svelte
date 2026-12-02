<script lang="ts">
  // "Announce mode changes" for a sound-chip radio: the same saved value as the DMR dial plan card, which shows it on an MMDVM hat.
  import { api } from '../../lib/api';
  import { isAdmin } from '../../lib/store.svelte';
  import { toast, toastError } from '../../lib/toast.svelte';
  import { announceBody } from '../../lib/dialplan';
  import type { DialPlanInfo } from '../../lib/types';

  const admin = $derived(isAdmin());
  let info = $state<DialPlanInfo | null>(null), busy = $state(false);

  async function load() { try { info = await api.dialPlan(); } catch (e) { toastError(e); } }
  $effect(() => { if (admin) load(); });

  async function change(ev: Event) {
    if (!info) return;
    const on = (ev.currentTarget as HTMLInputElement).checked;
    busy = true;
    try { info = await api.saveDialPlan(announceBody(info.plan, on)); toast('Saved'); } catch (e) { toastError(e); await load(); } finally { busy = false; }
  }
</script>

{#if admin && info}
  <section class="card mt-4 p-4" aria-label="Announce mode changes" data-testid="announce-card">
    <label class="flex cursor-pointer items-start gap-2 text-sm">
      <input type="checkbox" class="mt-0.5 size-4 accent-[var(--accent)]" checked={info.announce} disabled={busy} onchange={change} data-testid="announce-toggle" />
      <span>Announce mode changes<span class="block text-xs text-muted">After a switch the node says the new mode's name on the air.</span></span>
    </label>
  </section>
{/if}
