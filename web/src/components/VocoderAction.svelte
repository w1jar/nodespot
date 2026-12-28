<script lang="ts">
  // What to do where a vocoder is missing: one click that sets up what this node needs (setUpVocoder), and the link to the Vocoders page.
  import { app } from '../lib/store.svelte';
  import { toastError } from '../lib/toast.svelte';
  import { vocoderAction, vocoderBusy } from '../lib/modes';
  import { setUpVocoder, trackVocoder, vocoder } from '../lib/vocoder.svelte';

  let { cls = 'btn btn-primary btn-sm', testid, link = true, onleave }: {
    cls?: string; testid?: string; link?: boolean;
    /** The link was followed: a popup closes. */
    onleave?: () => void;
  } = $props();
  $effect(() => trackVocoder());
  let busy = $state(false);
  const text = $derived(vocoderAction(vocoder.status, app.node?.vocoder));
  const running = $derived(vocoderBusy(vocoder.status));
  async function go() {
    if (busy) return;
    busy = true;
    try { await setUpVocoder(); } catch (e) { toastError(e); } finally { busy = false; }
  }
</script>

{#if running || text}<button type="button" class={cls} disabled={busy || running} data-testid={testid} onclick={go}>{running ? 'Installing…' : text}</button>{/if}
{#if link}<a class="inline-flex items-center px-1 text-sm text-accent underline pointer-coarse:min-h-11" href="#/settings/vocoders" onclick={() => onleave?.()} data-testid="vocoders-link">Vocoders</a>{/if}
