<script lang="ts">
  // The BrandMeister API key, in the BrandMeister settings under Advanced (Homebrew connection). It saves at once with its own button,
  // not with the mode settings. The node keeps the key; this block only learns whether one is set. The Talkgroups list links here
  // (revealBmKey): this block opens the Advanced section around it, scrolls to itself and focuses the input.
  import { tick } from 'svelte';
  import { api } from '../lib/api';
  import { toast, toastError } from '../lib/toast.svelte';
  import { asText } from '../lib/modes';
  import { bmKey, bmKeyChanged } from '../lib/bmkey.svelte';
  import type { BMState } from '../lib/types';

  let keySet = $state<boolean | null>(null), busy = $state(false), err = $state(''), keyText = $state('');
  let root = $state<HTMLElement>(), input = $state<HTMLInputElement>();

  async function load() {
    try { keySet = (await api.bm()).keySet; } catch { /* the card shows the error */ }
  }
  $effect(() => { bmKey.version; load(); });

  // Open the Advanced disclosure around this block, then show it.
  $effect(() => {
    bmKey.reveal;
    if (!bmKey.pending || !root) return;
    bmKey.pending = false;
    const d = root.closest('details');
    if (d) d.open = true;
    tick().then(() => { root?.scrollIntoView({ block: 'center', behavior: 'smooth' }); (input ?? root?.querySelector('button'))?.focus({ preventScroll: true }); });
  });

  async function run(fn: () => Promise<BMState>, ok: string) {
    if (busy) return false;
    busy = true;
    try { const s = await fn(); keySet = s.keySet; err = ''; toast(ok); bmKeyChanged(); return true; } catch (e) { err = ''; toastError(e); return false; } finally { busy = false; }
  }
  async function save(ev: Event) {
    ev.preventDefault();
    const k = asText(keyText).trim();
    if (!k) { err = 'Enter the API key.'; return; }
    if (await run(() => api.bmSetKey(k), 'API key saved')) keyText = '';
  }
</script>

<div id="bm-api-key" bind:this={root} class="rounded border border-line p-2 sm:col-span-2" data-testid="bm-key">
  <h4 class="text-sm font-medium">BrandMeister API key</h4>
  {#if keySet}
    <p class="mt-1 flex flex-wrap items-center gap-2 text-sm"><span data-testid="bm-key-set">API key set</span>
      <button type="button" class="btn btn-sm btn-bad-outline" disabled={busy} onclick={() => run(() => api.bmClearKey(), 'API key removed')}>Remove</button>
    </p>
  {:else}
    <p class="mt-1 text-sm text-muted" data-testid="bm-key-settings-help">Add a BrandMeister API key to manage static talkgroups from the Talkgroups list (the lock on each row). Create one in BrandMeister SelfCare: Profile settings, API keys. The key gives full access to your BrandMeister account; nodespot stores it on this node and uses it only for this hotspot. It saves at once, not with the settings above.</p>
    <form class="mt-2 flex gap-2" onsubmit={save}>
      <input class="input min-w-0 flex-1" type="password" autocomplete="new-password" aria-label="BrandMeister API key" bind:this={input} bind:value={keyText} />
      <button class="btn btn-primary btn-sm" type="submit" disabled={busy}>Save</button>
    </form>
    {#if err}<p class="mt-1 text-sm text-danger" role="alert">{err}</p>{/if}
  {/if}
</div>
