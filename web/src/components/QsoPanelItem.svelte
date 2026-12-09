<script lang="ts">
  // One QSO in progress inside the floating panel: its running time, and the fields to fill in while it goes on (saved as you type).
  import { clock } from '../lib/store.svelte';
  import { modeTitle } from '../lib/modes';
  import { elapsed, where } from '../lib/qso';
  import { discardQso, endQso, saveOpen } from '../lib/qso.svelte';
  import type { Qso } from '../lib/types';
  import Confirm from './Confirm.svelte';

  let { qso }: { qso: Qso } = $props();
  // The fields start from the QSO and are then the user's own (saved as typed), so the first value is what is wanted.
  // svelte-ignore state_referenced_locally
  let call = $state(qso.call), rstSent = $state(qso.rstSent ?? ''), rstRcvd = $state(qso.rstRcvd ?? ''), name = $state(qso.name ?? ''), notes = $state(qso.notes ?? '');
  let confirmOpen = $state(false), saving = $state(false);
  let timer: ReturnType<typeof setTimeout> | undefined;
  const dirty = () => call.trim().toUpperCase() !== qso.call || rstSent !== (qso.rstSent ?? '') || rstRcvd !== (qso.rstRcvd ?? '') || name !== (qso.name ?? '') || notes !== (qso.notes ?? '');
  async function flush(): Promise<boolean> {
    clearTimeout(timer);
    if (!dirty()) return true;
    saving = true;
    const got = await saveOpen({ ...qso, call: call.trim().toUpperCase(), rstSent: rstSent.trim(), rstRcvd: rstRcvd.trim(), name: name.trim(), notes: notes.trim() });
    saving = false;
    return !!got;
  }
  const later = () => { clearTimeout(timer); timer = setTimeout(flush, 800); };
  async function end() { if (await flush()) await endQso(qso.id); }
  const inp = 'input h-7 min-h-0 px-1.5 py-0 text-[13px]';
</script>

<li class="space-y-1 border-t border-line px-2 py-1.5 first:border-t-0" data-testid="qso-item">
  <div class="flex items-center gap-1.5 text-xs">
    <span class="truncate font-medium">{modeTitle(qso.mode)}{#if where(qso)}{" · "}<span class="font-mono">{where(qso)}</span>{/if}</span>
    <time class="ml-auto shrink-0 font-mono text-ok" data-testid="qso-timer" title="Running since {qso.timeOn} (UTC)">{elapsed(qso.timeOn, clock.now)}</time>
  </div>
  <div class="grid grid-cols-[minmax(0,1fr)_3rem_3rem] gap-1">
    <input class="{inp} font-mono uppercase" aria-label="Call" placeholder="Call" maxlength="32" autocomplete="off" bind:value={call} oninput={later} onblur={flush} />
    <input class="{inp} font-mono" aria-label="RST sent" placeholder="S" maxlength="8" bind:value={rstSent} oninput={later} onblur={flush} />
    <input class="{inp} font-mono" aria-label="RST received" placeholder="R" maxlength="8" bind:value={rstRcvd} oninput={later} onblur={flush} />
  </div>
  <div class="grid grid-cols-[7rem_minmax(0,1fr)] gap-1">
    <input class={inp} aria-label="Name" placeholder="Name" maxlength="60" bind:value={name} oninput={later} onblur={flush} />
    <input class={inp} aria-label="Notes" placeholder="Notes" maxlength="200" bind:value={notes} oninput={later} onblur={flush} />
  </div>
  <div class="flex items-center gap-1.5">
    <span class="text-[11px] text-muted" aria-live="polite">{saving ? 'Saving…' : ''}</span>
    <button class="btn btn-sm ml-auto text-danger" onclick={() => (confirmOpen = true)}>Discard</button>
    <button class="btn btn-sm btn-primary" onclick={end}>End</button>
  </div>
</li>
<Confirm bind:open={confirmOpen} title="Discard QSO?" message="Delete this QSO in progress without logging it?" confirmLabel="Discard" onconfirm={() => discardQso(qso.id)} />
