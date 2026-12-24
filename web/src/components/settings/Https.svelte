<script lang="ts">
  import { api } from '../../lib/api';
  import { toastError } from '../../lib/toast.svelte';
  import type { HttpsStatus } from '../../lib/svcweb';
  import SwitchRow from './SwitchRow.svelte';

  let st = $state<HttpsStatus | null>(null), err = $state(''), busy = $state(false);

  async function load() {
    try { st = await api.https(); err = ''; } catch (e) { err = e instanceof Error ? e.message : String(e); }
  }
  $effect(() => { load(); });

  async function set(on: boolean) {
    busy = true;
    try { st = await api.setHttps(on); } catch (e) { toastError(e); } finally { busy = false; }
  }
  const day = (s: string) => new Date(s).toLocaleDateString();
</script>

<p class="text-sm text-muted">
  nodespot also answers on a secure address (HTTPS). Microphone and push-to-talk in the browser need it. The plain HTTP address keeps working. Turn push-to-talk on under <a class="text-accent underline" href="#/settings/sound/mic">Sound, Browser mic and PTT</a>.
  The certificate is made by this node, so the browser warns once; check the fingerprint below, then continue.
</p>

{#if err}
  <p class="text-sm text-danger" role="alert">{err}</p>
{:else if !st}
  <p class="text-sm text-muted" role="status">Loading…</p>
{:else}
  <section class="card space-y-3 p-4" aria-label="HTTPS">
    <SwitchRow label="Serve nodespot over HTTPS as well as HTTP" help="Off stops the secure address; HTTP is not affected." checked={st.enabled} disabled={busy} onchange={(on) => set(on)} />
    {#if st.error}<p class="text-sm text-warn" role="alert">HTTPS is on but not running: {st.error}. HTTP is not affected.</p>{/if}
    {#if st.running}
      <p class="text-sm">Secure address: <a class="font-mono underline" href={st.url}>{st.url}</a></p>
    {/if}
    {#if st.cert}
      <dl class="space-y-1 text-sm">
        <div><dt class="mr-1 inline text-muted">Names:</dt><dd class="inline font-mono">{st.cert.names.join(', ')}</dd></div>
        <div><dt class="mr-1 inline text-muted">Addresses:</dt><dd class="inline font-mono">{st.cert.ips.join(', ')}</dd></div>
        <div><dt class="mr-1 inline text-muted">Valid:</dt><dd class="inline">{day(st.cert.notBefore)} to {day(st.cert.notAfter)}</dd></div>
        <div><dt class="text-muted">SHA-256 fingerprint</dt><dd class="break-all font-mono text-xs">{st.cert.sha256}</dd></div>
      </dl>
    {/if}
  </section>
{/if}
