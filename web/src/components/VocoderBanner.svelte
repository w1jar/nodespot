<script lang="ts">
  // The AMBE vocoder install banner: shown while the install job runs (and after it failed, with a retry).
  // The page that shows it calls trackVocoder() from lib/vocoder.svelte.ts.
  import { app } from '../lib/store.svelte';
  import { toastError } from '../lib/toast.svelte';
  import { elapsedText, vocoderLastLine, vocoderStartMs, vocoderStep, vocoderInstallText } from '../lib/modes';
  import Notice from './Notice.svelte';
  import Download from '@lucide/svelte/icons/download';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import { isDismissed, loadDismissed, saveDismissed, withDismissed, withoutDismissed } from '../lib/dismissed';
  import { installVocoder, vocoder } from '../lib/vocoder.svelte';

  const v = $derived(vocoder.status);
  const running = $derived(v?.job === 'running');
  const failSig = $derived(vocoderLastLine(v?.jobLog) || 'failed');
  let hidden = $state(loadDismissed());
  const failed = $derived(v?.job === 'failed' && !v.installed && !isDismissed(hidden, 'vocoder', failSig));
  // A new install run clears the dismissal, so a retry that fails the same way is shown again.
  $effect(() => { if (running && 'vocoder' in hidden) { hidden = withoutDismissed(hidden, 'vocoder'); saveDismissed(hidden); } });
  let now = $state(Date.now()), busy = $state(false);
  $effect(() => {
    if (!running) return;
    now = Date.now();
    const t = setInterval(() => { now = Date.now(); }, 1000);
    return () => clearInterval(t);
  });
  async function retry() {
    if (busy) return;
    busy = true;
    try { await installVocoder(); } catch (e) { toastError(e); } finally { busy = false; }
  }
</script>

{#if running}
  <Notice testid="vocoder-banner">
    {#snippet icon()}<Download size={16} />{/snippet}
    {vocoderInstallText(app.node?.radio.preset, app.node?.radio.hatMode)} <span class="text-xs text-muted" data-testid="vocoder-progress">{elapsedText(vocoderStartMs(v, vocoder.firstSeen), now)} · {vocoderStep(v?.jobLog)}</span>
  </Notice>
{:else if failed}
  <Notice tone="danger" testid="vocoder-failed" ondismiss={() => { hidden = withDismissed(hidden, 'vocoder', failSig); saveDismissed(hidden); }}>
    {#snippet icon()}<TriangleAlert size={16} />{/snippet}
    <span class="break-words">The AMBE vocoder install failed{vocoderLastLine(v?.jobLog) ? `: ${vocoderLastLine(v?.jobLog)}` : ''}</span>
    {#snippet action()}{#if v?.supported !== false}<button type="button" class="inline-flex min-h-11 items-center px-2 font-semibold text-danger hover:underline" disabled={busy} onclick={retry}>Install</button>{/if}{/snippet}
  </Notice>
{/if}
