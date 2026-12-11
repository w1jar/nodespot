<script lang="ts">
  import { api } from '../../lib/api';
  import { clock } from '../../lib/store.svelte';
  import { toast, toastError } from '../../lib/toast.svelte';
  import { fmtAgoLong } from '../../lib/util';
  import { canConnect, codeLeft, countsText, foundNodes, groupCode, hostAddresses, normalizeCode, secondsLeft } from '../../lib/qsosync';
  import type { QsoSyncFound, QsoSyncStatus } from '../../lib/types';
  import Confirm from '../Confirm.svelte';

  let st = $state<QsoSyncStatus | null>(null), err = $state('');
  let url = $state(''), codeIn = $state(''), connectErr = $state('');
  let busy = $state(false), connecting = $state(false), making = $state(false);
  let askUnpair = $state(false), askUnpairAll = $state(false);
  let visible = $state(document.visibilityState !== 'hidden');
  let waitSync = $state(false);
  let found = $state<QsoSyncFound[]>([]), finding = $state(false), findErr = $state(''), findDone = $state(false), findStarted = false;

  async function find() {
    finding = true; findErr = '';
    try { found = foundNodes((await api.qsoSyncFind()).nodes); }
    catch (e) { found = []; findErr = e instanceof Error ? e.message : String(e); }
    finally { finding = false; findDone = true; }
  }
  // Once, when the unpaired form first shows; not on every status poll.
  $effect(() => { if (st && !st.client && !findStarted) { findStarted = true; find(); } });

  async function load() {
    try { st = await api.qsoSync(); err = ''; if (!st.client?.syncing) waitSync = false; } catch (e) { err = e instanceof Error ? e.message : String(e); }
  }
  $effect(() => { load(); });
  $effect(() => { const f = () => (visible = document.visibilityState !== 'hidden'); document.addEventListener('visibilitychange', f); return () => document.removeEventListener('visibilitychange', f); });
  // Every 2 s while a sync runs, otherwise every 30 s; not while the page is hidden.
  const fast = $derived(waitSync || !!st?.client?.syncing);
  $effect(() => {
    if (!visible) return;
    const t = setInterval(load, fast ? 2000 : 30000);
    return () => clearInterval(t);
  });

  async function connect(e: Event) {
    e.preventDefault();
    connecting = true; connectErr = '';
    try { st = await api.qsoSyncConnect(url.trim(), normalizeCode(codeIn)); codeIn = ''; waitSync = true; }
    catch (x) { connectErr = x instanceof Error ? x.message : String(x); }
    finally { connecting = false; }
  }
  async function syncNow() {
    busy = true;
    try { st = await api.qsoSyncNow(); waitSync = true; } catch (e) { toastError(e); } finally { busy = false; }
  }
  async function unpair() {
    busy = true;
    try { st = await api.qsoSyncUnpairHost(); waitSync = false; toast('Stopped syncing'); } catch (e) { toastError(e); } finally { busy = false; }
  }
  async function makeCode() {
    making = true;
    try { await api.qsoSyncCode(); await load(); } catch (e) { toastError(e); } finally { making = false; }
  }
  async function unpairAll() {
    busy = true;
    try { st = await api.qsoSyncUnpairClients(); toast('Other nodes unpaired'); } catch (e) { toastError(e); } finally { busy = false; }
  }
  const ago = (s?: string) => (s ? fmtAgoLong((clock.now - Date.parse(s)) / 1000) : 'never');
  const day = (s: string) => new Date(s).toLocaleDateString();
  const activeCode = $derived(st?.host.code && secondsLeft(st.host.code.expiresAt, clock.now) > 0 ? st.host.code : undefined);
</script>

<p class="text-sm text-muted">
  Keep one QSO log on two nodes on the same network. QSOs logged, edited or deleted on one show up on the other within a few minutes.
</p>

{#if err && !st}
  <p class="text-sm text-danger" role="alert">{err}</p>
{:else if !st}
  <p class="text-sm text-muted" role="status">Loading…</p>
{:else}
  <section class="card space-y-3 p-4" aria-label="Sync with another node" data-testid="qsosync-client">
    <h2 class="text-base font-semibold">Sync with another node</h2>
    {#if st.client}
      {@const c = st.client}
      <div class="space-y-1 text-sm">
        <p class="flex flex-wrap items-center gap-2">
          <span class="font-semibold" data-testid="qsosync-host">{c.hostName}</span>
          <span class="font-mono text-xs text-muted">{c.url}</span>
          <span class="badge {c.encrypted ? 'text-ok' : 'text-warn'}" data-testid="qsosync-enc">{c.encrypted ? 'Encrypted' : 'Not encrypted'}</span>
        </p>
        <p class="text-muted" data-testid="qsosync-last">
          {#if c.syncing}Syncing…{:else if c.lastSync}Last sync {ago(c.lastSync)} · {countsText(c.last)}{:else}Not synced yet{/if}
        </p>
        {#if c.clockWarning}<p class="text-warn" role="status" data-testid="qsosync-clock">{c.clockWarning}</p>{/if}
        {#if c.lastError}<p class="text-danger" role="alert" data-testid="qsosync-error">{c.lastError}</p>{/if}
      </div>
      <div class="flex flex-wrap gap-2">
        <button class="btn btn-primary" data-testid="qsosync-sync" onclick={syncNow} disabled={busy || fast}>{fast ? 'Syncing…' : 'Sync now'}</button>
        <button class="btn btn-danger" data-testid="qsosync-unpair" onclick={() => (askUnpair = true)} disabled={busy}>Unpair</button>
      </div>
    {:else}
      <form class="space-y-3" onsubmit={connect}>
        <div class="space-y-2" data-testid="qsosync-find" aria-live="polite">
          <div class="flex flex-wrap items-center gap-2">
            <button type="button" class="btn" data-testid="qsosync-find-btn" onclick={find} disabled={finding}>{finding ? 'Searching…' : 'Search again'}</button>
            {#if finding}<span class="text-sm text-muted" role="status">Looking for nodes that show a pairing code…</span>{/if}
          </div>
          {#if found.length}
            <ul class="space-y-1" data-testid="qsosync-found">
              {#each found as n (n.url)}
                <li>
                  <button type="button" class="btn w-full flex-wrap justify-between gap-x-3 text-left" onclick={() => (url = n.url)}>
                    <span class="font-semibold">{n.name}</span>
                    <span class="min-w-0 break-all font-mono text-xs text-muted">{n.url}</span>
                    <span class="badge {n.encrypted ? 'text-ok' : 'text-warn'}">{n.encrypted ? 'Encrypted' : 'Not encrypted'}</span>
                  </button>
                </li>
              {/each}
            </ul>
          {:else if findErr}
            <p class="text-sm text-danger">{findErr}</p>
          {:else if findDone && !finding}
            <p class="text-sm text-muted">No node found. On the other node, press Make pairing code under Settings, Station, QSO sync, then Search again, or type the address it shows.</p>
          {/if}
        </div>
        <div>
          <label class="label" for="qs-url">Address of the other node</label>
          <input id="qs-url" class="input font-mono" data-testid="qsosync-url" placeholder="https://192.0.2.10:8443" autocomplete="off" autocapitalize="off" spellcheck="false" bind:value={url} />
          <p class="mt-1 text-xs text-muted">The address you open that node's control panel with. Without https the log travels unencrypted on your network.</p>
        </div>
        <div>
          <label class="label" for="qs-code">Pairing code</label>
          <input id="qs-code" class="input max-w-xs font-mono uppercase tracking-widest" data-testid="qsosync-code-in" placeholder="ABCD EFGH IJKL MNOP QRST" autocomplete="off" autocapitalize="characters" spellcheck="false"
            value={codeIn} oninput={(e) => (codeIn = groupCode(e.currentTarget.value))} />
          <p class="mt-1 text-xs text-muted">Make it on the other node under Settings, Station, QSO sync.</p>
        </div>
        {#if connectErr}<p class="text-sm text-danger" role="alert" data-testid="qsosync-connect-error">{connectErr}</p>{/if}
        <button class="btn btn-primary" type="submit" data-testid="qsosync-connect" disabled={connecting || !canConnect(url, codeIn)}>{connecting ? 'Connecting…' : 'Connect'}</button>
      </form>
    {/if}
  </section>

  <section class="card space-y-3 p-4" aria-label="Let another node sync with this one" data-testid="qsosync-host-card">
    <h2 class="text-base font-semibold">Let another node sync with this one</h2>
    {#if activeCode && st.host.code}
      <div class="space-y-1" data-testid="qsosync-code">
        <p class="font-mono text-2xl font-semibold tracking-widest" data-testid="qsosync-code-text">{groupCode(st.host.code.code)}</p>
        <p class="text-sm text-muted">Enter it on the other node within 10 minutes. Valid for <span class="tabular-nums">{codeLeft(st.host.code.expiresAt, clock.now)}</span> more.</p>
        {#if hostAddresses(st.host.addresses).length}
          <div class="text-sm" data-testid="qsosync-addresses">
            <p class="text-muted">On the other node, use this address:</p>
            {#each hostAddresses(st.host.addresses) as a (a)}<p class="break-all font-mono">{a}</p>{/each}
          </div>
        {/if}
      </div>
    {/if}
    <div>
      <button class="btn" data-testid="qsosync-make-code" onclick={makeCode} disabled={making}>{making ? 'Making…' : activeCode ? 'Make a new code' : 'Make pairing code'}</button>
    </div>
    {#if st.host.clients.length}
      <div>
        <h3 class="mb-1 text-sm font-semibold">Paired nodes</h3>
        <ul class="divide-y divide-line text-sm" data-testid="qsosync-peers">
          {#each st.host.clients as p (p.id)}
            <li class="flex flex-wrap items-baseline justify-between gap-x-4 py-1.5">
              <span class="font-medium">{p.name}</span>
              <span class="text-xs text-muted">Paired {day(p.pairedAt)} · last contact {ago(p.lastSeen)}</span>
            </li>
          {/each}
        </ul>
      </div>
      <button class="btn btn-danger" data-testid="qsosync-unpair-all" onclick={() => (askUnpairAll = true)} disabled={busy}>Unpair all</button>
    {:else}
      <p class="text-sm text-muted">No other node is paired with this one.</p>
    {/if}
  </section>
{/if}

<Confirm bind:open={askUnpair} title="Unpair?" message={`Stop syncing with ${st?.client?.hostName ?? 'the other node'}? The QSOs already copied stay on this node.`} confirmLabel="Unpair" onconfirm={unpair} />
<Confirm bind:open={askUnpairAll} title="Unpair all?" message="The other nodes stop syncing with this one. Their QSOs stay." confirmLabel="Unpair all" onconfirm={unpairAll} />
