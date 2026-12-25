<script lang="ts">
  // The AMBE vocoder banner: while the install job runs, after it failed (with a retry), and while a running mode has no voice without the vocoder.
  // The page that shows it calls trackVocoder() from lib/vocoder.svelte.ts.
  import { app } from '../lib/store.svelte';
  import { toastError } from '../lib/toast.svelte';
  import { elapsedText, vocoderLastLine, vocoderStartMs, vocoderStep, vocoderInstallText, noVoiceText } from '../lib/modes';
  import Notice from './Notice.svelte';
  import Download from '@lucide/svelte/icons/download';
  import TriangleAlert from '@lucide/svelte/icons/triangle-alert';
  import { isDismissed, loadDismissed, saveDismissed, withDismissed, withoutDismissed } from '../lib/dismissed';
  import { installVocoder, vocoder, voiceless } from '../lib/vocoder.svelte';

  const v = $derived(vocoder.status);
  const running = $derived(v?.job === 'running');
  const failSig = $derived(vocoderLastLine(v?.jobLog) || 'failed');
  let hidden = $state(loadDismissed());
  const failed = $derived(v?.job === 'failed' && !v.installed && !isDismissed(hidden, 'vocoder', failSig));
  // A new install run clears the dismissal, so a retry that fails the same way is shown again.
  $effect(() => { if (running && 'vocoder' in hidden) { hidden = withoutDismissed(hidden, 'vocoder'); saveDismissed(hidden); } });
  const silent = $derived(voiceless());
  const silentText = $derived(silent.length ? noVoiceText(silent, v, app.node?.radio.preset) : '');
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
{:else if silentText && !isDismissed(hidden, 'novoice', silentText)}
  <Notice label="No voice" testid="vocoder-missing" ondismiss={() => { hidden = withDismissed(hidden, 'novoice', silentText); saveDismissed(hidden); }}>
    {#snippet icon()}<TriangleAlert size={16} />{/snippet}
    {silentText}
    {#snippet action()}{#if v?.supported !== false}<button type="button" class="inline-flex min-h-11 items-center px-2 font-semibold text-warn hover:underline" disabled={busy} data-testid="vocoder-missing-install" onclick={retry}>{v?.installed ? 'Start' : 'Install'}</button>{/if}{/snippet}
  </Notice>
{/if}
