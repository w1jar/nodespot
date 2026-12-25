<script lang="ts">
  import { onMount } from 'svelte';
  import { api, ApiError } from '../lib/api';
  import { app } from '../lib/store.svelte';
  import { afterPoll, clampPercent, statusLine, stepMarks, type PollState } from '../lib/firstrun';
  import type { SetupStatus } from '../lib/types';
  import Check from '@lucide/svelte/icons/check';
  import Circle from '@lucide/svelte/icons/circle';
  import Refresh from '@lucide/svelte/icons/refresh-cw';
  import Warn from '@lucide/svelte/icons/triangle-alert';
  import Logo from './Logo.svelte';

  let reconnecting = $state(false), busy = $state(false), err = $state('');
  // App mounts this only while app.firstRun is set, and nothing clears it: the end of the first run reloads the page.
  const f = $derived(app.firstRun!);
  const stopped = $derived(f.state === 'offline' || f.state === 'failed');
  const percent = $derived(clampPercent(f.percent));

  let timer: ReturnType<typeof setTimeout> | undefined;
  let polling = false, gone = false;
  async function poll() {
    clearTimeout(timer);
    if (polling || gone) return;
    polling = true;
    let answer: SetupStatus | null = null;
    try { answer = await api.setupNeeded(8000); } catch { /* restarting, or no network for a moment */ }
    polling = false;
    if (gone) return;
    const prev: PollState = { firstRun: f, reconnecting, over: false };
    const next = afterPoll(prev, answer);
    // The server is probably a newer version now, with new assets.
    if (next.over) { location.reload(); return; }
    app.firstRun = next.firstRun; reconnecting = next.reconnecting;
    if (answer && !next.reconnecting) app.hotspot = !!answer.hotspot;
    timer = setTimeout(poll, 2000);
  }
  onMount(() => {
    timer = setTimeout(poll, 2000);
    return () => { gone = true; clearTimeout(timer); };
  });

  async function act(action: 'retry' | 'continue') {
    busy = true; err = '';
    try { await api.firstRunAction(action); }
    catch (x) {
      // first_run: the node has moved on by itself; the poll shows where to.
      if (!(x instanceof ApiError && x.code === 'first_run')) err = x instanceof Error ? x.message : String(x);
    }
    await poll();
    busy = false;
  }
</script>
<main class="mx-auto flex min-h-dvh max-w-sm flex-col justify-center px-4 py-8">
  <div class="mb-6 flex items-center gap-2"><Logo size={28} /><h1 class="text-2xl font-bold tracking-tight">Setting up your node</h1></div>
  <div class="card space-y-4 p-5">
    <p class="text-sm text-muted">This happens once and can take a while. Do not unplug the Pi.</p>

    <ol class="space-y-2" aria-label="Steps">
      {#each stepMarks(f) as s}
        <li class="flex items-center gap-2 text-sm {s.mark === 'current' ? 'font-semibold' : s.mark === 'waiting' ? 'text-muted' : ''}" aria-current={s.mark === 'current' ? 'step' : undefined}>
          {#if s.mark === 'done'}<Check size={16} class="shrink-0 text-ok" aria-hidden="true" />
          {:else if s.mark === 'waiting'}<Circle size={16} class="shrink-0 opacity-60" aria-hidden="true" />
          {:else if stopped}<Warn size={16} class="shrink-0 text-warn" aria-hidden="true" />
          {:else}<Refresh size={16} class="shrink-0 animate-spin text-accent motion-reduce:animate-none" aria-hidden="true" />{/if}
          <span>{s.label}<span class="sr-only">{s.mark === 'done' ? ', done' : s.mark === 'current' ? ', current' : ', waiting'}</span></span>
        </li>
      {/each}
    </ol>

    <div class="space-y-2 border-t border-line pt-4">
      <p class="text-sm font-medium {f.state === 'failed' ? 'text-danger' : ''}" role="status">{statusLine(f)}</p>

      {#if f.state === 'running'}
        <div class="flex items-center gap-2">
          <div class="h-2 min-w-0 flex-1 overflow-hidden rounded bg-surface-2" role="progressbar" aria-label={statusLine(f)} aria-valuemin="0" aria-valuemax="100" aria-valuenow={percent ?? undefined}>
            {#if percent === null}<div class="h-full w-full animate-pulse bg-accent/40 motion-reduce:animate-none"></div>
            {:else}<div class="h-full bg-accent transition-[width]" style="width:{percent}%"></div>{/if}
          </div>
          {#if percent !== null}<span class="w-9 shrink-0 text-right text-xs tabular-nums text-muted">{percent}%</span>{/if}
        </div>
      {:else if f.state === 'restarting'}
        <p class="text-sm text-muted">This can take a few minutes. This page goes on by itself.</p>
      {:else if f.state === 'offline'}
        <p class="text-sm text-muted">Setup goes on by itself when the node gets online. Check the network cable or the WiFi settings.</p>
        {#if app.hotspot}<p class="text-sm text-muted">To add your WiFi here, continue without updating, finish setup, then open Settings, Network, WiFi.</p>{/if}
      {:else if f.error}
        <p class="break-words text-sm" role="alert">{f.error}</p>
      {/if}

      {#if stopped}
        <p class="text-xs text-muted">If you continue without updating, you can update later under Settings, System, Updates.</p>
        <div class="flex flex-wrap gap-2">
          {#if f.state === 'failed'}<button type="button" class="btn btn-primary" disabled={busy} onclick={() => act('retry')}>Try again</button>{/if}
          <button type="button" class="btn" disabled={busy} onclick={() => act('continue')}>Continue without updating</button>
        </div>
        {#if err}<p class="text-sm text-danger" role="alert">{err}</p>{/if}
      {/if}
    </div>

    <p class="text-xs text-muted empty:hidden" role="status">{reconnecting ? 'Reconnecting...' : ''}</p>
  </div>
</main>
