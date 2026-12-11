<script lang="ts">
  // The guided setup of the Pi's serial port for an SA818 on it (the SHARI PiHat): three steps, each done, current or to do.
  // 1 Turn on the serial port (Prepare), 2 Restart the Pi, 3 Program the radio. Collapses to one line when all are done.
  import type { Sa818SerialCheck, Sa818SerialPrepare } from '../lib/types';
  import { api, lostConnection } from '../lib/api';
  import { app, awaitRestart } from '../lib/store.svelte';
  import { toast, toastError } from '../lib/toast.svelte';
  import { pihatSteps, type StepState } from '../lib/radio';
  import Confirm from './Confirm.svelte';
  import Check from '@lucide/svelte/icons/check';
  let { pihat, programmed = false, onprogram, programming = false, note32 = '', probe = true }: {
    /** The SHARI PiHat preset (else another board with the SA818 on the Pi's serial port). */
    pihat: boolean;
    /** The radio was programmed before. */
    programmed?: boolean;
    /** The Program button of the page; without it step 3 points to the page's save button. */
    onprogram?: () => void | Promise<void>;
    programming?: boolean;
    /** The note for a 32-bit board (the radio can be programmed, but there is no radio audio); empty on a 64-bit board. */
    note32?: string;
    /** Check again also sends the SA818 one AT+DMOCONNECT; false for a K4H818, which is never sent SA818 commands. */
    probe?: boolean;
  } = $props();

  let serial = $state<Sa818SerialCheck | null>(null), prep = $state<Sa818SerialPrepare | null>(null);
  let busy = $state(false), checking = $state(false), askRestart = $state(false);
  const steps = $derived(pihatSteps(serial, prep, programmed));
  const what = $derived(pihat ? 'SHARI PiHat' : "Pi's serial port");
  async function check(probe = false) {
    checking = true;
    try { serial = await api.sa818SerialCheck(probe); } catch { serial = null; /* no helper (or an old node): no card */ } finally { checking = false; }
  }
  $effect(() => { check(); });
  async function prepare() {
    busy = true;
    try {
      prep = await api.sa818SerialPrepare();
      toast(prep.rebootNeeded ? 'The serial port is switched over. Now restart the Pi.' : 'The serial port was already turned on', 'info');
      await check();
    } catch (e) { toastError(e); } finally { busy = false; }
  }
  async function restart() {
    const before = app.instance;
    try { await api.reboot(); awaitRestart('reboot', before); } catch (e) { if (lostConnection(e)) awaitRestart('reboot', before); else toastError(e); }
  }
  const ST: Record<StepState, string> = { done: 'done', current: 'current step', todo: 'to do' };
</script>

{#snippet details()}
  <details class="mt-2 text-xs text-muted">
    <summary class="cursor-pointer">Details</summary>
    {#if serial}
      <dl class="mt-2 grid grid-cols-[auto_1fr] gap-x-3 gap-y-0.5">
        <dt>Computer</dt><dd>{serial.model || 'unknown'}</dd>
        <dt>Port</dt><dd class="font-mono">{serial.device}{serial.target ? ` (${serial.target})` : ''}</dd>
        <dt>Port turned on</dt><dd>{serial.exists ? 'yes' : 'no'}{serial.uartEnabled ? ', set in the boot settings' : ''}</dd>
        <dt>Login screen on the port</dt><dd>{serial.consoleRunning ? 'yes, running' : serial.consoleConfigured ? 'set in the boot settings' : 'no'}</dd>
        <dt>Allowed for nodespot</dt><dd>{serial.nodeAccess ? 'yes' : 'no'}{serial.group ? ` (group ${serial.group})` : ''}</dd>
      </dl>
      {#if serial.problems?.length}<ul class="mt-2 list-disc pl-5">{#each serial.problems as p (p)}<li>{p}</li>{/each}</ul>{/if}
    {/if}
    {#if prep?.changes?.length || prep?.notes?.length}
      <ul class="mt-2 list-disc pl-5">{#each [...(prep?.changes ?? []), ...(prep?.notes ?? [])] as c (c)}<li>{c}</li>{/each}</ul>
    {/if}
  </details>
{/snippet}

{#snippet badge(n: number, s: StepState)}
  <span class="flex size-6 shrink-0 items-center justify-center rounded-full border text-xs font-medium {s === 'done' ? 'border-ok text-ok' : s === 'current' ? 'border-accent bg-accent text-accent-fg' : 'border-border text-muted'}" aria-hidden="true">
    {#if s === 'done'}<Check size={14} />{:else}{n}{/if}
  </span>
{/snippet}

{#if note32}<p class="mb-2 text-sm text-warn" role="status" data-testid="audio-unsupported-pihat">{note32}</p>{/if}
{#if serial}
  <div class="rounded-md border border-border p-3 text-sm" data-testid="sa818-serial">
    {#if steps.notPi}
      <p class="font-medium">Set up your {what}</p>
      <p class="mt-1 text-warn" role="status">The PiHat needs a Raspberry Pi. This computer is not one.</p>
    {:else if steps.allDone}
      <p class="flex items-center gap-2 font-medium text-ok" data-testid="serial-done"><Check size={16} />Your {what} is set up</p>
      {@render details()}
    {:else}
      <p class="font-medium">Set up your {what}</p>
      <p class="mt-1 text-muted">
        {#if pihat}On the PiHat the radio module is connected to the Pi's own serial port. The Pi uses that port for a text login screen by default, so nodespot needs to switch it over once. It takes one restart.
        {:else}The radio module is connected to the Pi's own serial port. The Pi uses that port for a text login screen by default, so nodespot needs to switch it over once. It takes one restart.{/if}
      </p>
      <ol class="mt-3 space-y-3">
        <li class="flex gap-3" data-step="prepare" data-state={steps.prepare}>
          {@render badge(1, steps.prepare)}
          <div class="min-w-0">
            <p class="font-medium">Turn on the Pi's serial port <span class="sr-only">({ST[steps.prepare]})</span></p>
            {#if steps.prepare === 'current'}
              <button class="btn btn-sm btn-accent-outline mt-1" type="button" onclick={prepare} disabled={busy}>{busy ? 'Preparing…' : 'Prepare serial port'}</button>
            {:else}<p class="text-muted">Done.</p>{/if}
          </div>
        </li>
        <li class="flex gap-3" data-step="restart" data-state={steps.restart}>
          {@render badge(2, steps.restart)}
          <div class="min-w-0">
            <p class="font-medium">Restart the Pi <span class="sr-only">({ST[steps.restart]})</span></p>
            {#if steps.restart === 'current'}
              <p class="text-muted">This takes about a minute; this page will reconnect by itself.</p>
              <button class="btn btn-sm btn-primary mt-1" type="button" onclick={() => (askRestart = true)} disabled={!!app.restarting}>Restart</button>
            {:else if steps.restart === 'done'}<p class="text-muted">Done.</p>
            {:else}<p class="text-muted">Needed after step 1.</p>{/if}
          </div>
        </li>
        <li class="flex gap-3" data-step="program" data-state={steps.program}>
          {@render badge(3, steps.program)}
          <div class="min-w-0">
            <p class="font-medium">Program the radio <span class="sr-only">({ST[steps.program]})</span></p>
            {#if steps.program === 'done'}<p class="text-muted">Done.</p>
            {:else if steps.program === 'current'}
              {#if onprogram}
                <button class="btn btn-sm btn-primary mt-1" type="button" onclick={() => onprogram()} disabled={programming}>{programming ? 'Programming…' : 'Program the radio'}</button>
              {:else}<p class="text-muted">Press Finish setup below. It saves your channel and programs the radio.</p>{/if}
            {:else}<p class="text-muted">Comes after the restart.</p>{/if}
          </div>
        </li>
      </ol>
      {#if serial.ready && serial.problems?.length}
        <ul class="mt-3 list-disc pl-5 text-warn" role="status">{#each serial.problems as p (p)}<li>{p}</li>{/each}</ul>
      {/if}
      {#if serial.ready}
        <button class="btn btn-sm mt-3" type="button" onclick={() => check(probe)} disabled={checking}>{checking ? 'Checking…' : 'Check again'}</button>
      {/if}
      {@render details()}
    {/if}
  </div>
{/if}

<Confirm bind:open={askRestart} title="Restart the Pi?" message="Restart the Pi? The radio and the node go down for about a minute and this page reconnects by itself. Anything on this page that you have not saved is lost." confirmLabel="Restart" onconfirm={restart} />
